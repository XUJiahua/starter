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
	cfg.Starter.Tunnel = config.StarterTunnel{Enabled: true, OnlineToggle: true, ConsoleURL: "https://control.example", ApplicationHosts: []string{"edge.example"}}
	return cfg
}

func toggleCall(t *testing.T, app *Application, method, path, token, body string) *httptest.ResponseRecorder {
	t.Helper()
	r := httptest.NewRequest(method, path, strings.NewReader(body))
	r.Host = "control.example"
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
	if app.module != nil || app.toggle == nil || app.toggle.Module() != nil {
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
