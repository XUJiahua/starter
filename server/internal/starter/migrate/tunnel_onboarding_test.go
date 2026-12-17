package migrate

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestOnboardingMigrationRetainsActualPre17Topology(t *testing.T) {
	// Use the same private historical-SQL fixture pattern as identity replacement;
	// never delete a current ledger row or fabricate adoption in an HTTP handler.
	db := beforeIdentity(t)
	names, e := fs.Glob(source, "sql/*.sql")
	if e != nil {
		t.Fatal(e)
	}
	for _, name := range names {
		if name < "sql/0012_" || name >= "sql/0017_" {
			continue
		}
		raw, e := source.ReadFile(name)
		if e != nil {
			t.Fatal(e)
		}
		for _, statement := range strings.Split(string(raw), ";") {
			if strings.TrimSpace(statement) != "" {
				if e = db.Exec(statement).Error; e != nil {
					t.Fatalf("historical fixture %s: %v", name, e)
				}
			}
		}
		if e = db.Table("starter_v2_schema_migrations").Create(&entry{Version: name, Checksum: fmt.Sprintf("%x", sha256.Sum256(raw)), AppliedAt: time.Now().UTC()}).Error; e != nil {
			t.Fatal(e)
		}
	}
	if db.Migrator().HasColumn("starter_tunnel_applications", "entry_id") {
		t.Fatal("upgrade fixture already has new schema")
	}
	site, agent, app, owner := uuid.NewString(), uuid.NewString(), uuid.NewString(), "gva:"+uuid.NewString()
	now := time.Now().UTC()
	record := "id,tenant_id,owner_id,title,enabled,deleted,version,created_at,updated_at"
	for _, row := range []struct {
		query string
		args  []any
	}{
		{"INSERT INTO starter_tunnel_sites(" + record + ") VALUES(?,?,?,?,FALSE,FALSE,7,?,?)", []any{site, "alpha", owner, "retained site", now, now}},
		{"INSERT INTO starter_tunnel_agents(" + record + ",site_id,generation,credential_hash) VALUES(?,?,?,?,TRUE,FALSE,9,?,?,?,?,?)", []any{agent, "alpha", owner, "retained agent", now, now, site, 4, ""}},
		{"INSERT INTO starter_tunnel_applications(" + record + ",site_id,public_host,public_hostname,target_url) VALUES(?,?,?,?,FALSE,FALSE,11,?,?,?,?,?,?)", []any{app, "alpha", owner, "retained app", now, now, site, "retained.example:8443", "retained.example", "http://private.example:8080"}},
	} {
		if e = db.Exec(row.query, row.args...).Error; e != nil {
			t.Fatal(e)
		}
	}
	tables := []string{"starter_tunnel_sites", "starter_tunnel_agents", "starter_tunnel_applications"}
	snapshot := func() map[string][]map[string]any {
		out := map[string][]map[string]any{}
		for _, table := range tables {
			columns := record
			if table == tables[1] {
				columns += ",site_id,generation,credential_hash"
			}
			if table == tables[2] {
				columns += ",site_id,public_host,public_hostname,target_url"
			}
			var rows []map[string]any
			if e := db.Table(table).Select(columns).Order("id").Find(&rows).Error; e != nil {
				t.Fatal(e)
			}
			out[table] = rows
		}
		return out
	}
	before := snapshot()
	var ledger []entry
	if e = db.Table("starter_v2_schema_migrations").Order("version").Find(&ledger).Error; e != nil {
		t.Fatal(e)
	}
	if e = Apply(context.Background(), db); e != nil {
		t.Fatal(e)
	}
	if !reflect.DeepEqual(before, snapshot()) {
		t.Fatal("upgrade changed old IDs, ownership, target, enablement or versions")
	}
	for _, old := range ledger {
		var current entry
		if e = db.Table("starter_v2_schema_migrations").Where("version=?", old.Version).Take(&current).Error; e != nil || current.Checksum != old.Checksum || !current.AppliedAt.Equal(old.AppliedAt) {
			t.Fatal("upgrade rewrote historical ledger", e)
		}
	}
	var bound int64
	if e = db.Table("starter_tunnel_applications").Where("entry_id IS NOT NULL").Count(&bound).Error; e != nil || bound != 0 {
		t.Fatal("upgrade silently mapped an old host", e)
	}
	for _, table := range []string{"starter_tunnel_entries", "starter_tunnel_setups"} {
		var count int64
		if e = db.Table(table).Count(&count).Error; e != nil || count != 0 {
			t.Fatal("upgrade seeded catalogue or setup", e)
		}
	}
	if e = Check(context.Background(), db); e != nil {
		t.Fatal(e)
	}
}
