package migrate

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"
)

func TestAgentCatalogUpgradePreservesDefaultIdentityAndCreatesNoCompatibilityApproval(t *testing.T) {
	db := beforeIdentity(t)
	names, err := fs.Glob(source, "sql/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name < "sql/0012_" || name >= "sql/0021_" {
			continue
		}
		raw, err := source.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range strings.Split(string(raw), ";") {
			if strings.TrimSpace(q) != "" {
				if err = db.Exec(q).Error; err != nil {
					t.Fatal(name, err)
				}
			}
		}
		if err = db.Table("starter_v2_schema_migrations").Create(&entry{Version: name, Checksum: fmt.Sprintf("%x", sha256.Sum256(raw)), AppliedAt: time.Now().UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Millisecond)
	for _, row := range []struct {
		sql  string
		args []any
	}{
		{"INSERT INTO starter_tunnel_sites(id,tenant_id,owner_id,title,created_at,updated_at) VALUES('site','alpha','actor','site',?,?)", []any{now, now}},
		{"INSERT INTO starter_tunnel_agents(id,tenant_id,owner_id,site_id,title,credential_hash,created_at,updated_at) VALUES('agent','alpha','actor','site','agent',?, ?,?)", []any{strings.Repeat("a", 64), now, now}},
		{"INSERT INTO starter_tunnel_agent_approvals(agent_id,tenant_id,owner_id,site_id,generation,site_revision,config_hash,targets_hash,build_id,source_hash,source_revision,capability,approved,approved_by,authority_version,version,approved_at,updated_at) VALUES('agent','alpha','actor','site',1,1,?,?,?, ?,?,'starter-edge-admission/1',TRUE,'actor',?,7,?,?)", []any{strings.Repeat("b", 64), strings.Repeat("c", 64), "11111111-1111-4111-8111-111111111111", strings.Repeat("d", 64), strings.Repeat("e", 40), strings.Repeat("f", 64), now, now}},
	} {
		if err = db.Exec(row.sql, row.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var c struct {
		ID               int
		Revision         int64
		Digest, Manifest string
		UpdatedAt        *time.Time
	}
	if err = db.Table("starter_tunnel_agent_catalog").Take(&c).Error; err != nil || c.ID != 1 || c.Revision != 0 || c.Digest != "" || c.Manifest != "[]" || c.UpdatedAt != nil {
		t.Fatal("migration inferred a compatible build", err)
	}
	var approval struct {
		Approved                 bool
		Version, CatalogRevision int64
	}
	if err = db.Table("starter_tunnel_agent_approvals").Take(&approval).Error; err != nil || !approval.Approved || approval.Version != 7 || approval.CatalogRevision != 0 {
		t.Fatal("migration changed legacy exact-current approval", err)
	}
	if err = db.Exec("INSERT INTO starter_tunnel_agent_catalog(id) VALUES(2)").Error; err == nil {
		t.Fatal("second catalogue singleton accepted")
	}
	if err = Check(context.Background(), db); err != nil {
		t.Fatal(err)
	}
}
