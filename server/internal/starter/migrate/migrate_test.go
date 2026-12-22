package migrate

import (
	"context"
	"io/fs"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/testutil"
)

func TestApplyReplayAndTamperDetection(t *testing.T) {
	db := testutil.Open(t)
	ctx := context.Background()
	if err := Check(ctx, db); err == nil {
		t.Fatal("unmigrated database accepted")
	}
	if err := Install(ctx, db); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := Apply(ctx, db); err != nil {
			t.Fatal(err)
		}
	}
	if err := Check(ctx, db); err != nil {
		t.Fatal(err)
	}
	var count int64
	db.Table("starter_v2_schema_migrations").Count(&count)
	names, _ := fs.Glob(source, "sql/*.sql")
	if count != int64(len(names)) {
		t.Fatalf("ledger rows %d", count)
	}
	if err := db.Table("starter_v2_schema_migrations").Where("version = ?", "sql/0001_projects.sql").Update("checksum", "tampered").Error; err != nil {
		t.Fatal(err)
	}
	if err := Check(ctx, db); err == nil {
		t.Fatal("modified migration accepted")
	}
	if err := Apply(ctx, db); err == nil {
		t.Fatal("tampered ledger accepted")
	}
}
func TestFailedMigrationRollsBackLedgerAndDDL(t *testing.T) {
	db := testutil.Open(t)
	if err := db.Exec("CREATE TABLE starter_projects (id TEXT PRIMARY KEY)").Error; err != nil {
		t.Fatal(err)
	}
	if err := Apply(context.Background(), db); err == nil {
		t.Fatal("conflicting migration accepted")
	}
	if db.Migrator().HasTable("starter_memberships") {
		t.Fatal("partial DDL committed")
	}
	if db.Migrator().HasTable("starter_schema_migrations") {
		t.Fatal("ledger committed on failure")
	}
}

func TestHistoricalMembershipIsNotSilentlyAdopted(t *testing.T) {
	db := testutil.Open(t)
	ctx := context.Background()
	if err := db.Exec("CREATE TABLE starter_memberships(tenant_id TEXT,subject TEXT,read_scope TEXT,write_scope TEXT)").Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO starter_memberships VALUES('existing','gva:preserved','tenant','none')").Error; err != nil {
		t.Fatal(err)
	}
	if Apply(ctx, db) == nil || Install(ctx, db) == nil || Check(ctx, db) == nil {
		t.Fatal("historical database implicitly adopted")
	}
	var row struct{ ReadScope, WriteScope string }
	if err := db.Table("starter_memberships").Take(&row).Error; err != nil || row.ReadScope != "tenant" || row.WriteScope != "none" {
		t.Fatal("historical data changed", row, err)
	}
	if db.Migrator().HasTable("starter_v2_schema_migrations") {
		t.Fatal("refused operation wrote ledger")
	}
}
