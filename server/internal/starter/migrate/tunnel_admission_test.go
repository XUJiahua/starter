package migrate

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestAdmissionUpgradePreservesLegacyCredentialAndDoesNotApproveOldRows(t *testing.T) {
	db := beforeIdentity(t)
	names, err := fs.Glob(source, "sql/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name < "sql/0012_" || name >= "sql/0018_" {
			continue
		}
		b, err := source.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range strings.Split(string(b), ";") {
			if strings.TrimSpace(statement) != "" {
				if err := db.Exec(statement).Error; err != nil {
					t.Fatal("historical fixture", name, err)
				}
			}
		}
		if err := db.Table("starter_v2_schema_migrations").Create(&entry{Version: name, Checksum: fmt.Sprintf("%x", sha256.Sum256(b)), AppliedAt: time.Now().UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}
	site, agent, app, owner := uuid.NewString(), uuid.NewString(), uuid.NewString(), "gva:"+uuid.NewString()
	now := time.Now().UTC()
	columns := "id,tenant_id,owner_id,title,enabled,deleted,version,created_at,updated_at"
	if err := db.Exec("INSERT INTO starter_tunnel_sites("+columns+") VALUES(?,?,?, ?,TRUE,FALSE,7,?,?)", site, "alpha", owner, "old site", now, now).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO starter_tunnel_agents("+columns+",site_id,generation,credential_hash) VALUES(?,?,?,?,TRUE,FALSE,8,?,?,?,?,?)", agent, "alpha", owner, "old agent", now, now, site, 4, strings.Repeat("a", 64)).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO starter_tunnel_applications("+columns+",site_id,public_host,public_hostname,target_url) VALUES(?,?,?,?,FALSE,FALSE,9,?,?,?,?,?,?)", app, "alpha", owner, "old app", now, now, site, "approved.example", "approved.example", "http://internal.example:8080").Error; err != nil {
		t.Fatal(err)
	}
	var before []entry
	if err := db.Table("starter_v2_schema_migrations").Order("version").Find(&before).Error; err != nil {
		t.Fatal(err)
	}
	if err := Install(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var device struct {
		ID, TenantID, OwnerID, SiteID, CredentialHash string
		Version, Generation                           int64
		Enabled                                       bool
	}
	if err := db.Table("starter_tunnel_agents").Where("id=?", agent).Take(&device).Error; err != nil {
		t.Fatal(err)
	}
	if device.ID != agent || device.TenantID != "alpha" || device.OwnerID != owner || device.SiteID != site || device.CredentialHash != strings.Repeat("a", 64) || device.Version != 8 || device.Generation != 4 || !device.Enabled {
		t.Fatal("upgrade silently changed legacy machine identity or credentials")
	}
	var target struct {
		RoutingRevision, Version int64
		TargetURL                string
		Enabled                  bool
	}
	if err := db.Table("starter_tunnel_applications").Where("id=?", app).Take(&target).Error; err != nil {
		t.Fatal(err)
	}
	if target.RoutingRevision != 9 || target.Version != 9 || target.TargetURL != "http://internal.example:8080" || target.Enabled {
		t.Fatal("routing revision mapping changed legacy target or enabled state")
	}
	var approvals int64
	if err := db.Table("starter_tunnel_agent_approvals").Count(&approvals).Error; err != nil || approvals != 0 {
		t.Fatal("upgrade inferred an admission")
	}
	for _, old := range before {
		var after entry
		if err := db.Table("starter_v2_schema_migrations").Where("version=?", old.Version).Take(&after).Error; err != nil || after.Checksum != old.Checksum || !after.AppliedAt.Equal(old.AppliedAt) {
			t.Fatal("historical ledger changed")
		}
	}
}
