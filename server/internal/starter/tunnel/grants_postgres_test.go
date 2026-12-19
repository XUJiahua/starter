package tunnel

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// The mandatory dedicated grants runner provides its own disposable cluster.
// Ordinary race DSNs need only CREATE SCHEMA and are not reused as this fixture.
func TestPostgresRequiredDMLGrants(t *testing.T) {
	dsn := os.Getenv("STARTER_TEST_TUNNEL_GRANTS_DSN")
	if dsn == "" {
		t.Skip("run scripts/verify-tunnel-grants.py for the independent required grants fixture")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	admin, e := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if e != nil {
		t.Fatal("dedicated grants PG unavailable")
	}
	pool, e := admin.DB()
	if e != nil {
		t.Fatal("dedicated grants pool unavailable")
	}
	pool.SetMaxOpenConns(1)
	pool.SetMaxIdleConns(1)
	t.Cleanup(func() { pool.Close() })
	suffix := strings.ReplaceAll(uuid.NewString(), "-", "")
	schema := "tunnel_grants_" + suffix
	role := "tunnel_app_" + suffix
	if e = admin.WithContext(ctx).Exec("CREATE SCHEMA " + schema).Error; e != nil {
		t.Fatal("grants schema creation failed")
	}
	roleCreated := false
	var roleOID int64
	t.Cleanup(func() {
		cleanup, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if e := admin.WithContext(cleanup).Exec("DROP SCHEMA " + schema + " CASCADE").Error; e != nil {
			t.Error("grants schema cleanup failed")
		}
		if roleCreated {
			var current int64
			if e := admin.WithContext(cleanup).Raw("SELECT oid::bigint FROM pg_roles WHERE rolname=?", role).Scan(&current).Error; e != nil || current != roleOID {
				t.Error("grants role identity changed; retained")
				return
			}
			if e := admin.WithContext(cleanup).Exec("REVOKE EXECUTE ON FUNCTION " + quotaLockFunction + " FROM " + role).Error; e != nil {
				t.Error("quota function role grant cleanup failed")
			}
			if e := admin.WithContext(cleanup).Exec("DROP ROLE " + role).Error; e != nil {
				t.Error("grants role cleanup failed")
			}
		}
	})
	if e = admin.WithContext(ctx).Exec("SET search_path TO " + schema).Error; e != nil {
		t.Fatal("grants search path failed")
	}
	if e = migrate.Install(ctx, admin); e != nil {
		t.Fatal("grants fixture installation failed")
	}
	secret := make([]byte, 32)
	if _, e = rand.Read(secret); e != nil {
		t.Fatal("grants credential entropy failed")
	}
	// Only generated hex/UUID identifiers enter this utility SQL; logger is Discard.
	if e = admin.WithContext(ctx).Exec("CREATE ROLE " + role + " LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOINHERIT NOBYPASSRLS NOREPLICATION PASSWORD '" + hex.EncodeToString(secret) + "'").Error; e != nil {
		t.Fatal("grants role creation failed")
	}
	roleCreated = true
	if e = admin.WithContext(ctx).Raw("SELECT oid::bigint FROM pg_roles WHERE rolname=?", role).Scan(&roleOID).Error; e != nil || roleOID == 0 {
		t.Fatal("grants role identity unavailable")
	}
	if e = admin.WithContext(ctx).Exec("GRANT USAGE ON SCHEMA " + schema + " TO " + role).Error; e != nil {
		t.Fatal("grants schema usage failed")
	}
	u, e := url.Parse(dsn)
	if e != nil {
		t.Fatal("grants fixture DSN invalid")
	}
	u.User = url.UserPassword(role, hex.EncodeToString(secret))
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	app, e := gorm.Open(postgres.Open(u.String()), &gorm.Config{Logger: logger.Discard})
	if e != nil {
		t.Fatal("minimum app login failed")
	}
	appPool, e := app.DB()
	if e != nil {
		t.Fatal("minimum app pool failed")
	}
	defer appPool.Close()
	appPool.SetMaxOpenConns(1)
	var current string
	if e = app.WithContext(ctx).Raw("SELECT current_user").Scan(&current).Error; e != nil || current != role {
		t.Fatal("minimum role not in use")
	}
	// This is the dedicated disposable cluster, never the ordinary race DSN.
	// Save/restore the exact PUBLIC execute state to test a real missing grant.
	var publicExecute bool
	if e = admin.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM pg_proc p CROSS JOIN LATERAL aclexplode(COALESCE(p.proacl,acldefault('f',p.proowner))) a WHERE p.oid=CAST(? AS regprocedure) AND a.grantee=0 AND a.privilege_type='EXECUTE')`, quotaLockFunction).Scan(&publicExecute).Error; e != nil {
		t.Fatal("public function ACL unavailable")
	}
	if e = admin.WithContext(ctx).Exec("REVOKE EXECUTE ON FUNCTION " + quotaLockFunction + " FROM PUBLIC").Error; e != nil {
		t.Fatal("private fixture function ACL setup failed")
	}
	t.Cleanup(func() {
		if publicExecute {
			if e := admin.Exec("GRANT EXECUTE ON FUNCTION " + quotaLockFunction + " TO PUBLIC").Error; e != nil {
				t.Error("private fixture function ACL restore failed")
			}
		}
	})
	cases := []struct {
		name, table, missing string
		readOnly             bool
		missingFunction      bool
	}{
		{name: "exact minimum accepted"},
		{name: "resource insert missing", table: "starter_tunnel_sites", missing: "INSERT"},
		{name: "resource update missing", table: "starter_tunnel_agents", missing: "UPDATE"},
		{name: "catalog read missing", table: "starter_tunnel_agent_catalog", missing: "SELECT"},
		{name: "entry read missing", table: "starter_tunnel_entries", missing: "SELECT"},
		{name: "setup update missing", table: "starter_tunnel_setups", missing: "UPDATE"},
		{name: "app insert missing", table: "starter_tunnel_applications", missing: "INSERT"},
		{name: "enrollment delete missing", table: "starter_tunnel_enrollments", missing: "DELETE"},
		{name: "ticket delete missing", table: "starter_tunnel_tickets", missing: "DELETE"},
		{name: "session delete missing", table: "starter_tunnel_sessions", missing: "DELETE"},
		{name: "pending select missing", table: "starter_tunnel_logout_pending", missing: "SELECT"},
		{name: "pending insert missing", table: "starter_tunnel_logout_pending", missing: "INSERT"},
		{name: "pending update missing", table: "starter_tunnel_logout_pending", missing: "UPDATE"},
		{name: "pending delete missing", table: "starter_tunnel_logout_pending", missing: "DELETE"},
		{name: "health profile update missing", table: "starter_tunnel_health_profiles", missing: "UPDATE"},
		{name: "health delegation insert missing", table: "starter_tunnel_health_delegations", missing: "INSERT"},
		{name: "health history delete missing", table: "starter_tunnel_health_samples", missing: "DELETE"},
		{name: "health capacity lock missing", table: "starter_tunnel_health_capacity", missing: "UPDATE(id)"},
		{name: "read only rejected", readOnly: true},
		{name: "quota function execute missing", missingFunction: true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if e := admin.WithContext(ctx).Exec("REVOKE ALL ON ALL TABLES IN SCHEMA " + schema + " FROM " + role).Error; e != nil {
				t.Fatal("fixture grant reset failed")
			}
			for table := range schemaColumns {
				privileges := []string{"SELECT"}
				if !c.readOnly && table != "starter_tunnel_entries" && table != "starter_tunnel_agent_catalog" {
					switch table {
					case "starter_tunnel_health_capacity":
						privileges = append(privileges, "UPDATE(id)")
					case "starter_tunnel_health_samples":
						privileges = append(privileges, "INSERT", "DELETE")
					case "starter_tunnel_enrollments", "starter_tunnel_tickets", "starter_tunnel_sessions", "starter_tunnel_logout_pending":
						privileges = append(privileges, "INSERT", "UPDATE", "DELETE")
					default:
						privileges = append(privileges, "INSERT", "UPDATE")
					}
				}
				selected := []string{}
				for _, p := range privileges {
					if table != c.table || p != c.missing {
						selected = append(selected, p)
					}
				}
				if len(selected) == 0 {
					continue
				}
				if e := admin.WithContext(ctx).Exec("GRANT " + strings.Join(selected, ",") + " ON " + schema + "." + table + " TO " + role).Error; e != nil {
					t.Fatal("fixture grant assignment failed")
				}
			}
			command := "GRANT EXECUTE ON FUNCTION " + quotaLockFunction + " TO " + role
			if c.missingFunction {
				command = "REVOKE EXECUTE ON FUNCTION " + quotaLockFunction + " FROM " + role
			}
			if e := admin.WithContext(ctx).Exec(command).Error; e != nil {
				t.Fatal("fixture function grant setup failed")
			}
			err := CheckSchema(ctx, app)
			if c.table == "" && !c.readOnly && !c.missingFunction {
				if err != nil {
					t.Fatal("exact minimum grants refused")
				}
				for _, privilege := range []string{"SELECT", "INSERT", "UPDATE", "DELETE"} {
					var allowed bool
					if e := app.WithContext(ctx).Raw("SELECT has_table_privilege(current_user,CAST(? AS regclass),?)", "starter_tunnel_logout_pending", privilege).Scan(&allowed).Error; e != nil || !allowed {
						t.Fatal("pending logout minimum privilege missing")
					}
				}
				for _, privilege := range []string{"INSERT", "UPDATE", "DELETE"} {
					var allowed bool
					if e := app.WithContext(ctx).Raw("SELECT has_table_privilege(current_user,CAST(? AS regclass),?)", "starter_tunnel_entries", privilege).Scan(&allowed).Error; e != nil || allowed {
						t.Fatal("entry operator privilege leaked to runtime")
					}
				}
				for _, table := range []string{"starter_tunnel_sites", "starter_tunnel_agents", "starter_tunnel_applications", "starter_tunnel_setups", "starter_tunnel_entries"} {
					var allowed bool
					if e := app.WithContext(ctx).Raw("SELECT has_table_privilege(current_user,CAST(? AS regclass),'DELETE')", table).Scan(&allowed).Error; e != nil || allowed {
						t.Fatal("resource DELETE privilege expanded")
					}
				}
				for table, denied := range map[string][]string{"starter_tunnel_agent_catalog": {"INSERT", "UPDATE", "DELETE"}, "starter_tunnel_health_capacity": {"INSERT", "DELETE"}, "starter_tunnel_health_samples": {"UPDATE"}} {
					for _, privilege := range denied {
						var allowed bool
						if e := app.WithContext(ctx).Raw("SELECT has_table_privilege(current_user,CAST(? AS regclass),?)", table, privilege).Scan(&allowed).Error; e != nil || allowed {
							t.Fatal("optional runtime privilege expanded")
						}
					}
				}
			} else if err == nil {
				t.Fatal("missing DML accepted by enabled schema preflight")
			}
			for table := range schemaColumns {
				var count int64
				reader := app
				if table == c.table && c.missing == "SELECT" {
					reader = admin
				}
				want := int64(0)
				if table == "starter_tunnel_health_capacity" || table == "starter_tunnel_agent_catalog" {
					want = 1
				}
				if e := reader.WithContext(ctx).Table(table).Count(&count).Error; e != nil || count != want {
					t.Fatal("read-only preflight wrote data")
				}
			}
		})
	}
}
