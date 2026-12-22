package migrate

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/testutil"
)

func TestOpaqueTunnelMigrationInvalidatesOnlyTransientTrust(t *testing.T) {
	db := testutil.Open(t)
	ctx := context.Background()
	if e := Install(ctx, db); e != nil {
		t.Fatal(e)
	}
	// Reconstruct the actual immutable tunnel transient DDL, not a simplified
	// schema. This migration scenario is private and never an adoption command.
	original, e := source.ReadFile("sql/0014_tunnel.sql")
	if e != nil {
		t.Fatal(e)
	}
	start := strings.Index(string(original), "CREATE TABLE starter_tunnel_tickets")
	if start < 0 {
		t.Fatal("missing historical transient DDL")
	}
	for _, statement := range []string{"DROP TABLE starter_tunnel_tickets", "DROP TABLE starter_tunnel_sessions"} {
		if e = db.Exec(statement).Error; e != nil {
			t.Fatal(e)
		}
	}
	for _, statement := range strings.Split(string(original)[start:], ";") {
		if strings.TrimSpace(statement) != "" {
			if e = db.Exec(statement).Error; e != nil {
				t.Fatal(e)
			}
		}
	}
	now := time.Now().UTC()
	record := "id,tenant_id,owner_id,title,enabled,deleted,version,created_at,updated_at"
	if e = db.Exec("INSERT INTO starter_tunnel_sites("+record+") VALUES(?,?,?,?,TRUE,FALSE,1,?,?)", "fixture-site", "alpha", "gva:fixture", "Retained", now, now).Error; e != nil {
		t.Fatal(e)
	}
	if e = db.Exec("INSERT INTO starter_tunnel_applications("+record+",site_id,public_host,public_hostname,target_url) VALUES(?,?,?,?,TRUE,FALSE,1,?,?,?,?,?,?)", "fixture-app", "alpha", "gva:fixture", "Retained app", now, now, "fixture-site", "edge.fixture.test", "edge.fixture.test", "https://fixture.invalid").Error; e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"starter_tunnel_tickets", "starter_tunnel_sessions"} {
		fields := "token_hash,tenant_id,owner_id,application_id,application_version,public_host,session_kind,session_reference,session_cipher,session_expires_at,expires_at,created_at"
		if e = db.Exec("INSERT INTO "+table+"("+fields+") VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", strings.Repeat("a", 64), "alpha", "gva:fixture", "fixture-app", 1, "edge.fixture.test", "jwt", strings.Repeat("b", 64), "retired-cipher", now.Add(time.Hour), now.Add(time.Minute), now).Error; e != nil {
			t.Fatal(e)
		}
	}
	if e = db.Exec("DELETE FROM starter_v2_schema_migrations WHERE version=?", "sql/0015_tunnel_opaque_sessions.sql").Error; e != nil {
		t.Fatal(e)
	}
	if e = Apply(ctx, db); e != nil {
		t.Fatal(e)
	}
	for _, table := range []string{"starter_tunnel_sites", "starter_tunnel_applications", "starter_tunnel_tickets", "starter_tunnel_sessions"} {
		var count int64
		if e = db.Table(table).Count(&count).Error; e != nil {
			t.Fatal(e)
		}
		want := int64(0)
		if table == "starter_tunnel_sites" || table == "starter_tunnel_applications" {
			want = 1
		}
		if count != want {
			t.Fatal("migration did not preserve topology/invalidate transient trust", table, count)
		}
	}
	if e = Check(ctx, db); e != nil {
		t.Fatal(e)
	}
}
