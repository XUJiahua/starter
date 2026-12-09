// Package verifier checks candidate structure independently and runs a fixed policy
// suite in a disposable copy. It executes reviewed code; it is not a code sandbox.
package verifier

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/acceptance"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modulecontract"
)

type Check struct {
	Name   string `json:"name"`
	Status string `json:"status"`
}
type Report struct {
	Format          string  `json:"format"`
	ModuleContract  string  `json:"moduleContract"`
	Generator       string  `json:"generator"`
	BundleFormat    string  `json:"bundleFormat"`
	QueryExpected   int     `json:"queryExpected"`
	QueryPassed     int     `json:"queryPassed"`
	QueryChecks     []Check `json:"queryChecks"`
	Module          string  `json:"module"`
	CandidateSHA256 string  `json:"candidateSha256"`
	BaselineCommit  string  `json:"baselineCommit"`
	Toolchain       string  `json:"toolchain"`
	Status          string  `json:"status"`
	Expected        int     `json:"expected"`
	Passed          int     `json:"passed"`
	RoleExpected    int     `json:"roleExpected"`
	RolePassed      int     `json:"rolePassed"`
	RoleChecks      []Check `json:"roleChecks"`
	Checks          []Check `json:"checks"`
	Error           string  `json:"error,omitempty"`
}
type candidate struct {
	spec  modulecontract.Manifest
	files map[string][]byte
	hash  string
}

func hash(data []byte) string { sum := sha256.Sum256(data); return hex.EncodeToString(sum[:]) }
func read(path string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > limit {
		return nil, fmt.Errorf("candidate requires bounded regular files: %s", path)
	}
	return os.ReadFile(path)
}
func load(root string) (candidate, error) {
	var c candidate
	root, err := filepath.Abs(root)
	if err != nil {
		return c, err
	}
	for p := root; ; p = filepath.Dir(p) {
		info, e := os.Lstat(p)
		if e != nil {
			return c, e
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return c, fmt.Errorf("candidate ancestors must be real directories")
		}
		if p == filepath.Dir(p) {
			break
		}
	}
	raw, err := read(filepath.Join(root, "manifest.json"), 65536)
	if err != nil {
		return c, err
	}
	c.spec, err = modulecontract.Decode(raw)
	if err != nil {
		return c, err
	}
	if !bytes.Equal(raw, c.spec.Canonical()) {
		return c, fmt.Errorf("manifest must be canonical")
	}
	receiptRaw, err := read(filepath.Join(root, "bundle.json"), 65536)
	if err != nil {
		return c, err
	}
	var receipt modulecontract.Bundle
	if err = httpinput.Decode(receiptRaw, &receipt); err != nil {
		return c, err
	}
	if receipt.Format != "starter-bundle/v5" || receipt.Generator != "startergen/v5" || receipt.ManifestSHA256 != hash(raw) {
		return c, fmt.Errorf("unsupported or inconsistent bundle; regenerate with startergen/v5 (older bundle formats are not accepted)")
	}
	m := c.spec
	// This allowlist is owned by the verifier, not imported from generator output.
	expected := []string{
		"server/internal/starter/modules/" + m.Name + "/service.go",
		"server/internal/starter/modules/" + m.Name + "/permissions.go",
		"server/internal/starter/modules/" + m.Name + "/http.go",
		"server/internal/starter/migrate/sql/" + m.Migration + ".sql",
		"web/src/api/starter/generated/" + m.Name + ".js",
		"web/src/view/starter/generated/" + m.Name + ".vue",
		"web/src/starter/modules/" + m.Name + "/index.js",
		"contracts/modules/" + m.Name + ".json",
		"contracts/seeds/" + m.Name + ".json",
	}
	if len(receipt.Files) != len(expected) {
		return c, fmt.Errorf("bundle file count differs from verifier allowlist")
	}
	allowed := map[string]bool{"manifest.json": true, "bundle.json": true}
	c.files = map[string][]byte{}
	sort.Strings(expected)
	var digest bytes.Buffer
	digest.Write(raw)
	for _, path := range expected {
		allowed["files/"+path] = true
		data, e := read(filepath.Join(root, "files", filepath.FromSlash(path)), 1<<20)
		if e != nil {
			return c, e
		}
		if receipt.Files[path] != hash(data) {
			return c, fmt.Errorf("file hash mismatch: %s", path)
		}
		if strings.HasSuffix(path, ".go") {
			if err := checkImports(path, data); err != nil {
				return c, err
			}
		}
		c.files[path] = data
		digest.WriteString(path)
		digest.WriteByte(0)
		digest.WriteString(hash(data))
		digest.WriteByte(0)
	}
	if !bytes.Equal(c.files["contracts/modules/"+m.Name+".json"], raw) {
		return c, fmt.Errorf("installed manifest differs")
	}
	var seed modulecontract.Seed
	if err = httpinput.Decode(c.files["contracts/seeds/"+m.Name+".json"], &seed); err != nil {
		return c, err
	}
	if seed != modulecontract.SeedFor(m) {
		return c, fmt.Errorf("seed must declare the shared policy without auto-grant")
	}
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if entry.Type()&os.ModeSymlink != 0 {
			return fmt.Errorf("symlink in candidate: %s", rel)
		}
		if entry.IsDir() {
			prefix := rel + "/"
			for file := range allowed {
				if strings.HasPrefix(file, prefix) {
					return nil
				}
			}
			return fmt.Errorf("unexpected candidate directory: %s", rel)
		}
		if !allowed[rel] {
			return fmt.Errorf("unexpected candidate file: %s", rel)
		}
		return nil
	})
	if err != nil {
		return c, err
	}
	c.hash = hash(digest.Bytes())
	return c, nil
}
func command(ctx context.Context, dir string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, args[0], args[1:]...)
	cmd.Dir = dir
	data, err := cmd.CombinedOutput()
	if err != nil {
		if len(data) > 8000 {
			data = data[len(data)-8000:]
		}
		return nil, fmt.Errorf("%s failed: %w\n%s", args[0], err, data)
	}
	return data, nil
}
func trackedCopy(ctx context.Context, repo, dest string, c candidate) (string, error) {
	if _, err := command(ctx, repo, "git", "diff", "--quiet", "HEAD", "--"); err != nil {
		return "", fmt.Errorf("source must have no tracked changes: %w", err)
	}
	commit, err := command(ctx, repo, "git", "rev-parse", "HEAD")
	if err != nil {
		return "", err
	}
	files, err := command(ctx, repo, "git", "ls-files", "-z")
	if err != nil {
		return "", err
	}
	maxMigration := 0
	for _, path := range strings.Split(string(files), "\x00") {
		if path == "" {
			continue
		}
		if !fs.ValidPath(path) || strings.Contains(path, "\\") {
			return "", fmt.Errorf("unsafe tracked path")
		}
		src := filepath.Join(repo, filepath.FromSlash(path))
		data, err := read(src, 32<<20)
		if err != nil {
			return "", err
		}
		dst := filepath.Join(dest, filepath.FromSlash(path))
		if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return "", err
		}
		if err = os.WriteFile(dst, data, 0600); err != nil {
			return "", err
		}
		if strings.HasPrefix(path, "server/internal/starter/migrate/sql/") {
			base := filepath.Base(path)
			if len(base) >= 4 {
				n, _ := strconv.Atoi(base[:4])
				if n > maxMigration {
					maxMigration = n
				}
			}
		}
	}
	for path, data := range c.files {
		dst := filepath.Join(dest, filepath.FromSlash(path))
		old, err := os.ReadFile(dst)
		if err == nil {
			if !bytes.Equal(old, data) {
				return "", fmt.Errorf("candidate conflicts with tracked file: %s", path)
			}
			continue
		}
		if !os.IsNotExist(err) {
			return "", err
		}
		if strings.HasSuffix(path, ".sql") {
			n, _ := strconv.Atoi(c.spec.Migration[:4])
			if n <= maxMigration {
				return "", fmt.Errorf("migration must append after existing sequence %04d", maxMigration)
			}
		}
		if err = os.MkdirAll(filepath.Dir(dst), 0700); err != nil {
			return "", err
		}
		if err = os.WriteFile(dst, data, 0600); err != nil {
			return "", err
		}
	}
	return strings.TrimSpace(string(commit)), nil
}

func Verify(ctx context.Context, repo, root string) Report { return verify(ctx, repo, root, "") }

// VerifyWithLogs keeps full command output outside ordinary reports. The caller
// owns a new private directory; no credentials or raw test output enter Report.
func VerifyWithLogs(ctx context.Context, repo, root, logs string) Report {
	return verify(ctx, repo, root, logs)
}
func verify(ctx context.Context, repo, root, logs string) (report Report) {
	writeRaw := func(name string, data []byte) error {
		if logs == "" {
			return nil
		}
		file, err := os.OpenFile(filepath.Join(logs, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return err
		}
		_, err = file.Write(data)
		closeErr := file.Close()
		if err != nil {
			return err
		}
		return closeErr
	}
	runLogged := func(name, dir string, args ...string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, args[0], args[1:]...)
		cmd.Dir = dir
		output, err := cmd.CombinedOutput()
		if saveErr := writeRaw(name, output); saveErr != nil {
			return nil, fmt.Errorf("cannot retain private command evidence: %w", saveErr)
		}
		if err != nil {
			return nil, fmt.Errorf("%s failed: %w; full output retained privately", args[0], err)
		}
		return output, nil
	}

	report = Report{Format: "starter-verification/v2", ModuleContract: modulecontract.Version, Generator: "startergen/v5", BundleFormat: "starter-bundle/v5", QueryExpected: len(acceptance.QueryChecks), Status: "failed", Expected: len(acceptance.Checks), RoleExpected: len(acceptance.RoleChecks)}
	for _, name := range acceptance.QueryChecks {
		report.QueryChecks = append(report.QueryChecks, Check{Name: name, Status: "not_run"})
	}
	for _, name := range acceptance.Checks {
		report.Checks = append(report.Checks, Check{Name: name, Status: "not_run"})
	}
	for _, name := range acceptance.RoleChecks {
		report.RoleChecks = append(report.RoleChecks, Check{Name: name, Status: "not_run"})
	}
	fail := func(err error) Report { report.Error = err.Error(); return report }
	c, err := load(root)
	if err != nil {
		return fail(err)
	}
	report.Module = c.spec.Name
	report.CandidateSHA256 = c.hash
	temp, err := os.MkdirTemp("", "starter-verifier-")
	if err != nil {
		return fail(err)
	}
	defer os.RemoveAll(temp)
	report.BaselineCommit, err = trackedCopy(ctx, repo, temp, c)
	if err != nil {
		return fail(err)
	}
	version, err := runLogged("go-version.log", filepath.Join(temp, "server"), "go", "version")
	if err != nil {
		return fail(err)
	}
	report.Toolchain = strings.TrimSpace(string(version))
	// The generated harness contains wiring only. The acceptance implementation and
	// expected denominator come from this verifier's independently maintained code.
	harness := fmt.Sprintf(`package verification_run
import("os";"testing";"github.com/gin-gonic/gin";"gorm.io/gorm";"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/acceptance";"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modulecontract";candidate "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/modules/%s")
func TestContract(t *testing.T){data,err:=os.ReadFile("manifest.json");if err!=nil{t.Fatal(err)};m,err:=modulecontract.Decode(data);if err!=nil{t.Fatal(err)};acceptance.Run(t,m,func(g *gin.RouterGroup,db *gorm.DB){candidate.Register(g,candidate.New(db))})}
func TestRolePolicy(t *testing.T){data,err:=os.ReadFile("manifest.json");if err!=nil{t.Fatal(err)};m,err:=modulecontract.Decode(data);if err!=nil{t.Fatal(err)};acceptance.RunRolePolicy(t,m,func(g *gin.RouterGroup,db *gorm.DB){candidate.Register(g,candidate.New(db))},func(db *gorm.DB)any{return candidate.New(db)})}
func TestQuery(t *testing.T){data,err:=os.ReadFile("manifest.json");if err!=nil{t.Fatal(err)};m,err:=modulecontract.Decode(data);if err!=nil{t.Fatal(err)};acceptance.RunQuery(t,m,func(g *gin.RouterGroup,db *gorm.DB){candidate.Register(g,candidate.New(db))},func(db *gorm.DB)any{return candidate.New(db)})}

`, c.spec.Name)
	testDir := filepath.Join(temp, "server/internal/starter/verification_run")
	if err = os.Mkdir(testDir, 0700); err != nil {
		return fail(err)
	}
	if err = os.WriteFile(filepath.Join(testDir, "contract_test.go"), []byte(harness), 0600); err != nil {
		return fail(err)
	}
	if err = os.WriteFile(filepath.Join(testDir, "manifest.json"), c.spec.Canonical(), 0600); err != nil {
		return fail(err)
	}
	cmd := exec.CommandContext(ctx, "go", "test", "-json", "-race", "-count=1", "-mod=readonly", "./internal/starter/verification_run")
	cmd.Dir = filepath.Join(temp, "server")
	output, runErr := cmd.CombinedOutput()
	if err = writeRaw("policy-tests.raw.jsonl", output); err != nil {
		return fail(fmt.Errorf("cannot retain private policy evidence: %w", err))
	}
	scanner := bufio.NewScanner(bytes.NewReader(output))
	scanner.Buffer(make([]byte, 4096), 1<<20)
	statuses := map[string]string{}
	roleStatuses := map[string]string{}
	queryStatuses := map[string]string{}
	for scanner.Scan() {
		var event struct{ Action, Test string }
		if json.Unmarshal(scanner.Bytes(), &event) != nil {
			continue
		}

		if strings.HasPrefix(event.Test, "TestQuery/") {
			if event.Action == "pass" || event.Action == "fail" || event.Action == "skip" {
				queryStatuses[strings.TrimPrefix(event.Test, "TestQuery/")] = event.Action
			}
			continue
		}
		if strings.HasPrefix(event.Test, "TestRolePolicy/") {
			if event.Action == "pass" || event.Action == "fail" || event.Action == "skip" {
				roleStatuses[strings.TrimPrefix(event.Test, "TestRolePolicy/")] = event.Action
			}
			continue
		}
		if !strings.HasPrefix(event.Test, "TestContract/") {
			continue
		}
		name := strings.TrimPrefix(event.Test, "TestContract/")
		switch event.Action {
		case "pass", "fail", "skip":
			statuses[name] = event.Action
		}
	}
	for i := range report.Checks {
		if status, ok := statuses[report.Checks[i].Name]; ok {
			report.Checks[i].Status = status
		}
		if report.Checks[i].Status == "pass" {
			report.Passed++
		}
	}
	for i := range report.RoleChecks {
		if status, ok := roleStatuses[report.RoleChecks[i].Name]; ok {
			report.RoleChecks[i].Status = status
		}
		if report.RoleChecks[i].Status == "pass" {
			report.RolePassed++
		}
	}
	for i := range report.QueryChecks {
		if status, ok := queryStatuses[report.QueryChecks[i].Name]; ok {
			report.QueryChecks[i].Status = status
		}
		if report.QueryChecks[i].Status == "pass" {
			report.QueryPassed++
		}
	}
	if runErr != nil || report.QueryPassed != report.QueryExpected || report.Passed != report.Expected || report.RolePassed != report.RoleExpected || scanner.Err() != nil {
		return fail(fmt.Errorf("independent CRUD/role/query suite failed (%d/%d; roles %d/%d; query %d/%d): %v; full output retained privately", report.Passed, report.Expected, report.RolePassed, report.RoleExpected, report.QueryPassed, report.QueryExpected, runErr))
	}
	// Parse, compile and lint candidate Vue/JS using the source toolchain. The full
	// application build and browser checks remain separate CI jobs.
	if _, err = runLogged("frontend-compile.log", repo, "node", filepath.Join(repo, "scripts/verify-generated-web.mjs"), repo, temp, c.spec.Name); err != nil {
		return fail(err)
	}
	report.Status = "passed"
	return report
}

// Enforce the development/runtime boundary in candidate sources before execution.
// This is a source contract check, not a substitute for process isolation.
func checkImports(path string, data []byte) error {
	file, err := parser.ParseFile(token.NewFileSet(), path, data, parser.ImportsOnly)
	if err != nil {
		return err
	}
	own := "github.com/flipped-aurora/gin-vue-admin/server/"
	thirdParty := map[string]bool{"github.com/gin-gonic/gin": true, "github.com/google/uuid": true, "gorm.io/gorm": true, "gorm.io/gorm/clause": true}
	for _, item := range file.Imports {
		name, err := strconv.Unquote(item.Path.Value)
		if err != nil {
			return err
		}
		if strings.HasPrefix(name, own) {
			relative := strings.TrimPrefix(name, own)
			if relative != "internal/starter/listquery" && relative != "internal/starter/identity" && relative != "internal/starter/httpinput" && relative != "internal/starter/access" && relative != "internal/starter/audit" && relative != "internal/starter/routecontract" {
				return fmt.Errorf("candidate runtime import forbidden: %s", name)
			}
		} else if strings.Contains(strings.Split(name, "/")[0], ".") && !thirdParty[name] {
			return fmt.Errorf("candidate third-party import requires contract review: %s", name)
		}
		if strings.HasSuffix(path, "/service.go") && (name == "github.com/gin-gonic/gin" || name == "net/http" || name == own+"internal/starter/httpinput" || name == own+"internal/starter/routecontract") {
			return fmt.Errorf("business service imports HTTP adapter: %s", name)
		}
	}
	return nil
}
