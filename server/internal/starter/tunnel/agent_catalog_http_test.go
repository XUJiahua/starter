//go:build linux && amd64

package tunnel

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/routecontract"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
	"gorm.io/gorm"
)

func machineCatalogCredential(t *testing.T, a *agentRuntimeFixture) edge.Credential {
	t.Helper()
	raw, err := os.ReadFile(a.cfg.CredentialFile)
	if err != nil {
		t.Fatal("owned credential unavailable")
	}
	var c edge.Credential
	if json.Unmarshal(raw, &c) != nil {
		t.Fatal("owned credential invalid")
	}
	return c
}

func machineCatalogRequest(t *testing.T, a *agentRuntimeFixture, method, suffix string, h http.Header) (int, http.Header, []byte) {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: a.roots}, DisableKeepAlives: true}, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	req, err := http.NewRequest(method, a.cfg.ControlURL+routecontract.TunnelCatalogPath+suffix, nil)
	if err != nil {
		t.Fatal("bounded request invalid")
	}
	req.Header = h.Clone()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal("owned machine HTTPS request failed")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if err != nil || len(raw) > 8192 {
		t.Fatal("machine response unbounded")
	}
	return resp.StatusCode, resp.Header, raw
}

func TestMachineCatalogDefaultDoesNotSynthesizeDescriptorsAndChecksCredentialFirst(t *testing.T) {
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	c := machineCatalogCredential(t, a)
	status, headers, body := machineCatalogRequest(t, a, "GET", "", http.Header{})
	if status != 401 || strings.Contains(string(body), "catalogRevision") || headers.Get("Cache-Control") != "no-store" {
		t.Fatal("anonymous learnt operator catalogue")
	}
	status, headers, body = machineCatalogRequest(t, a, "GET", "", http.Header{"Authorization": []string{"Bearer " + c.Secret}})
	if status != 409 || headers.Get("X-Starter-Tunnel-Error") != "upgrade_catalog_not_configured" || strings.TrimSpace(string(body)) != "upgrade_catalog_not_configured" {
		t.Fatal("default current fabricated complete catalogue")
	}
	if _, err := edge.ReadCatalog(context.Background(), a.cfg); !errors.Is(err, edge.ErrCatalogNotConfigured) {
		t.Fatal("zero catalog client refusal changed")
	}
}

func TestMachineCatalogActualLoadedBundlesFiniteHTTPBoundariesAndLiveFences(t *testing.T) {
	catalog, current, _ := wireCatalogFixture(t)
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, current.Info, true, catalog)
	c := machineCatalogCredential(t, a)
	valid := http.Header{"Authorization": []string{"Bearer " + c.Secret}}
	status, headers, raw := machineCatalogRequest(t, a, "GET", "", valid)
	value, err := agentartifact.DecodeCatalogResponse(raw, c.AgentID, c.Generation)
	if status != 200 || err != nil || headers.Get("Cache-Control") != "no-store" || value.CatalogRevision != 1 || value.CatalogDigest != catalog.Digest() || len(value.Bundles) != 2 {
		t.Fatal("loaded immutable catalog response mismatch")
	}
	observation, err := edge.ReadCatalog(context.Background(), a.cfg)
	if err != nil || observation.AgentID() != c.AgentID || observation.Generation() != c.Generation || observation.Revision() != 1 || observation.Digest() != catalog.Digest() {
		t.Fatal("real HTTPS client/server binding failed")
	}
	if snapshot, ok := a.m.devices.snapshot(c.AgentID); ok || snapshot.Proof != (connectionProof{}) {
		t.Fatal("catalog read manufactured connection or admission")
	}
	for _, kind := range []string{"query", "bare query", "cookie", "origin", "x-token", "duplicate bearer", "bad bearer", "header budget", "POST"} {
		t.Run(kind, func(t *testing.T) {
			h := valid.Clone()
			method, suffix := "GET", ""
			switch kind {
			case "query":
				suffix = "?agentId=other"
			case "bare query":
				suffix = "?"
			case "cookie":
				h.Set("Cookie", "session=private-marker")
			case "origin":
				h.Set("Origin", "https://other.invalid")
			case "x-token":
				h.Set("X-Token", "private-marker")
			case "duplicate bearer":
				h.Add("Authorization", "Bearer "+c.Secret)
			case "bad bearer":
				h.Set("Authorization", "Bearer invalid")
			case "header budget":
				h.Set("X-Extra", strings.Repeat("a", 65536))
			case "POST":
				method = "POST"
			}
			status, _, body := machineCatalogRequest(t, a, method, suffix, h)
			want := 401
			if method == "POST" {
				want = 405
			}
			if status != want || strings.Contains(string(body), "catalogRevision") || strings.Contains(string(body), c.Secret) {
				t.Fatal("machine boundary leaked metadata or accepted hints")
			}
		})
	}
	// Same original two-device gate, no independent unbounded catalogue pool.
	a.m.deviceGate <- struct{}{}
	a.m.deviceGate <- struct{}{}
	status, headers, _ = machineCatalogRequest(t, a, "GET", "", valid)
	<-a.m.deviceGate
	<-a.m.deviceGate
	if status != 429 || headers.Get("X-Starter-Tunnel-Error") != "gateway_capacity" {
		t.Fatal("catalog bypassed original handshake capacity")
	}
	if err = a.f.db.Model(&agentCatalogState{}).Where("id=1").Update("revision", 2).Error; err != nil {
		t.Fatal("owned catalog mutation failed")
	}
	status, headers, raw = machineCatalogRequest(t, a, "GET", "", valid)
	if status != 409 || headers.Get("X-Starter-Tunnel-Error") != "upgrade_catalog_changed" || strings.Contains(string(raw), "bundles") {
		t.Fatal("DB/runtime pin mismatch served old catalogue")
	}
	if err = a.f.db.Model(&agentCatalogState{}).Where("id=1").Update("revision", 1).Error; err != nil {
		t.Fatal("owned catalog restore failed")
	}
	if err = a.f.db.Model(&Agent{}).Where("id=?", a.agent.ID).Update("generation", a.agent.Generation+1).Error; err != nil {
		t.Fatal("owned generation change failed")
	}
	// Generation without a credential hash change is observed, never copied from
	// a prior response; the old local credential cannot accept the new binding.
	status, _, raw = machineCatalogRequest(t, a, "GET", "", valid)
	if status != 200 {
		t.Fatal("live generation unavailable")
	}
	if _, err = agentartifact.DecodeCatalogResponse(raw, c.AgentID, c.Generation); err == nil {
		t.Fatal("historical generation response reused")
	}
	if _, err = edge.ReadCatalog(context.Background(), a.cfg); !errors.Is(err, edge.ErrCatalogRead) {
		t.Fatal("client accepted different live generation")
	}
	if err = a.f.db.Model(&Agent{}).Where("id=?", a.agent.ID).Update("credential_hash", "").Error; err != nil {
		t.Fatal("owned revocation failed")
	}
	status, _, raw = machineCatalogRequest(t, a, "GET", "", valid)
	if status != 401 || strings.Contains(string(raw), "bundles") {
		t.Fatal("revoked credential retained catalog access")
	}
}

func TestMachineCatalogDrainCancelsAndJoinsOriginalModuleRequest(t *testing.T) {
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	arrived := make(chan struct{})
	joined := make(chan struct{})
	done := make(chan error, 1)
	if err := a.f.db.Callback().Query().Before("gorm:query").Register("test:catalog_block_auth", func(tx *gorm.DB) {
		if !strings.Contains(tx.Statement.SQL.String(), "a.credential_hash=") {
			return
		}
		close(arrived)
		<-tx.Statement.Context.Done()
		close(joined)
	}); err != nil {
		t.Fatal("owned auth barrier unavailable")
	}
	t.Cleanup(func() { a.f.db.Callback().Query().Remove("test:catalog_block_auth") })
	go func() { _, err := edge.ReadCatalog(context.Background(), a.cfg); done <- err }()
	select {
	case <-arrived:
	case <-time.After(time.Second):
		a.m.Drain()
		t.Fatal("catalog did not reach real authentication query")
	}
	a.m.Drain()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := a.m.Close(ctx); err != nil {
		t.Fatal("Module did not join catalog handler")
	}
	select {
	case <-joined:
	case <-ctx.Done():
		t.Fatal("auth query ignored drain context")
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled request served catalog")
		}
	case <-ctx.Done():
		t.Fatal("owned TLS client did not join")
	}
	if len(a.m.deviceGate) != 0 {
		t.Fatal("drain leaked original device slot")
	}
}
