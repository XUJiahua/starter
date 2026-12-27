package migrate

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io/fs"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"gorm.io/gorm"
)

// The historical SQL is the only source of retired table identifiers. Assert
// every retired table, and preserve the old account data-refusal negative case.
func replacedTables(t *testing.T) []string {
	t.Helper()
	raw, e := source.ReadFile("sql/0012_identity_tenancy.sql")
	if e != nil {
		t.Fatal(e)
	}
	matches := regexp.MustCompile(`(?m)^DROP TABLE ([a-z_]+);`).FindAllStringSubmatch(string(raw), -1)
	if len(matches) == 0 {
		t.Fatal("missing replacement drop inventory")
	}
	var names []string
	recreated := map[string]bool{}
	for _, match := range regexp.MustCompile(`(?m)^CREATE TABLE ([a-z_]+) \(`).FindAllStringSubmatch(string(raw), -1) {
		recreated[match[1]] = true
	}
	for _, match := range matches {
		if !recreated[match[1]] {
			names = append(names, match[1])
		}
	}
	return names
}
func priorAccountTable(t *testing.T, dialect string) string {
	t.Helper()
	raw, e := source.ReadFile("sql/v2/0001_accounts_" + dialect + ".sql")
	if e != nil {
		t.Fatal(e)
	}
	match := regexp.MustCompile(`(?m)^CREATE TABLE ([a-z_]+) \(`).FindStringSubmatch(string(raw))
	if len(match) != 2 {
		t.Fatal("missing historical account table")
	}
	return match[1]
}

func beforeIdentity(t *testing.T) *gorm.DB {
	t.Helper()
	return beforeMigration(t, "sql/0012_identity_tenancy.sql")
}

func beforeMigration(t *testing.T, stop string) *gorm.DB {
	t.Helper()
	db := testutil.Open(t)
	if err := supported(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("CREATE TABLE starter_v2_schema_migrations (version VARCHAR(100) PRIMARY KEY, checksum VARCHAR(64) NOT NULL, applied_at TIMESTAMP NOT NULL)").Error; err != nil {
		t.Fatal(err)
	}
	names, err := fs.Glob(source, "sql/*.sql")
	if err != nil {
		t.Fatal(err)
	}
	names = append([]string{"sql/v2/0001_accounts_" + db.Dialector.Name() + ".sql"}, names...)
	for _, n := range names {
		if n == stop {
			return db
		}
		if n == "sql/0004_platform_admin.sql" {
			continue
		}
		data, err := source.ReadFile(n)
		if err != nil {
			t.Fatal(err)
		}
		for _, q := range strings.Split(string(data), ";") {
			if strings.TrimSpace(q) != "" {
				if err := db.Exec(q).Error; err != nil {
					t.Fatalf("%s: %v", n, err)
				}
			}
		}
		if err := db.Table("starter_v2_schema_migrations").Create(&entry{Version: n, Checksum: fmt.Sprintf("%x", sha256.Sum256(data)), AppliedAt: time.Now().UTC()}).Error; err != nil {
			t.Fatal(err)
		}
	}
	t.Fatalf("missing migration %s", stop)
	return nil
}

func TestIdentityReplacementFreshCatalogAndSlug(t *testing.T) {
	db := testutil.Open(t)
	if err := Install(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	for _, table := range replacedTables(t) {
		if db.Migrator().HasTable(table) {
			t.Fatalf("obsolete table %s", table)
		}
	}
	for _, id := range []string{"alpha", "Alpha_2", "0", strings.Repeat("a", 100)} {
		if err := db.Exec("INSERT INTO starter_tenants (id,display_name,created_at,updated_at) VALUES (?,?,?,?)", id, id, time.Now(), time.Now()).Error; err != nil {
			t.Fatalf("valid slug %q: %v", id, err)
		}
	}
	for _, id := range []string{"", "_alpha", "-alpha", "x/y", "x.y", "a b", "星河", "a\x00b", strings.Repeat("a", 101)} {
		if err := db.Exec("INSERT INTO starter_tenants (id,display_name,created_at,updated_at) VALUES (?,?,?,?)", id, "invalid", time.Now(), time.Now()).Error; err == nil {
			t.Fatalf("invalid slug accepted %q", id)
		}
	}
}

func TestIdentityReplacementRejectsNonemptyWithoutDropping(t *testing.T) {
	for _, kind := range []string{"account", "namespace", "project"} {
		table := map[string]string{"account": priorAccountTable(t, "sqlite"), "namespace": "starter_access_namespaces", "project": "starter_projects"}[kind]
		t.Run(table, func(t *testing.T) {
			db := beforeIdentity(t)
			if kind == "account" {
				table = priorAccountTable(t, db.Dialector.Name())
			}
			var err error
			switch kind {
			case "account":
				err = db.Exec("INSERT INTO "+table+" (uuid,username,password,nick_name,enable,created_at,updated_at) VALUES ('test-id','test-user','hash','Test',1,?,?)", time.Now(), time.Now()).Error
			case "namespace":
				err = db.Exec("INSERT INTO starter_access_namespaces (id,kind,tenant_id) VALUES ('platform','platform','')").Error
			case "project":
				err = db.Exec("INSERT INTO starter_projects (id,tenant_id,owner_id,title,created_at,updated_at) VALUES ('p','alpha','gva:old','Owned record',?,?)", time.Now(), time.Now()).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			if err = Apply(context.Background(), db); err == nil || !strings.Contains(err.Error(), "requires empty") {
				t.Fatalf("expected refusal, got %v", err)
			}
			if !db.Migrator().HasTable(priorAccountTable(t, db.Dialector.Name())) || db.Migrator().HasTable("starter_accounts") {
				t.Fatal("partial replacement after refusal")
			}
			var n int64
			if err = db.Table(table).Count(&n).Error; err != nil || n != 1 {
				t.Fatalf("old data changed: %d %v", n, err)
			}
		})
	}
}

func TestIdentityReplacementEmptyUpgradePreservesLedger(t *testing.T) {
	db := beforeIdentity(t)
	var before []entry
	if err := db.Table("starter_v2_schema_migrations").Order("version").Find(&before).Error; err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	if err := Check(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	for _, old := range before {
		var row entry
		if err := db.Table("starter_v2_schema_migrations").Where("version=?", old.Version).Take(&row).Error; err != nil || row.Checksum != old.Checksum {
			t.Fatalf("ledger rewritten %s: %v", old.Version, err)
		}
	}
}

// A deparsed PostgreSQL predicate contains text casts. Catalog checks must accept
// that equivalent shape while rejecting an index whose added branch no longer
// enforces uniqueness for every tenant role.
func TestIdentityRoleNameIndexRejectsWeakenedPredicate(t *testing.T) {
	db := testutil.Open(t)
	if err := Install(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	for _, definition := range []string{
		"CREATE INDEX starter_roles_tenant_name ON starter_roles(tenant_id,canonical_name) WHERE kind='tenant'",
		"CREATE UNIQUE INDEX starter_roles_tenant_name ON starter_roles(tenant_id,canonical_name) WHERE kind='tenant' AND enabled=TRUE",
	} {
		if err := db.Exec("DROP INDEX starter_roles_tenant_name").Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec(definition).Error; err != nil {
			t.Fatal(err)
		}
		if err := Check(context.Background(), db); err == nil {
			t.Fatal("weakened role name uniqueness accepted")
		}
	}
}
