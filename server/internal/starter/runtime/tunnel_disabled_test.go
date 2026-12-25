package runtime

import (
	"context"
	"github.com/XUJiahua/starter/server/config"
	"go.uber.org/zap"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTunnelDisabledDoesNotRequireTablesSecretsOrEntrypoints(t *testing.T) {
	f := newAdminFixture(t, false)
	t.Setenv("STARTER_SESSION_KEY", "")
	t.Setenv("STARTER_PROVIDER_SECRET_KEY", "")
	// The disabled base needs no optional table access at all.
	for _, table := range []string{"starter_tunnel_agent_catalog", "starter_tunnel_health_samples", "starter_tunnel_health_delegations", "starter_tunnel_health_profiles", "starter_tunnel_health_capacity", "starter_tunnel_agent_approvals", "starter_tunnel_sessions", "starter_tunnel_tickets", "starter_tunnel_enrollments", "starter_tunnel_setups", "starter_tunnel_applications", "starter_tunnel_entries", "starter_tunnel_agents", "starter_tunnel_sites"} {
		if e := f.db.Exec("DROP TABLE " + table).Error; e != nil {
			t.Fatal(e)
		}
	}
	cfg := f.config
	cfg.System.RouterPrefix = "/api"
	cfg.Starter.Projects = true
	app, e := NewApplication(f.db, cfg, zap.NewNop())
	if e != nil || app.toggle != nil {
		t.Fatal("disabled tunnel required module resources")
	}
	for _, path := range []string{"/api/starter/tunnel/agent/enroll", "/api/starter/tunnel/agent/connect", "/api/starter/tunnel/agent/catalog", "/_starter/entry"} {
		r := httptest.NewRequest("GET", path, nil)
		r.Host = "unconfigured-app.example"
		w := httptest.NewRecorder()
		app.Handler.ServeHTTP(w, r)
		if w.Code != 404 {
			t.Fatal("disabled machine/gateway entry registered")
		}
	}
	if e = app.Close(context.Background()); e != nil {
		t.Fatal("disabled lifecycle failed")
	}
}
func TestEnabledTunnelRejectsIncompleteAssemblyBeforeIdentityDiscovery(t *testing.T) {
	cfg := config.Server{Starter: config.Starter{Projects: true, Tunnel: config.StarterTunnel{ConsoleURL: "https://console.example", ApplicationHosts: []string{"edge.example"}}}, System: config.System{RouterPrefix: "/api"}}
	if _, e := NewApplication(nil, cfg, zap.NewNop()); e == nil {
		t.Fatal("missing control OIDC config accepted")
	}
	if _, e := New(nil, cfg, zap.NewNop()); e == nil {
		t.Fatal("engine-only API silently dropped lifecycle")
	}
	cfg.Starter.OIDC = config.StarterOIDC{PublicBaseURL: "https://console.example/api"}
	for _, hosts := range [][]string{{"console.example:443"}, {"edge.example", "edge.example:8443"}, {"*.example"}, {}} {
		cfg.Starter.Tunnel.ApplicationHosts = hosts
		if _, e := NewApplication(nil, cfg, zap.NewNop()); e == nil {
			t.Fatal("conflicting/unbounded topology accepted")
		}
	}
}

func TestEnabledLocalTunnelUsesCanonicalOpaqueIdentityWithoutOIDCSecrets(t *testing.T) {
	f := newAdminFixture(t, false)
	t.Setenv("STARTER_SESSION_KEY", "")
	t.Setenv("STARTER_PROVIDER_SECRET_KEY", "")
	cfg := f.config
	cfg.System.RouterPrefix = "/api"
	cfg.Starter.Projects = true
	cfg.Starter.Auth.Mode = "local"
	cfg.Starter.Tunnel = config.StarterTunnel{ConsoleURL: "https://control.example", ApplicationHosts: []string{"edge.example"}}
	app, e := NewApplication(f.db, cfg, zap.NewNop())
	if e != nil {
		t.Fatal("local tunnel required retired/OIDC secret", e)
	}
	if app.toggle == nil || app.toggle.Module() != nil {
		t.Fatal("prepared local tunnel missing or started before it was enabled")
	}
	stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if e = app.Close(stop); e != nil {
		t.Fatal("local tunnel workers did not join", e)
	}
}

func TestTunnelRejectsAmbiguousCatalogAndSingleBundleBeforeAssembly(t *testing.T) {
	cfg := config.Server{Starter: config.Starter{Tunnel: config.StarterTunnel{ApplicationHosts: []string{"edge.example"}, AgentCatalogFile: "/private/catalog.json", AgentBundleDirectory: "/private/bundle"}}}
	if _, err := NewApplication(nil, cfg, zap.NewNop()); err == nil {
		t.Fatal("two overlapping artifact sources accepted")
	}
}
