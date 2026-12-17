package migrate

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
)

func TestHealthMigrationHasOneOfflineCapacityRowAndNoInventedHistory(t *testing.T) {
	db := testutil.Open(t)
	if err := Install(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var count int64
	if err := db.Table("starter_tunnel_health_capacity").Where("id=1").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("offline capacity singleton missing", err)
	}
	for _, table := range []string{"starter_tunnel_health_profiles", "starter_tunnel_health_delegations", "starter_tunnel_health_samples"} {
		if err := db.Table(table).Count(&count).Error; err != nil || count != 0 {
			t.Fatal("migration inferred health or a monitoring grant", table, err)
		}
	}
	if err := db.Exec("INSERT INTO starter_tunnel_health_capacity(id) VALUES(2)").Error; err == nil {
		t.Fatal("capacity accepts a second lock domain")
	}
	if err := Install(context.Background(), db); err != nil {
		t.Fatal("offline replay must retain one row", err)
	}
	if err := db.Table("starter_tunnel_health_capacity").Count(&count).Error; err != nil || count != 1 {
		t.Fatal("offline replay duplicated capacity", err)
	}
}

func TestHealthRunUpgradePreservesGrantAndDoesNotInferExecution(t *testing.T) {
	db := beforeIdentity(t)
	names, err := fs.Glob(source, "sql/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if name < "sql/0012_" || name >= "sql/0020_" {
			continue
		}
		raw, err := source.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}
		for _, statement := range strings.Split(string(raw), ";") {
			if strings.TrimSpace(statement) != "" {
				if err = db.Exec(statement).Error; err != nil {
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
		{"INSERT INTO starter_accounts(id,created_at,updated_at) VALUES('actor',?,?)", []any{now, now}},
		{"INSERT INTO starter_tunnel_sites(id,tenant_id,owner_id,title,created_at,updated_at) VALUES('site','alpha','actor','site',?,?)", []any{now, now}},
		{"INSERT INTO starter_tunnel_applications(id,tenant_id,owner_id,site_id,title,public_host,public_hostname,target_url,created_at,updated_at) VALUES('app','alpha','actor','site','app','edge.example','edge.example','http://private.example',?,?)", []any{now, now}},
		{"INSERT INTO starter_tunnel_health_profiles(application_id,tenant_id,site_id,owner_id,enabled,method,path,routing_revision,updated_at) VALUES('app','alpha','site','actor',TRUE,'HEAD','/',1,?)", []any{now}},
		{"INSERT INTO starter_tunnel_health_delegations(id,application_id,tenant_id,site_id,owner_id,actor_account_id,profile_version,routing_revision,required_keys_version,authority_version,state,version,created_at,updated_at) VALUES('ref','app','alpha','site','actor','actor',1,1,1,?,'active',7,?,?)", []any{strings.Repeat("a", 64), now, now}},
	} {
		if err = db.Exec(row.sql, row.args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err = Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	var after struct {
		State, AuthorityVersion, LastRunState, LastRunCode string
		Version                                            int64
		CreatedAt, UpdatedAt                               time.Time
		LastRunAt, LastSampleAt                            *time.Time
		LastHistoryStored                                  *bool
	}
	if err = db.Table("starter_tunnel_health_delegations").Where("id='ref'").Take(&after).Error; err != nil {
		t.Fatal(err)
	}
	if after.State != "active" || after.AuthorityVersion != strings.Repeat("a", 64) || after.Version != 7 || !after.CreatedAt.Equal(now) || !after.UpdatedAt.Equal(now) {
		t.Fatal("upgrade rewrote authorization")
	}
	if after.LastRunState != "never" || after.LastRunCode != "" || after.LastRunAt != nil || after.LastSampleAt != nil || after.LastHistoryStored != nil {
		t.Fatal("upgrade invented a run or healthy sample")
	}
	for _, invalid := range []string{"last_run_state='healthy'", "last_run_code='" + strings.Repeat("x", 49) + "'"} {
		if err = db.Exec("UPDATE starter_tunnel_health_delegations SET " + invalid + " WHERE id='ref'").Error; err == nil {
			t.Fatal("unbounded operational projection accepted")
		}
	}
	if err = Check(context.Background(), db); err != nil {
		t.Fatal(err)
	}
}
