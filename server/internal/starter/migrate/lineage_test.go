package migrate

import (
	"context"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"testing"
)

func TestIndependentFreshLineage(t *testing.T) {
	ctx := context.Background()
	db := testutil.Open(t)
	if err := Install(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Check(ctx, db); err != nil {
		t.Fatal(err)
	}
	if err := Apply(ctx, db); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"starter_accounts", "starter_password_credentials", "starter_projects", "starter_workorders", "starter_v2_schema_migrations", "starter_tenant_members", "starter_external_identities", "starter_oidc_providers"} {
		if !db.Migrator().HasTable(table) {
			t.Fatal("missing", table)
		}
	}
	for _, table := range append(replacedTables(t), "sys_base_menus", "sys_authorities", "casbin_rule", "starter_platform_admins", "starter_legacy_seeds", "starter_legacy_schema_migrations", "starter_schema_migrations") {
		if db.Migrator().HasTable(table) {
			t.Fatal("retired schema installed", table)
		}
	}
	if err := db.Exec("UPDATE starter_v2_schema_migrations SET checksum='modified' WHERE version='sql/0001_projects.sql'").Error; err != nil {
		t.Fatal(err)
	}
	if Check(ctx, db) == nil || Apply(ctx, db) == nil {
		t.Fatal("modified ledger accepted")
	}
}
func TestIndependentInstallRefusesExistingData(t *testing.T) {
	db := testutil.Open(t)
	ctx := context.Background()
	if err := db.Exec("CREATE TABLE customer_owned_data (id INTEGER PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if Install(ctx, db) == nil {
		t.Fatal("existing database silently adopted")
	}
	if db.Migrator().HasTable("starter_v2_schema_migrations") {
		t.Fatal("failed install left ledger")
	}
	if !db.Migrator().HasTable("customer_owned_data") {
		t.Fatal("existing data removed")
	}
}
