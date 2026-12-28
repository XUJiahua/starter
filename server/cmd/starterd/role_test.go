package main

import (
	"context"
	"net/http/httptest"
	"net/url"
	"os"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	starterruntime "github.com/XUJiahua/starter/server/internal/starter/runtime"
	"github.com/google/uuid"
	"go.uber.org/zap"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// An exclusive database and login role are created inside the disposable test
// cluster. The actual deployment grant file is the positive control.
func TestRuntimeRoleCurrentSchemaAndExcessGrants(t *testing.T) {
	dsn := os.Getenv("STARTER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("requires disposable STARTER_TEST_POSTGRES_DSN with CREATE DATABASE/ROLE")
	}
	open := func(value string) *gorm.DB {
		t.Helper()
		db, e := gorm.Open(postgres.Open(value), &gorm.Config{Logger: logger.Discard})
		if e != nil {
			t.Fatal("test database unavailable")
		}
		return db
	}
	control := open(dsn)
	conn, _ := control.DB()
	t.Cleanup(func() { conn.Close() })
	name := "identity_role_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	app := name + "_app"
	exec := func(db *gorm.DB, query string) {
		t.Helper()
		if e := db.Exec(query).Error; e != nil {
			t.Fatalf("test SQL setup failed: %v", e)
		}
	}
	exec(control, `CREATE ROLE "`+app+`" LOGIN PASSWORD '`+name+`' NOINHERIT`)
	t.Cleanup(func() {
		if e := control.Exec(`DROP ROLE "` + app + `"`).Error; e != nil {
			t.Error("owned test role cleanup failed")
		}
	})
	exec(control, `CREATE DATABASE "`+name+`"`)
	t.Cleanup(func() {
		if e := control.Exec(`DROP DATABASE "` + name + `" WITH (FORCE)`).Error; e != nil {
			t.Error("owned test database cleanup failed")
		}
	})
	address, e := url.Parse(dsn)
	if e != nil {
		t.Fatal(e)
	}
	address.Path = "/" + name
	owner := open(address.String())
	ownerSQL, _ := owner.DB()
	t.Cleanup(func() { ownerSQL.Close() })
	if e = migrate.Install(context.Background(), owner); e != nil {
		t.Fatal(e)
	}
	raw, e := os.ReadFile("../../../deploy/starter/runtime-grants.sql")
	if e != nil {
		t.Fatal(e)
	}
	lines := []string{}
	for _, line := range strings.Split(string(raw), "\n") {
		if !strings.HasPrefix(line, "\\set") && !strings.HasPrefix(line, "--") {
			lines = append(lines, line)
		}
	}
	grants := strings.ReplaceAll(strings.ReplaceAll(strings.Join(lines, "\n"), `:"app_role"`, `"`+app+`"`), `:'app_role'`, `'`+app+`'`)
	// psql's two gexec statements are server-generated quoted GRANT/REVOKE SQL.
	grants = strings.ReplaceAll(grants, " \\gexec", ";")
	for _, statement := range strings.Split(grants, ";") {
		statement = strings.TrimSpace(statement)
		if statement == "" {
			continue
		}
		if strings.HasPrefix(statement, "SELECT format(") {
			var sql string
			if e := owner.Raw(statement).Scan(&sql).Error; e != nil {
				t.Fatal(e)
			}
			exec(owner, sql)
		} else {
			exec(owner, statement)
		}
	}
	address.User = url.UserPassword(app, name)
	runtime := open(address.String())
	runtimeSQL, _ := runtime.DB()
	t.Cleanup(func() { runtimeSQL.Close() })
	if e := runtimeRole(context.Background(), runtime); e != nil {
		t.Fatalf("actual least-privilege grants rejected: %v", e)
	}
	if e := runtimeRole(context.Background(), owner); e == nil {
		t.Fatal("operator credentials accepted")
	}
	// Probe the real readiness handler with production DB settings and grants.
	// Static assets are release-build input, not a prerequisite of this PG test.
	t.Setenv("STARTER_ROLE_TEST_OBSERVE", strings.Repeat("o", 40))
	cfg, e := readConfig(func(key string) string {
		return map[string]string{"STARTER_LISTEN": "127.0.0.1:18904", "STARTER_PUBLIC_URL": "http://127.0.0.1:18904", "STARTER_DATABASE_DSN": address.String(), "STARTER_LOOPBACK_TEST": "1", "STARTER_OBSERVE_TOKEN": strings.Repeat("o", 40)}[key]
	})
	if e != nil {
		t.Fatal(e)
	}
	cfg.Server.Starter.ObserveTokenEnv = "STARTER_ROLE_TEST_OBSERVE"
	cfg.Server.Starter.WebUI = false
	// Startup, health and readiness are read paths. Enforce that in PostgreSQL,
	// while the separate operator connection performs the grant controls.
	runtimeSQL.SetMaxOpenConns(1)
	if _, e := runtimeSQL.Exec("SET default_transaction_read_only=on"); e != nil {
		t.Fatal(e)
	}
	application, e := starterruntime.NewApplication(runtime, cfg.Server, zap.NewNop())
	if e != nil {
		t.Fatal(e)
	}
	defer application.Close(context.Background())
	probeFor := func(t *testing.T, application *starterruntime.Application) func(string, int) {
		return func(path string, status int) {
			t.Helper()
			w := httptest.NewRecorder()
			req := httptest.NewRequest("GET", path, nil)
			req.Host = "127.0.0.1:18904"
			application.Handler.ServeHTTP(w, req)
			if w.Code != status {
				t.Fatalf("%s status=%d, want %d", path, w.Code, status)
			}
		}
	}
	probe := probeFor(t, application)
	probe("/", 404)
	probe("/api/health", 200)
	tableChecks := 0
	if err := runtime.Callback().Row().After("gorm:row").Register("count_probe_grants", func(tx *gorm.DB) {
		if strings.Contains(tx.Statement.SQL.String(), "has_table_privilege") {
			tableChecks++
		}
	}); err != nil {
		t.Fatal(err)
	}
	probe("/readyz", 200)
	if tableChecks < 1 || tableChecks > 2 {
		t.Errorf("readiness made %d table privilege round trips", tableChecks)
	}
	for _, table := range []string{"starter_identity_audit_events", "starter_audit_events", "starter_customers", "starter_attachments", "starter_workorders", "starter_oidc_logout_states", "starter_tunnel_applications", "starter_tunnel_health_samples"} {
		exec(owner, "REVOKE INSERT ON "+table+` FROM "`+app+`"`)
		probe("/readyz", 503)
		probe("/api/health", 200)
		exec(owner, "GRANT INSERT ON "+table+` TO "`+app+`"`)
		probe("/readyz", 200)
	}
	for _, grant := range []string{
		"INSERT ON starter_v2_schema_migrations", "UPDATE (checksum) ON starter_v2_schema_migrations",
		"DELETE ON starter_attachment_imports", "UPDATE ON starter_customer_imports",
		"UPDATE (actor) ON starter_identity_audit_events", "DELETE ON starter_audit_events",
		"DELETE ON starter_accounts", "DELETE ON starter_tenants", "DELETE ON starter_oidc_providers",
		"DELETE ON starter_platform_modules", "DELETE ON starter_tunnel_applications", "DELETE ON starter_tunnel_setups",
		"UPDATE (id) ON starter_tunnel_health_samples", "INSERT ON starter_tunnel_health_capacity", "UPDATE ON starter_tunnel_health_capacity",
		"UPDATE (enabled) ON starter_tunnel_entries", "DELETE ON starter_tunnel_agent_catalog",
		"TRUNCATE ON starter_projects", "REFERENCES (id) ON starter_workorders", "TRIGGER ON starter_sessions",
	} {
		t.Run(grant, func(t *testing.T) {
			exec(owner, "GRANT "+grant+` TO "`+app+`"`)
			// PostgreSQL's table-wide REVOKE also drops column grants. Restore
			// the fixture's original lock-only privilege after this negative.
			if grant == "UPDATE ON starter_tunnel_health_capacity" {
				defer exec(owner, `GRANT UPDATE(id) ON starter_tunnel_health_capacity TO "`+app+`"`)
			}
			defer exec(owner, "REVOKE "+grant+` FROM "`+app+`"`)
			if e := runtimeRole(context.Background(), runtime); e == nil {
				t.Fatalf("accepted excess privilege: %s", grant)
			}
		})
	}
	if e := runtimeRole(context.Background(), runtime); e != nil {
		t.Fatal("revoking excess grants did not restore valid runtime")
	}

	probe("/readyz", 200)
	// The same installation can be split without granting ownership. Readiness
	// only depends on the workload served by this listener.
	if e = application.Close(t.Context()); e != nil {
		t.Fatal(e)
	}
	for _, role := range []config.RuntimeRole{config.Core, config.Gateway} {
		t.Run(string(role), func(t *testing.T) {
			c := cfg.Server
			c.Starter.RuntimeRole = role
			working := open(address.String())
			pool, err := working.DB()
			if err != nil {
				t.Fatal(err)
			}
			defer pool.Close()
			application, err := starterruntime.NewApplication(working, c, zap.NewNop())
			if err != nil {
				t.Fatal(err)
			}
			defer application.Close(context.Background())
			probe := probeFor(t, application)
			probe("/readyz", 200)
			for _, tc := range []struct {
				table  string
				needed bool
			}{
				{"starter_workorders", role == config.Core},
				{"starter_tunnel_applications", role == config.Gateway},
				{"starter_identity_audit_events", true},
			} {
				exec(owner, "REVOKE INSERT ON "+tc.table+` FROM "`+app+`"`)
				if tc.needed {
					probe("/readyz", 503)
				} else {
					probe("/readyz", 200)
				}
				probe("/api/health", 200)
				exec(owner, "GRANT INSERT ON "+tc.table+` TO "`+app+`"`)
				probe("/readyz", 200)
			}
		})
	}
	// Only the owner of the built-in function may change its ACL. Exercise
	// hardened deployments inside this disposable database when permitted.
	var ownsUnlock bool
	if err := owner.Raw(`SELECT pg_has_role(proowner, 'USAGE') FROM pg_proc
 WHERE oid='pg_catalog.pg_advisory_unlock(integer,integer)'::regprocedure`).Scan(&ownsUnlock).Error; err != nil {
		t.Fatal(err)
	}
	if ownsUnlock {
		exec(owner, "REVOKE EXECUTE ON FUNCTION pg_catalog.pg_advisory_unlock(integer, integer) FROM PUBLIC")
		c := cfg.Server
		c.Starter.RuntimeRole = config.Gateway
		working := open(address.String())
		pool, err := working.DB()
		if err != nil {
			t.Fatal(err)
		}
		defer pool.Close()
		if unsafe, err := starterruntime.NewApplication(working, c, zap.NewNop()); err == nil {
			unsafe.Close(t.Context())
			t.Fatal("gateway started without permission to withdraw the running marker")
		}
	}
}
