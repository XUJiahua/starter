package edge

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

const registrationAgent = "11111111-1111-4111-8111-111111111111"
const registrationSite = "22222222-2222-4222-8222-222222222222"

func codeForTest(t *testing.T, origin string, generation int64, edit func(string) string) []byte {
	t.Helper()
	m := Registration{AgentID: registrationAgent, SiteID: registrationSite, TenantID: "test-tenant", Generation: generation, Version: 4, ControlOrigin: origin, ExpiresAt: time.Now().Add(time.Minute), Token: strings.Repeat("A", 43)}
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	if edit != nil {
		raw = []byte(edit(string(raw)))
	}
	return []byte("se1." + base64.RawURLEncoding.EncodeToString(raw))
}

func TestCodeBindingAndStrictFields(t *testing.T) {
	const origin = "https://control.example:9443"
	line := codeForTest(t, origin, 3, nil)
	if _, err := DecodeEnrollmentCode(line, registrationAgent, origin); err != nil {
		t.Fatal(err)
	}
	for _, bad := range [][]byte{
		append(line, '\n'), append(line, '='), []byte("se1." + strings.Repeat("A", 2045)), []byte("se2." + string(line[4:])),
		codeForTest(t, origin, 0, nil), codeForTest(t, "https://elsewhere.example", 3, nil),
		codeForTest(t, origin, 3, func(s string) string { return strings.Replace(s, registrationAgent, registrationSite, 1) }),
		codeForTest(t, origin, 3, func(s string) string { return strings.Replace(s, `"version":4`, `"version":4,"version":4`, 1) }),
		codeForTest(t, origin, 3, func(s string) string { return strings.Replace(s, `"version":4`, `"version":4,"VERSION":4`, 1) }),
		codeForTest(t, origin, 3, func(s string) string { return strings.Replace(s, `"version":4`, `"version":4,"host":"other"`, 1) }),
		codeForTest(t, origin, 3, func(s string) string {
			return strings.Replace(s, `"expiresAt":"`, `"expiresAt":"2000-01-01T00:00:00Z","old":"`, 1)
		}),
	} {
		if _, err := DecodeEnrollmentCode(bad, registrationAgent, origin); err == nil {
			t.Fatal("invalid code accepted")
		}
	}
	for _, bad := range []string{"http://control.example", "https://control.example:443", "https://control.example/", "https://CONTROL.EXAMPLE", "https://user@control.example", "https://control.example?a=b"} {
		if _, err := DecodeEnrollmentCode(codeForTest(t, bad, 2, nil), registrationAgent, bad); err == nil {
			t.Fatal("noncanonical control admitted")
		}
	}
}

func TestRegistrationRotationAtomicRecoveryAndOrigin(t *testing.T) {
	var requests atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := requests.Add(1)
		if n == 2 {
			w.WriteHeader(503)
			return
		}
		if n == 3 {
			w.WriteHeader(200)
			return
		} // committed but reply lost
		generation := int64(n + 1)
		if n == 1 {
			generation = 2
		}
		json.NewEncoder(w).Encode(map[string]any{"agentId": registrationAgent, "generation": generation, "secret": strings.Repeat("A", 43)})
	}))
	defer srv.Close()
	trustCertificates(t, srv.Certificate())
	dir := t.TempDir()
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("private directory unavailable")
	}
	cfg := Config{AgentID: registrationAgent, ControlURL: srv.URL, CredentialFile: filepath.Join(dir, "credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{8080}}}}
	attempt := func(g int64) error { return Register(t.Context(), cfg, codeForTest(t, srv.URL, g, nil)) }
	if err := attempt(2); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(cfg.CredentialFile)
	if err != nil || before.Mode().Perm() != 0600 {
		t.Fatal("new file not private")
	}
	store, err := openStore(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = attempt(3); !errors.Is(err, ErrAgentConfig) {
		t.Fatal("running instance allowed replacement")
	}
	store.close()
	if attempt(2) == nil || requests.Load() != 1 {
		t.Fatal("same generation sent to server")
	}
	for _, generation := range []int64{3, 4} {
		if !errors.Is(attempt(generation), ErrEnrollment) {
			t.Fatal("failed registration succeeded")
		}
		st, e := os.Stat(cfg.CredentialFile)
		if e != nil || !os.SameFile(before, st) {
			t.Fatal("failed attempt replaced old credential")
		}
	}
	if err = attempt(5); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(cfg.CredentialFile)
	if err != nil || os.SameFile(before, st) {
		t.Fatal("rotation was not an atomic replacement")
	}
	if entries, e := os.ReadDir(dir); e != nil || len(entries) != 1 {
		t.Fatal("unexpected material file")
	}
	changed := cfg
	changed.ControlURL = "https://localhost:" + strings.Split(srv.URL, ":")[2]
	if RunObservedWithBuild(t.Context(), changed, metadataInfo(), nil) != ErrAgentConfig {
		t.Fatal("changed origin used at runtime")
	}
	if _, err = ReadCatalog(t.Context(), changed); !errors.Is(err, ErrAgentConfig) {
		t.Fatal("catalog accepted changed origin")
	}
	changed = cfg
	changed.AgentID = registrationSite
	if RunObservedWithBuild(t.Context(), changed, metadataInfo(), nil) != ErrAgentConfig {
		t.Fatal("wrong device selected")
	}
	if os.Remove(cfg.CredentialFile) != nil || attempt(6) != nil || requests.Load() != 5 {
		t.Fatal("missing credential not recoverable")
	}
}

func TestScopePrecedesLocalPolicyAndDNS(t *testing.T) {
	scope := agentmeta.TargetScope{}
	called := false
	local := func(context.Context, string, string) (net.Conn, error) { called = true; return nil, ErrDenied }
	if _, err := scopedDialer(scope, local)(t.Context(), "tcp", "app.internal:80"); err != ErrDenied || called {
		t.Fatal("empty scope reached DNS")
	}
	header, _ := agentmeta.ScopeValue(registrationSite, registrationAgent, 2, 3, []string{"app.internal:80", "[::1]:8080"})
	scope, err := agentmeta.ReadScope(http.Header{agentmeta.ScopeHeader: {header}}, registrationSite, registrationAgent, 2)
	if err != nil {
		t.Fatal(err)
	}
	dial := scopedDialer(scope, local)
	if _, err = dial(t.Context(), "tcp", "other.internal:80"); err != ErrDenied || called {
		t.Fatal("out of scope reached local dialer")
	}
	if _, err = dial(t.Context(), "tcp", "app.internal:80"); err != ErrDenied || !called {
		t.Fatal("scope bypassed local refusal")
	}
	p, err := NewPolicy([]Rule{{CIDR: "::1/128", Host: "::1", Ports: []int{8080}}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	ips, code := p.approvedAddresses(t.Context(), "::1", "8080")
	if len(ips) != 1 || code != "" {
		t.Fatal("approved IPv6 literal rejected")
	}
}

// Exit without defers at either side of the publication boundary. An
// interrupted first registration must leave either no destination or a
// single-link usable credential. A private orphan must not block recovery.
func TestRegistrationInterruptedPublication(t *testing.T) {
	const phaseKey = "STARTER_TEST_PUBLICATION_BOUNDARY"
	config := func(dir string) Config {
		return Config{AgentID: registrationAgent, ControlURL: "https://control.example.test", CredentialFile: filepath.Join(dir, "credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{8080}}}}
	}
	if phase := os.Getenv(phaseKey); phase == "before" || phase == "after" {
		dir, err := os.Getwd()
		if err != nil {
			t.Fatal(err)
		}
		cfg := config(dir)
		store, err := openStore(cfg, true)
		if err != nil {
			t.Fatal(err)
		}
		file, temp, err := store.reserve()
		if err != nil {
			t.Fatal(err)
		}
		data, _ := json.Marshal(Credential{Format: CredentialFormat, ControlOrigin: cfg.ControlURL, AgentID: cfg.AgentID, Generation: 1, Secret: strings.Repeat("A", 43)})
		if _, err = file.Write(data); err != nil || file.Sync() != nil || file.Close() != nil {
			t.Fatal("write failed")
		}
		if phase == "after" && renameNew(int(store.dir.Fd()), temp, store.name) != nil {
			t.Fatal("publish failed")
		}
		os.Exit(41)
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"before", "after"} {
		t.Run(phase, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.Chmod(dir, 0700); err != nil {
				t.Fatal(err)
			}
			cmd := exec.CommandContext(t.Context(), exe, "-test.run=^TestRegistrationInterruptedPublication$")
			cmd.Dir = dir
			cmd.Env = append(os.Environ(), phaseKey+"="+phase)
			var exit *exec.ExitError
			if !errors.As(cmd.Run(), &exit) || exit.ExitCode() != 41 {
				t.Fatal("interruption boundary not reached")
			}
			cfg := config(dir)
			if err := CheckRegistration(cfg); err != nil {
				t.Fatal("interrupted registration blocked recovery")
			}
			st, err := os.Lstat(cfg.CredentialFile)
			if phase == "before" && !os.IsNotExist(err) || phase == "after" && (err != nil || st.Sys().(*syscall.Stat_t).Nlink != 1) {
				t.Fatal("partial publication")
			}
		})
	}
}

func TestRegistrationDoesNotReplaceForeignDestination(t *testing.T) {
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	cfg := Config{AgentID: registrationAgent, ControlURL: "https://control.example.test", CredentialFile: filepath.Join(dir, "credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{8080}}}}
	store, err := openStore(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	file, temp, err := store.reserve()
	if err != nil {
		t.Fatal(err)
	}
	if file.Close() != nil || os.WriteFile(cfg.CredentialFile, []byte("unrecognized"), 0600) != nil {
		t.Fatal("cannot create competing destination")
	}
	if renameNew(int(store.dir.Fd()), temp, store.name) == nil {
		t.Fatal("overwrote unrecognized destination")
	}
	store.close()
	if CheckRegistration(cfg) == nil {
		t.Fatal("unrecognized destination accepted")
	}
	if data, err := os.ReadFile(cfg.CredentialFile); err != nil || string(data) != "unrecognized" {
		t.Fatal("foreign file modified")
	}
}

func TestRegistrationRejectsUnsafeConfigurationFile(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{AgentID: registrationAgent, ControlURL: "https://console.example.test", CredentialFile: filepath.Join(dir, "credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{8080}}}}
	valid := filepath.Join(dir, "edge.json")
	link, fifo := filepath.Join(dir, "link"), filepath.Join(dir, "fifo")
	raw, err := json.Marshal(cfg)
	if err != nil || os.WriteFile(valid, raw, 0600) != nil || os.Symlink(valid, link) != nil || syscall.Mkfifo(fifo, 0600) != nil {
		t.Fatal("prepare config candidates")
	}
	if got, err := LoadConfig(valid); err != nil || got.AgentID != cfg.AgentID {
		t.Fatal("valid configuration refused")
	}
	if _, err = LoadConfig(link); !errors.Is(err, ErrAgentConfig) {
		t.Fatal("symlink to valid configuration accepted")
	}
	if err = os.Chmod(valid, 0666); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{valid, dir, fifo} {
		if _, err := LoadConfig(bad); !errors.Is(err, ErrAgentConfig) {
			t.Fatal("untrusted configuration accepted")
		}
	}
}

func TestRegistrationDoesNotFollowHTTPSRedirect(t *testing.T) {
	var received atomic.Int32
	destination := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { received.Add(1) }))
	defer destination.Close()
	var attempts atomic.Int32
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		attempts.Add(1)
		http.Redirect(w, r, destination.URL, http.StatusTemporaryRedirect)
	}))
	defer srv.Close()
	trustCertificates(t, srv.Certificate(), destination.Certificate())
	dir := t.TempDir()
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("private directory unavailable")
	}
	cfg := Config{AgentID: registrationAgent, ControlURL: srv.URL, CredentialFile: filepath.Join(dir, "credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{8080}}}}
	if err := Register(t.Context(), cfg, codeForTest(t, destination.URL, 2, nil)); !errors.Is(err, ErrAgentConfig) || attempts.Load() != 0 || received.Load() != 0 {
		t.Fatal("code selected its own origin")
	}
	out, err := RegisterObserved(t.Context(), cfg, codeForTest(t, srv.URL, 2, nil))
	if !errors.Is(err, ErrEnrollment) || out.HTTPStatus != http.StatusTemporaryRedirect || attempts.Load() != 1 || received.Load() != 0 {
		t.Fatal("registration followed redirect or repeated exchange")
	}
	if entries, err := os.ReadDir(dir); err != nil || len(entries) != 0 {
		t.Fatal("redirect left private output")
	}
}
