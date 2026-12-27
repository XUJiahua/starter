//go:build unix

package oidcauth

import (
	"context"
	"crypto/tls"
	"encoding/base64"
	"encoding/json"
	"errors"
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

	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
)

func TestRecoveryRegistrationDirectoryUnderPermissiveUmask(t *testing.T) {
	if os.Getenv("STARTER_TEST_RESTORE_DIRECTORY_CHILD") != "1" {
		child := exec.Command(os.Args[0], "-test.run=^TestRecoveryRegistrationDirectoryUnderPermissiveUmask$", "-test.v")
		for _, value := range os.Environ() {
			if !strings.HasPrefix(value, "STARTER_TEST_RESTORE_DIRECTORY_CHILD=") {
				child.Env = append(child.Env, value)
			}
		}
		child.Env = append(child.Env, "STARTER_TEST_RESTORE_DIRECTORY_CHILD=1")
		raw, err := child.CombinedOutput()
		if err != nil {
			t.Fatal("isolated permissive-mask registration proof failed")
		}
		if !strings.Contains(string(raw), "private_directory_proof oldHTTP=0 newHTTP=1 oldMode=0755 newMode=0700") {
			t.Fatal("isolated proof incomplete")
		}
		return
	}
	// Only this isolated test child changes its process umask.
	syscall.Umask(0o022)
	unsafe := t.TempDir()
	info, err := os.Lstat(unsafe)
	restoreRequire(t, err, "actual TempDir leaf")
	if info.Mode().Perm() != 0755 {
		t.Fatal("permissive-mask negative control did not produce0755")
	}
	private := restorePrivateDirectory(t)
	const agentID = "11111111-1111-4111-8111-111111111111"
	var calls atomic.Int32
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "POST" || r.URL.Path != "/api/starter/tunnel/agent/enroll" {
			w.WriteHeader(400)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"agentId": agentID, "generation": 1, "secret": strings.Repeat("c", 43)})
	}))
	controlIdentity, _, _ := testutil.ProcessTrustedCertificate(t)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{controlIdentity}}
	server.StartTLS()
	defer server.Close()

	raw, err := json.Marshal(edge.Registration{TenantID: "fixture-tenant", ControlOrigin: server.URL, SiteID: "22222222-2222-4222-8222-222222222222", AgentID: agentID, Generation: 1, Version: 2, Token: strings.Repeat("A", 43), ExpiresAt: time.Now().Add(time.Minute)})
	restoreRequire(t, err, "private registration encoding")
	material := []byte("se1." + base64.RawURLEncoding.EncodeToString(raw))
	cfg := edge.Config{AgentID: agentID, ControlURL: server.URL, CredentialFile: filepath.Join(unsafe, "credential.json"), Rules: []edge.Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{8080}}}}
	observation, err := edge.RegisterObserved(context.Background(), cfg, material)
	if !errors.Is(err, edge.ErrAgentConfig) || observation.Stage != "private_output" || observation.Code != "invalid_configuration" || observation.HTTPStatus != 0 || calls.Load() != 0 {
		t.Fatal("unsafe TempDir leaf did not reject before HTTP")
	}
	if _, err = os.Lstat(cfg.CredentialFile); !os.IsNotExist(err) {
		t.Fatal("unsafe output was created")
	}
	cfg.CredentialFile = filepath.Join(private, "credential.json")
	observation, err = edge.RegisterObserved(context.Background(), cfg, material)
	if err != nil || observation.Stage != "complete" || observation.Code != "registered" || calls.Load() != 1 {
		t.Fatal("explicit private directory did not allow one normal TLS registration")
	}
	info, err = os.Lstat(cfg.CredentialFile)
	restoreRequire(t, err, "private credential identity")
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatal("credential lost private permissions")
	}
	t.Log("private_directory_proof oldHTTP=0 newHTTP=1 oldMode=0755 newMode=0700")
}
