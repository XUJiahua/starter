//go:build linux && amd64

package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
)

func TestOfflineAgentCatalogCLIUsesCompleteBundleAndOneBoundedJSON(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	info := testfixture.AgentBuild()
	var stampBuf bytes.Buffer
	if err := agentBuildStamp([]string{"-revision", info.Revision, "-source-hash", info.SourceHash, "-build-id", info.BuildID}, &stampBuf); err != nil {
		t.Fatal(err)
	}
	pkg := "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	flags := "-s -w -buildid= -X " + pkg + ".Revision=" + info.Revision + " -X " + pkg + ".SourceHash=" + info.SourceHash + " -X " + pkg + ".BuildID=" + info.BuildID + " -X " + pkg + ".ReleaseStamp=" + string(stampBuf.Bytes()[:stampBuf.Len()-1])
	binary := filepath.Join(dir, "starteredge")
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags="+flags, "-o", binary, "github.com/flipped-aurora/gin-vue-admin/server/cmd/starteredge")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	if err := cmd.Run(); err != nil {
		t.Fatal("owned marked test binary preparation failed")
	}
	if err := os.Chmod(binary, 0755); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(binary)
	if err != nil {
		t.Fatal(err)
	}
	h := sha256.New()
	size, err := io.Copy(h, file)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	descriptor := agentartifact.Descriptor{Format: "starter-edge-artifact/v1", Filename: "starteredge", Info: info, GoVersion: runtime.Version(), Size: size, SHA256: hex.EncodeToString(h.Sum(nil))}
	raw, _ := json.Marshal(descriptor)
	if err = os.WriteFile(filepath.Join(dir, "starteredge-artifact.json"), raw, 0600); err != nil {
		t.Fatal(err)
	}
	input := agentartifact.CatalogInput{Format: "starter-edge-catalog-input/v1", Current: agentartifact.Reference{Directory: dir, Info: info, SHA256: descriptor.SHA256}}
	raw, _ = json.Marshal(input)
	path := filepath.Join(dir, "catalog.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	oldArgs, oldOut := os.Args, os.Stdout
	t.Cleanup(func() { os.Args = oldArgs; os.Stdout = oldOut })
	out, err := os.OpenFile(filepath.Join(dir, "stdout"), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	os.Stdout = out
	t.Setenv("STARTER_DATABASE_DSN", filepath.Join(dir, "operator.db"))
	invoke := func(command string, args ...string) error {
		os.Args = append([]string{"starterctl", command, "-driver", "sqlite"}, args...)
		return run()
	}
	if err = invoke("install"); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"-plan", path}, {"-plan", path, "-ack-stopped"}, {"-plan", path, "-plan-sha256", "0000000000000000000000000000000000000000000000000000000000000000"}, {"-plan", path, "-ack-stopped", "-tenant", "alpha"}} {
		if err = invoke("tunnel-agent-catalog-apply", args...); err == nil {
			t.Fatal("catalogue apply bypassed stopped/hash/flag contract")
		}
	}
	if err = out.Truncate(0); err != nil {
		t.Fatal(err)
	}
	out.Seek(0, 0)
	if err = invoke("tunnel-agent-catalog-plan", "-plan", path); err != nil {
		t.Fatal(err)
	}
	out.Seek(0, 0)
	decoder := json.NewDecoder(out)
	var plan tunnel.AgentCatalogPlan
	if err = decoder.Decode(&plan); err != nil || plan.Format != "starter-agent-catalog-plan/v1" || plan.Revision != 0 || plan.Bundles != 1 {
		t.Fatal("bounded CLI plan missing", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		t.Fatal("CLI output not one JSON document")
	}
	if err = invoke("tunnel-agent-catalog-apply", "-plan", path, "-ack-stopped", "-plan-sha256", plan.SHA256); err != nil {
		t.Fatal(err)
	}
	if err = invoke("tunnel-agent-catalog-apply", "-plan", path, "-ack-stopped", "-plan-sha256", plan.SHA256); err == nil {
		t.Fatal("stale operator plan repeated")
	}
	for name, data := range map[string][]byte{"unknown": append(raw[:len(raw)-1:len(raw)-1], []byte(`,"private-secret":"never expose"}`)...), "duplicate": append(raw[:len(raw)-1:len(raw)-1], []byte(`,"format":"starter-edge-catalog-input/v1"}`)...), "oversize": make([]byte, 8193)} {
		p := filepath.Join(dir, name+".json")
		if err = os.WriteFile(p, data, 0600); err != nil {
			t.Fatal(err)
		}
		if err = invoke("tunnel-agent-catalog-plan", "-plan", p); err == nil || strings.Contains(err.Error(), "never expose") {
			t.Fatal("unknown/duplicate/oversize input accepted")
		}
	}
	link := filepath.Join(dir, "link.json")
	if err = os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if err = invoke("tunnel-agent-catalog-plan", "-plan", link); err == nil {
		t.Fatal("symlink plan accepted")
	}
}
