package migrate

import (
	"strings"
	"testing"
	"time"
)

func TestLegacyIngressRequiresExplicitReapprovalOnUpgrade(t *testing.T) {
	// A and B were enabled in SQL, but the old deployment allowed only A.
	// Neither the database nor a migration may guess the approved subset.
	db := beforeMigration(t, "sql/0026_tunnel_domain.sql")
	now := time.Now().UTC()
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	exec("INSERT INTO starter_platform_modules(module,enabled,version,updated_at) VALUES('tunnel',TRUE,4,?)", now)
	for _, name := range []string{"a", "b"} {
		exec("INSERT INTO starter_tunnel_entries(id,public_host,public_hostname,base_profile,enabled,version) VALUES(?,?,?,'website-independent',TRUE,2)", name, name+".example", name+".example")
	}
	exec("INSERT INTO starter_tunnel_sites(id,tenant_id,owner_id,title,created_at,updated_at) VALUES('site','alpha','actor','site',?,?)", now, now)
	exec("INSERT INTO starter_tunnel_applications(id,tenant_id,owner_id,site_id,title,public_host,public_hostname,target_url,entry_id,created_at,updated_at) VALUES('app','alpha','actor','site','A','a.example','a.example','http://private.example','a',?,?)", now, now)
	for _, table := range []string{"starter_tunnel_tickets", "starter_tunnel_sessions"} {
		exec("INSERT INTO "+table+"(token_hash,tenant_id,owner_id,application_id,application_version,public_host,session_kind,session_reference,session_expires_at,expires_at,created_at) VALUES(?,'alpha','actor','app',1,'a.example','local',?,?,?,?)", strings.Repeat("a", 64), strings.Repeat("b", 64), now.Add(time.Hour), now.Add(time.Hour), now)
	}
	check := func(table, where string, want int64) {
		t.Helper()
		var n int64
		if err := db.Table(table).Where(where).Count(&n).Error; err != nil || n != want {
			t.Fatalf("%s: got %d, want %d: %v", table, n, want, err)
		}
	}
	if err := Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	check("starter_platform_modules", "module='tunnel' AND enabled=FALSE AND version=5 AND management_only=FALSE", 1)
	check("starter_tunnel_entries", "enabled=FALSE AND version=3", 2)
	check("starter_tunnel_applications", "id='app' AND entry_id='a' AND owner_id='actor' AND version=1 AND deleted=FALSE", 1)
	check("starter_tunnel_tickets", "1=1", 0)
	check("starter_tunnel_sessions", "1=1", 0)
	check("starter_identity_audit_events", "action='module.catalog_reset' AND tenant_id IS NULL", 1)
	// A subsequent migrator invocation cannot invalidate a new decision.
	exec("UPDATE starter_tunnel_entries SET enabled=TRUE,version=4 WHERE id='a'")
	if err := Apply(t.Context(), db); err != nil {
		t.Fatal(err)
	}
	check("starter_tunnel_entries", "enabled=TRUE AND id='a' AND version=4", 1)
	check("starter_tunnel_entries", "enabled=FALSE AND id='b' AND version=3", 1)
	check("starter_identity_audit_events", "action='module.catalog_reset'", 1)
}
