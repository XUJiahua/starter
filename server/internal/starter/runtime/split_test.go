package runtime

import (
	"context"
	"database/sql/driver"
	"errors"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Both listeners use separate pools with the same disposable tenant store.
func splitPool(t *testing.T, f *adminFixture) *gorm.DB {
	t.Helper()
	var schema string
	mustAdmin(t, f.db.Raw("SELECT current_schema()").Scan(&schema).Error)
	u, err := url.Parse(os.Getenv("STARTER_TEST_POSTGRES_DSN"))
	mustAdmin(t, err)
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	db, err := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Discard})
	mustAdmin(t, err)
	pool, err := db.DB()
	mustAdmin(t, err)
	t.Cleanup(func() { pool.Close() })
	return db
}

func TestSplitRuntimeOwnsOnlyItsRoutes(t *testing.T) {
	if os.Getenv("STARTER_TEST_POSTGRES_DSN") == "" {
		t.Skip("disposable PostgreSQL required")
	}
	f := newAdminFixture(t, false)
	mustAdmin(t, platformFixtureGrant(t.Context(), f.db, f.subject, true))
	mustAdmin(t, f.db.Create(&tunnel.Entry{ID: "19cd44e7-871c-428e-a320-e141281f75ce", BaseProfile: "website-independent", Profile: "website-independent", PublicHost: "edge.example", PublicHostname: "edge.example", Enabled: true, Version: 1}).Error)
	cfg := toggleConfig(f)
	cfg.System.DbType = "pgsql"
	cfg.Starter.Modules = []string{"workorders"}
	cfg.Starter.Customers = true
	cfg.Starter.Attachments = true
	cfg.Starter.Operations = true
	cfg.Starter.ObserveTokenEnv = "STARTER_SPLIT_TEST"
	t.Setenv(cfg.Starter.ObserveTokenEnv, strings.Repeat("t", 40))
	makeApp := func(role config.RuntimeRole, db *gorm.DB) *Application {
		t.Helper()
		c := cfg
		c.Starter.RuntimeRole = role
		a, err := NewApplication(db, c, zap.NewNop())
		mustAdmin(t, err)
		t.Cleanup(func() { mustAdmin(t, a.Close(context.Background())) })
		return a
	}
	coreDB, edgeDB := splitPool(t, f), splitPool(t, f)
	core := makeApp(config.Core, coreDB)
	if core.toggle != nil || hasModule(enabledModules(t, core, f.token), "tunnel") {
		t.Fatal("core started the gateway")
	}
	edge := makeApp(config.Gateway, edgeDB)
	if edge.toggle == nil || edge.toggle.Enabled() {
		t.Fatal("gateway changed the persisted state")
	}
	const platform = "/api/starter/platform/modules"
	const state = platform + "/tunnel/state"
	const sites = "/api/starter/tenants/alpha/tunnel/sites"
	const caps = "/api/starter/capabilities"
	check := func(a *Application, method, path, token, body string, want int) {
		t.Helper()
		if w := toggleCall(t, a, method, path, token, body); w.Code != want {
			t.Fatalf("%s %s got %d want %d", method, path, w.Code, want)
		}
	}
	check(core, "GET", platform, f.token, "", 404)
	check(core, "POST", state, f.token, "{}", 404)
	check(core, "GET", sites, f.token, "", 404)
	check(core, "GET", "/api/starter/me", f.token, "", 200)
	check(core, "POST", "/api/starter/tunnel/agent/enroll", "", "{}", 404)
	check(edge, "GET", platform, "", "", 401)
	check(edge, "GET", platform, f.token, "", 200)
	check(edge, "POST", state, "", "{}", 401)
	check(edge, "POST", "/api/base/login", "", "{}", 404)
	for _, path := range []string{caps, "/api/starter/me", "/api/starter/tenants/alpha/projects", "/api/starter/tenants/alpha/workorders", "/api/starter/tenants/alpha/customers", "/api/starter/tenants/alpha/attachments", "/api/starter/tenants/alpha/members", "/"} {
		check(edge, "GET", path, f.token, "", 404)
	}
	for _, a := range []*Application{core, edge} {
		check(a, "GET", "/readyz", "", "", 200)
		check(a, "GET", "/metrics", "", "", 401)
		for _, host := range []string{"edge.example", "unknown.example"} {
			req := httptest.NewRequest("GET", caps, nil)
			req.Header.Set("x-token", f.token)
			req.Header.Set("X-Forwarded-Host", "control.example")
			req.Host = host
			out := httptest.NewRecorder()
			a.Handler.ServeHTTP(out, req)
			if out.Code != 404 {
				t.Fatal("non-console host reached console")
			}
		}
	}
	cfg.Starter.RuntimeRole = config.Gateway
	duplicate, err := NewApplication(splitPool(t, f), cfg, zap.NewNop())
	if err == nil {
		duplicate.Close(t.Context())
		t.Fatal("second gateway acquired ownership")
	}
	if !errors.Is(err, errGatewayOwner) {
		t.Fatalf("unexpected second gateway error %v", err)
	}
	mismatch := httptest.NewRequest("POST", state, strings.NewReader(`{"enabled":true,"version":0,"reason":"unconfirmed"}`))
	mismatch.Host = "control.example"
	mismatch.Header.Set("x-token", f.token)
	mismatch.Header.Set("If-Account-Match", "local:gva:672580da-3d12-4391-8be1-5e59ca16c7c0")
	refused := httptest.NewRecorder()
	edge.Handler.ServeHTTP(refused, mismatch)
	if refused.Code != 412 || edge.toggle.Enabled() {
		t.Fatal("gateway did not enforce actual session")
	}
	check(edge, "POST", state, f.token, `{"enabled":true,"version":0,"reason":"open gateway"}`, 200)
	if !edge.toggle.Enabled() || !hasModule(enabledModules(t, core, f.token), "tunnel") {
		t.Fatal("active gateway missing from console")
	}
	check(core, "GET", sites, f.token, "", 404)
	check(edge, "GET", sites, "", "", 401)
	check(edge, "GET", sites, f.token, "", 403)
	check(edge, "GET", "/api/starter/tunnel/agent/enroll", "", "", 405)
	check(edge, "POST", state, f.token, `{"enabled":false,"version":1,"reason":"close gateway"}`, 200)
	if hasModule(enabledModules(t, core, f.token), "tunnel") {
		t.Fatal("still advertising disabled tunnel")
	}
	check(edge, "POST", state, f.token, `{"enabled":true,"version":2,"reason":"open again"}`, 200)
	edge.Drain()
	// An already authenticated call queued behind a previous decision must not
	// commit another switch once the gateway has begun shutting down.
	for _, on := range []bool{true, false} {
		committed := false
		err := edge.toggle.Apply(identityadmin.ModuleStateInput{Enabled: on}, func() error {
			committed = true
			return nil
		})
		if !errors.Is(err, errTunnelStopped) || committed {
			t.Fatal("draining gateway accepted a queued switch")
		}
	}
	mustAdmin(t, edge.Close(t.Context()))
	check(core, "GET", "/readyz", "", "", 200)
	check(core, "GET", "/api/starter/me", f.token, "", 200)
	if hasModule(enabledModules(t, core, f.token), "tunnel") {
		t.Fatal("advertised offline gateway")
	}
	restarted := makeApp(config.Gateway, edgeDB)
	if !restarted.toggle.Enabled() || !hasModule(enabledModules(t, core, f.token), "tunnel") {
		t.Fatal("restart did not restore committed state")
	}
	// Lose the actual dedicated PostgreSQL session, without terminating a
	// different process or touching its pool. This owner must never reconnect.
	_ = restarted.toggle.owner.conn.Raw(func(any) error { return driver.ErrBadConn })
	select {
	case <-restarted.OwnershipLost():
	case <-time.After(5 * time.Second):
		t.Fatal("loss of ownership was not reported")
	}
	check(restarted, "GET", "/readyz", "", "", 503)
	check(restarted, "GET", sites, f.token, "", 503)
	check(restarted, "POST", state, f.token, "{}", 503)
	check(core, "GET", "/api/starter/me", f.token, "", 200)
	if hasModule(enabledModules(t, core, f.token), "tunnel") {
		t.Fatal("lost gateway still advertised")
	}
	mustAdmin(t, restarted.Close(t.Context()))
	last := makeApp(config.Gateway, edgeDB)
	check(last, "POST", state, f.token, `{"enabled":false,"version":3,"reason":"restore combined"}`, 200)
	mustAdmin(t, last.Close(t.Context()))
	mustAdmin(t, core.Close(t.Context()))
	combined := makeApp(config.Combined, coreDB)
	check(combined, "GET", "/api/starter/me", f.token, "", 200)
	check(combined, "GET", platform, f.token, "", 200)
	if hasModule(enabledModules(t, combined, f.token), "tunnel") {
		t.Fatal("combined rollback undid last decision")
	}
}
