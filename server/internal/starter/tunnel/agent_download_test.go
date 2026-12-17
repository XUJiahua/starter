//go:build linux && amd64

package tunnel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

func ownedDownloadBundle(t *testing.T) *agentartifact.Bundle {
	return ownedDownloadBundleInfo(t, testConnectionHello().Info)
}

func ownedDownloadBundleInfo(t *testing.T, info agentmeta.Info) *agentartifact.Bundle {
	t.Helper()
	dir := t.TempDir()
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("owned bundle root unavailable")
	}
	pkg := "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	flags := "-s -w -buildid= -X " + pkg + ".Revision=" + info.Revision + " -X " + pkg + ".SourceHash=" + info.SourceHash + " -X " + pkg + ".BuildID=" + info.BuildID + " -X " + pkg + ".ReleaseStamp=" + agentmeta.IdentityStamp(info)
	binary := filepath.Join(dir, "starteredge")
	cmd := exec.Command("go", "build", "-trimpath", "-buildvcs=false", "-ldflags="+flags, "-o", binary, "github.com/flipped-aurora/gin-vue-admin/server/cmd/starteredge")
	cmd.Env = append(os.Environ(), "GOOS=linux", "GOARCH=amd64", "CGO_ENABLED=0")
	if cmd.Run() != nil {
		t.Fatal("owned actual agent artifact build failed")
	}
	if os.Chmod(binary, 0755) != nil {
		t.Fatal("owned native executable permissions unavailable")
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
	d := agentartifact.Descriptor{Format: "starter-edge-artifact/v1", Filename: "starteredge", Info: info, GoVersion: runtime.Version(), Size: size, SHA256: hex.EncodeToString(h.Sum(nil))}
	b, _ := json.Marshal(d)
	if os.WriteFile(filepath.Join(dir, "starteredge-artifact.json"), b, 0600) != nil {
		t.Fatal("owned descriptor unavailable")
	}
	bundle, err := agentartifact.Load(dir, info)
	if err != nil {
		t.Fatal("actual approved artifact rejected")
	}
	return bundle
}

type heldDownloadWriter struct {
	http.ResponseWriter
	arrived chan<- struct{}
	ctx     context.Context
}

func (w heldDownloadWriter) Write([]byte) (int, error) {
	w.arrived <- struct{}{}
	<-w.ctx.Done()
	return 0, w.ctx.Err()
}

func TestAgentDownloadScopesActualBytesAndBoundsConcurrentCancellation(t *testing.T) {
	bundle := ownedDownloadBundle(t)
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	m, err := NewModule(context.Background(), f.db, ModuleOptions{Build: bundle.Descriptor().Info, AgentBundle: bundle, ConsoleURL: f.s.options.ConsoleURL, ApplicationHosts: f.s.options.AllowedHosts, Capture: func(context.Context, *http.Request) (SessionReference, error) { return fixtureReference(), nil }, Verify: func(context.Context, SessionReference) (identity.Principal, error) {
		return identity.FromContext(f.alice)
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if m.Close(ctx) != nil {
			t.Error("download handlers not joined")
		}
	})
	arrived := make(chan struct{}, 2)
	completed := make(chan error, 8)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Explicit fixture identities only. Production gets these through canonical
		// authentication middleware, never this local test path selector.
		who := f.alice
		tenant := "alpha"
		switch r.URL.Path {
		case "/anonymous":
			who = context.Background()
		case "/foreign-owner":
			who = f.bob
		case "/foreign-tenant":
			tenant = "beta"
		}
		ctx := r.Context()
		if p, e := identity.FromContext(who); e == nil {
			ctx = identity.WithPrincipal(ctx, p)
		}
		r = r.WithContext(ctx)
		output := w
		if r.URL.Path == "/held" {
			output = heldDownloadWriter{w, arrived, r.Context()}
		}
		e := m.serveAgentArtifact(output, r, tenant, agent.ID)
		if e != nil {
			if errors.Is(e, ErrCapacity) {
				w.WriteHeader(429)
			} else {
				w.WriteHeader(403)
			}
		}
		completed <- e
	}))
	server.Config.ConnContext = ConnectionContext
	server.Start()
	defer server.Close()
	client := &http.Client{Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	get := func(path string, rangeHeader bool) *http.Response {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, server.URL+path, nil)
		if rangeHeader {
			req.Header.Set("Range", "bytes=0-1")
		}
		res, e := client.Do(req)
		if e != nil {
			t.Fatal("owned download request failed")
		}
		return res
	}
	response := get("/download", false)
	h := sha256.New()
	n, e := io.Copy(h, response.Body)
	response.Body.Close()
	if e != nil || response.StatusCode != 200 || n != bundle.Descriptor().Size || hex.EncodeToString(h.Sum(nil)) != bundle.Descriptor().SHA256 || response.Header.Get("X-Starter-Artifact-SHA256") != bundle.Descriptor().SHA256 || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatal("actual delivered artifact identity/size/cache mismatch")
	}
	<-completed
	for _, path := range []string{"/anonymous", "/foreign-owner", "/foreign-tenant", "/download?release=untrusted"} {
		response = get(path, false)
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if response.StatusCode != 403 || response.Header.Get("X-Starter-Artifact-SHA256") != "" {
			t.Fatal("unapproved caller or request selected artifact")
		}
		<-completed
	}
	response = get("/download", true)
	response.Body.Close()
	if response.StatusCode != 403 {
		t.Fatal("partial range accepted")
	}
	<-completed
	// Two held writes consume exactly two slots. The third is rejected immediately
	// after scope checking. Drain closes only their owned frontend sockets and joins.
	failures := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() {
			res, e := client.Get(server.URL + "/held")
			if e == nil {
				var received int64
				received, e = io.Copy(io.Discard, res.Body)
				res.Body.Close()
				if e == nil && (res.StatusCode != http.StatusOK || received != bundle.Descriptor().Size) {
					e = ErrDraining
				}
			}
			failures <- e
		}()
	}
	for i := 0; i < 2; i++ {
		select {
		case <-arrived:
		case <-time.After(3 * time.Second):
			t.Fatal("download barrier not reached")
		}
	}
	response = get("/download", false)
	response.Body.Close()
	if response.StatusCode != 429 {
		t.Fatal("download capacity exceeded two")
	}
	<-completed
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err = m.Close(ctx); err != nil {
		t.Fatal("drain failed to cancel and join downloads")
	}
	for i := 0; i < 2; i++ {
		if e = <-failures; e == nil {
			t.Fatal("cancelled download appeared successful")
		}
		if e = <-completed; e == nil {
			t.Fatal("cancelled write appeared complete")
		}
	}
	if len(m.downloads) != 0 {
		t.Fatal("download slots leaked")
	}
	// A revoked artifact grant cannot be replaced by ordinary read permission.
	f.removePermission(t, "tunnel.agents.artifact")
	req := httptest.NewRequest(http.MethodGet, "http://local/download", nil).WithContext(f.alice)
	if err = m.serveAgentArtifact(httptest.NewRecorder(), req, "alpha", agent.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("revoked artifact permission bypassed")
	}
}
