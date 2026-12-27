package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"go.uber.org/zap"
)

func toggleConfig(f *adminFixture) config.Server {
	cfg := f.config
	cfg.System.RouterPrefix = "/api"
	cfg.Starter.Projects = true
	cfg.Starter.Auth.Mode = "local"
	cfg.Starter.Tunnel = config.StarterTunnel{ConsoleURL: "https://control.example"}
	return cfg
}

func toggleCall(t *testing.T, app *Application, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "control.example"
	if app.toggle != nil {
		r.Host = app.toggle.consoleHost
	}
	r.Header.Set("Content-Type", "application/json")
	if token != "" {
		r.Header.Set("x-token", token)
	}
	w := httptest.NewRecorder()
	app.Handler.ServeHTTP(w, r)
	return w
}

func enabledModules(t *testing.T, app *Application, token string) []string {
	t.Helper()
	w := toggleCall(t, app, "GET", "/api/starter/capabilities", token, "")
	var body struct {
		Data struct {
			EnabledModules []string `json:"enabledModules"`
		} `json:"data"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &body) != nil {
		t.Fatalf("capabilities: %d %s", w.Code, w.Body.String())
	}
	return body.Data.EnabledModules
}

func hasModule(list []string, id string) bool {
	for _, v := range list {
		if v == id {
			return true
		}
	}
	return false
}

func TestOnlineTunnelToggleStartsAndStopsTheModule(t *testing.T) {
	f := newAdminFixture(t, false)
	t.Setenv("STARTER_SESSION_KEY", "")
	t.Setenv("STARTER_PROVIDER_SECRET_KEY", "")
	mustAdmin(t, platformFixtureGrant(context.Background(), f.db, f.subject, true))
	mustAdmin(t, f.db.Create(&tunnel.Entry{ID: "19cd44e7-871c-428e-a320-e141281f75ce", BaseProfile: "website-independent", Profile: "website-independent", PublicHost: "edge.example", PublicHostname: "edge.example", Enabled: true, Version: 1}).Error)
	cfg := toggleConfig(f)

	app, err := NewApplication(f.db, cfg, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	stop := func(a *Application) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e := a.Close(ctx); e != nil {
			t.Fatal("tunnel workers did not join", e)
		}
	}
	// Initially off: no module (no workers) and no tunnel entry points.
	if app.toggle == nil || app.toggle.Module() != nil {
		t.Fatal("online-toggle tunnel started before it was enabled")
	}
	if hasModule(enabledModules(t, app, f.token), "tunnel") {
		t.Fatal("disabled tunnel advertised")
	}
	edge := httptest.NewRequest("GET", "/", nil)
	edge.Host = "edge.example"
	w := httptest.NewRecorder()
	app.Handler.ServeHTTP(w, edge)
	if w.Code != 404 {
		t.Fatalf("disabled gateway answered %d", w.Code)
	}
	if w = toggleCall(t, app, "GET", "/api/starter/tenants/alpha/tunnel/sites", f.token, ""); w.Code != 404 {
		t.Fatalf("disabled management route answered %d", w.Code)
	}
	if w = toggleCall(t, app, "POST", "/api/starter/platform/modules/tunnel/state", "", `{"enabled":true,"version":0,"reason":"x"}`); w.Code != 401 {
		t.Fatalf("anonymous toggle answered %d", w.Code)
	}

	// Enable: a module is built and published; capabilities change per request.
	w = toggleCall(t, app, "POST", "/api/starter/platform/modules/tunnel/state", f.token, `{"enabled":true,"version":0,"reason":"open edge"}`)
	if w.Code != 200 {
		t.Fatalf("enable: %d %s", w.Code, w.Body.String())
	}
	first := app.toggle.Module()
	if first == nil || !hasModule(enabledModules(t, app, f.token), "tunnel") {
		t.Fatal("enabled tunnel not running or not advertised")
	}
	// Every live management route is registered through the dispatcher.
	shapes := map[string]bool{}
	for _, r := range tunnel.RouteShapes() {
		shapes[r.Method+" "+r.Path] = true
	}
	for _, r := range first.ManagementRoutes() {
		if !shapes[r.Method+" "+r.Path] {
			t.Fatalf("management route missing from dispatcher: %s %s", r.Method, r.Path)
		}
	}
	if w = toggleCall(t, app, "GET", "/api/starter/platform/modules", f.token, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"enabled":true`) {
		t.Fatalf("module list: %d %s", w.Code, w.Body.String())
	}

	// Disable: the module is withdrawn and closed; entry points answer 404 again.
	if w = toggleCall(t, app, "POST", "/api/starter/platform/modules/tunnel/state", f.token, `{"enabled":false,"version":0,"reason":"stale"}`); w.Code != 409 {
		t.Fatalf("stale disable answered %d", w.Code)
	}
	if w = toggleCall(t, app, "POST", "/api/starter/platform/modules/tunnel/state", f.token, `{"enabled":false,"version":1,"reason":"close edge"}`); w.Code != 200 {
		t.Fatalf("disable: %d %s", w.Code, w.Body.String())
	}
	if app.toggle.Module() != nil || hasModule(enabledModules(t, app, f.token), "tunnel") {
		t.Fatal("disabled tunnel still running or advertised")
	}
	if e := first.Ready(context.Background()); !errors.Is(e, tunnel.ErrDraining) {
		t.Fatal("disabled module was not closed", e)
	}
	w = httptest.NewRecorder()
	app.Handler.ServeHTTP(w, edge)
	if w.Code != 404 {
		t.Fatalf("gateway after disable answered %d", w.Code)
	}

	// Re-enable, then a restart restores the recorded decision.
	if w = toggleCall(t, app, "POST", "/api/starter/platform/modules/tunnel/state", f.token, `{"enabled":true,"version":2,"reason":"reopen"}`); w.Code != 200 {
		t.Fatalf("re-enable: %d %s", w.Code, w.Body.String())
	}
	if second := app.toggle.Module(); second == nil || second == first {
		t.Fatal("re-enable did not build a fresh module")
	}
	stop(app)
	restarted, err := NewApplication(f.db, cfg, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	if restarted.toggle.Module() == nil {
		t.Fatal("restart did not restore the enabled tunnel")
	}
	stop(restarted)
}

func TestOnlineTunnelToggleUnavailableWithoutDeployment(t *testing.T) {
	f := newAdminFixture(t, false)
	mustAdmin(t, platformFixtureGrant(context.Background(), f.db, f.subject, true))
	cfg := toggleConfig(f)
	cfg.Starter.Tunnel = config.StarterTunnel{}
	app, err := NewApplication(f.db, cfg, zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(context.Background())
	w := toggleCall(t, app, "POST", "/api/starter/platform/modules/tunnel/state", f.token, `{"enabled":true,"version":0,"reason":"x"}`)
	if w.Code != http.StatusConflict || !strings.Contains(w.Body.String(), "module_unavailable") {
		t.Fatalf("unprepared module toggled: %d %s", w.Code, w.Body.String())
	}
	if w = toggleCall(t, app, "GET", "/api/starter/platform/modules", f.token, ""); w.Code != 200 || !strings.Contains(w.Body.String(), `"available":false`) {
		t.Fatalf("module list: %d %s", w.Code, w.Body.String())
	}
}

func TestTunnelManagementOnlyHTTPBoundariesAndRecovery(t *testing.T) {
	f := newAdminFixture(t, false)
	mustAdmin(t, platformFixtureGrant(t.Context(), f.db, f.subject, true))
	cfg := toggleConfig(f)
	cfg.Starter.Tunnel.ConsoleURL = "http://127.0.0.1:18904"
	// Disabled and management-only must not attempt to load downloads.
	cfg.Starter.Tunnel.AgentBundleDirectory = t.TempDir()
	app, e := NewApplication(f.db, cfg, zap.NewNop())
	mustAdmin(t, e)
	t.Cleanup(func() { _ = app.Close(context.Background()) })
	const domain = "/api/starter/platform/modules/tunnel/domain"
	const state = "/api/starter/platform/modules/tunnel/state"
	const body = `{"suffix":"apps.example.net","version":0,"reason":"control check"}`
	call := func(path, token, payload string, status int, contains string) {
		t.Helper()
		w := toggleCall(t, app, "POST", path, token, payload)
		if w.Code != status || !strings.Contains(w.Body.String(), contains) {
			t.Fatalf("%s: status %d, expected %d containing %s: %s", path, w.Code, status, contains, w.Body.String())
		}
	}
	call(domain, "", body, 401, "")
	call(domain, f.token, `{"suffix":"apps.example.net","version":0,"check":"passed","reason":"fake"}`, 400, "")
	call(domain, f.token, body, 200, `"check":"local"`)
	call(state, f.token, `{"version":1,"reason":"open","enabled":true}`, 409, "domain_not_ready")
	if app.toggle.Module() != nil {
		t.Fatal("failed enable published resources")
	}
	call(state, f.token, `{"version":1,"reason":"management","enabled":true,"managementOnly":true}`, 200, `"running":true`)
	if !hasModule(enabledModules(t, app, f.token), "tunnel") {
		t.Fatal("management unavailable")
	}
	reject := func() {
		t.Helper()
		for _, test := range []struct{ method, path string }{
			{"POST", "/api/starter/tunnel/agent/enroll"}, {"GET", "/api/starter/tunnel/agent/connect"}, {"GET", "/api/starter/tunnel/agent/catalog"},
			{"POST", "/api/starter/tenants/alpha/tunnel/agents/unknown/rotate"}, {"GET", "/api/starter/tenants/alpha/tunnel/agents/unknown/status"},
			{"POST", "/api/starter/tenants/alpha/tunnel/applications/unknown/launch"}, {"POST", "/api/starter/tenants/alpha/tunnel/applications/unknown/probe"},
		} {
			if w := toggleCall(t, app, test.method, test.path, f.token, `{}`); w.Code != 404 {
				t.Errorf("exposed %s: %d", test.path, w.Code)
			}
		}
		for _, host := range []string{"reports-0123456789abcdef.apps.example.net", "other.example.net"} {
			r := httptest.NewRequest("GET", "/api/health", nil)
			r.Host = host
			r.Header.Set("X-Forwarded-Host", app.toggle.consoleHost)
			w := httptest.NewRecorder()
			app.Handler.ServeHTTP(w, r)
			if w.Code != 404 {
				t.Errorf("console exposed on %q", host)
			}
		}
	}
	reject()
	mustAdmin(t, app.Close(t.Context()))
	app, e = NewApplication(f.db, cfg, zap.NewNop())
	mustAdmin(t, e)
	if app.toggle.Module() == nil {
		t.Fatal("management-only not restored")
	}
	reject()
	call(state, f.token, `{"version":2,"reason":"stop","enabled":false}`, 200, `"running":false`)
	if app.toggle.Module() != nil {
		t.Fatal("management-only shutdown failed")
	}
}

func TestTunnelWildcardVerifiedOriginRestoreAndFailedStart(t *testing.T) {
	f := newAdminFixture(t, false)
	mustAdmin(t, platformFixtureGrant(t.Context(), f.db, f.subject, true))
	cfg := toggleConfig(f)
	mustAdmin(t, f.db.Exec("INSERT INTO starter_platform_modules(module,enabled,version,updated_at,domain_suffix,domain_check,checked_at,checked_origin) VALUES('tunnel',FALSE,1,?,'apps.example.net','passed',?,?)", time.Now().UTC(), time.Now().UTC(), cfg.Starter.Tunnel.ConsoleURL).Error)
	const state = "/api/starter/platform/modules/tunnel/state"
	const on = `{"version":1,"enabled":true,"reason":"enable after check"}`
	broken := cfg
	broken.Starter.Tunnel.AgentBundleDirectory = t.TempDir()
	app, e := NewApplication(f.db, broken, zap.NewNop())
	mustAdmin(t, e)
	w := toggleCall(t, app, "POST", state, f.token, on)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "domain_no_agent") || app.toggle.Module() != nil {
		t.Fatal("invalid release published or misreported", w.Code)
	}
	mustAdmin(t, app.Close(t.Context()))
	app, e = NewApplication(f.db, cfg, zap.NewNop())
	mustAdmin(t, e)
	if w = toggleCall(t, app, "POST", state, f.token, on); w.Code != 200 || app.toggle.Module() == nil {
		t.Fatalf("activation after repair: %d %s", w.Code, w.Body.String())
	}
	mustAdmin(t, app.Close(t.Context()))
	app, e = NewApplication(f.db, cfg, zap.NewNop())
	mustAdmin(t, e)
	if app.toggle.Module() == nil {
		t.Fatal("approved ingress did not restore")
	}
	mustAdmin(t, app.Close(t.Context()))
	cfg.Starter.Tunnel.ConsoleURL = "https://replacement.example"
	app, e = NewApplication(f.db, cfg, zap.NewNop())
	mustAdmin(t, e)
	defer app.Close(context.Background())
	if app.toggle.Module() != nil {
		t.Fatal("old proof activated for a new origin")
	}
	if w = toggleCall(t, app, "GET", "/api/starter/platform/modules", f.token, ""); w.Code != 200 || strings.Contains(w.Body.String(), `"passed"`) || !strings.Contains(w.Body.String(), `"running":false`) {
		t.Fatal("wrong recovery presentation", w.Code)
	}
	if w = toggleCall(t, app, "POST", state, f.token, `{"version":2,"enabled":false,"reason":"recover"}`); w.Code != 200 {
		t.Fatal("operator cannot recover", w.Code)
	}
}

func TestTunnelManagementChoiceSurvivesBuildReplacement(t *testing.T) {
	f := newAdminFixture(t, false)
	mustAdmin(t, platformFixtureGrant(t.Context(), f.db, f.subject, true))
	cfg := toggleConfig(f)
	cfg.Starter.Tunnel.NoAgentBuild = true
	mustAdmin(t, f.db.Exec("INSERT INTO starter_platform_modules(module,enabled,version,updated_at,domain_suffix,domain_check,checked_at,checked_origin) VALUES('tunnel',FALSE,1,?,'apps.example.net','passed',?,?)", time.Now().UTC(), time.Now().UTC(), cfg.Starter.Tunnel.ConsoleURL).Error)
	const path = "/api/starter/platform/modules/tunnel/state"
	app, e := NewApplication(f.db, cfg, zap.NewNop())
	mustAdmin(t, e)
	w := toggleCall(t, app, "POST", path, f.token, `{"version":1,"enabled":true,"reason":"public"}`)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "domain_no_agent") || app.toggle.Module() != nil {
		t.Fatal("build without Agent activated", w.Code, w.Body.String())
	}
	w = toggleCall(t, app, "POST", path, f.token, `{"version":1,"enabled":true,"managementOnly":true,"reason":"manage"}`)
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"managementOnly":true`) || !strings.Contains(w.Body.String(), `"noAgentBuild":true`) {
		t.Fatal("missing management status", w.Code, w.Body.String())
	}
	mustAdmin(t, app.Close(t.Context()))
	cfg.Starter.Tunnel.NoAgentBuild = false
	app, e = NewApplication(f.db, cfg, zap.NewNop())
	mustAdmin(t, e)
	defer app.Close(context.Background())
	w = toggleCall(t, app, "GET", "/api/starter/platform/modules", f.token, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"managementOnly":true`) || !strings.Contains(w.Body.String(), `"check":"passed"`) || !strings.Contains(w.Body.String(), `"running":true`) {
		t.Fatal("choice changed after replacement", w.Code, w.Body.String())
	}
	w = toggleCall(t, app, "POST", "/api/starter/tunnel/agent/enroll", "", `{}`)
	if w.Code != 404 {
		t.Fatal("build replacement exposed a device route", w.Code)
	}
}

func TestApprovedCatalogCannotActivateOnHTTPConsole(t *testing.T) {
	f := newAdminFixture(t, false)
	mustAdmin(t, platformFixtureGrant(t.Context(), f.db, f.subject, true))
	mustAdmin(t, f.db.Create(&tunnel.Entry{ID: "19cd44e7-871c-428e-a320-e141281f75ce", BaseProfile: "website-independent", Profile: "website-independent", PublicHost: "a.example.net", PublicHostname: "a.example.net", Enabled: true, Version: 3}).Error)
	cfg := toggleConfig(f)
	cfg.Starter.Tunnel.ConsoleURL = "http://127.0.0.1:18904"
	cfg.Starter.Tunnel.NoAgentBuild = true
	app, err := NewApplication(f.db, cfg, zap.NewNop())
	mustAdmin(t, err)
	defer app.Close(context.Background())
	w := toggleCall(t, app, "GET", "/api/starter/platform/modules", f.token, "")
	if w.Code != 200 || !strings.Contains(w.Body.String(), `"localConsole":true`) || !strings.Contains(w.Body.String(), `"catalog":true`) {
		t.Fatal("HTTP console was not reported", w.Code)
	}
	w = toggleCall(t, app, "POST", "/api/starter/platform/modules/tunnel/state", f.token, `{"enabled":true,"version":0,"reason":"fixed entry"}`)
	if w.Code != 409 || !strings.Contains(w.Body.String(), "domain_https_required") || app.toggle.Module() != nil {
		t.Fatal("incompatible console offered activation", w.Code, w.Body.String())
	}
}
