package main

import (
	"context"
	"encoding/json"
	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/customerimport"
	starterdb "github.com/XUJiahua/starter/server/internal/starter/dbopen"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCustomerImportCommandsUseReviewedHashes(t *testing.T) {
	root := t.TempDir()
	dsn := filepath.Join(root, "customers.sqlite")
	t.Setenv("STARTER_DATABASE_DSN", dsn)
	oldArgs, oldOut := os.Args, os.Stdout
	t.Cleanup(func() { os.Args = oldArgs; os.Stdout = oldOut })
	out, err := os.CreateTemp(root, "report-")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	os.Stdout = out
	invoke := func(command string, args ...string) error {
		os.Args = append([]string{"starterctl", command, "-driver", "sqlite"}, args...)
		return run()
	}
	for _, cmd := range []string{"install", "migrate"} {
		if err = invoke(cmd); err != nil {
			t.Fatal(err)
		}
	}
	db, err := gorm.Open(starterdb.SQLite(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	id := uuid.NewString()
	if err = testfixture.Account(context.Background(), db, "gva:"+id); err != nil {
		t.Fatal(err)
	}
	if _, err = testfixture.Bootstrap(context.Background(), db, access.CoreCatalog(), "alpha", []testfixture.MemberInput{{Subject: "gva:" + id, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{"gva:" + id}); err != nil {
		t.Fatal(err)
	}
	if err = db.Exec("CREATE TABLE exa_customers(id BIGINT PRIMARY KEY,customer_name TEXT,customer_phone_data TEXT,sys_user_id BIGINT,sys_user_authority_id BIGINT,created_at TIMESTAMP,updated_at TIMESTAMP,deleted_at TIMESTAMP)").Error; err != nil {
		t.Fatal(err)
	}

	if err = db.Exec("INSERT INTO exa_customers(id,customer_name,customer_phone_data) VALUES(1,'CLI customer','CLI contact')").Error; err != nil {
		t.Fatal(err)
	}
	last := func(target any) {
		t.Helper()
		if err := out.Sync(); err != nil {
			t.Fatal(err)
		}
		raw, err := os.ReadFile(out.Name())
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
		if err = json.Unmarshal([]byte(lines[len(lines)-1]), target); err != nil {
			t.Fatal(err)
		}
	}
	if err = invoke("customer-import-scan", "-after-id", "0", "-limit", "1"); err != nil {
		t.Fatal(err)
	}
	var scan customerimport.ScanReport
	last(&scan)
	if len(scan.Items) != 1 || !scan.Items[0].Valid {
		t.Fatal(scan)
	}
	plan := customerimport.Plan{Format: customerimport.Format, SourceID: "cli-customers-v1", Entries: []customerimport.Entry{{LegacyID: 1, SourceSHA256: scan.Items[0].SourceSHA256, TenantID: "alpha", OwnerID: "gva:" + id}}}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "plan.json")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	if err = invoke("customer-import-check", "-plan", path); err != nil {
		t.Fatal(err)
	}
	var checked customerimport.Report
	last(&checked)
	if err = invoke("customer-import-apply", "-plan", path); err == nil {
		t.Fatal("unreviewed import accepted")
	}
	args := []string{"-plan", path, "-plan-sha256", checked.PlanSHA256}
	if err = invoke("customer-import-apply", args...); err != nil {
		t.Fatal(err)
	}
	if err = invoke("customer-import-apply", args...); err != nil {
		t.Fatal(err)
	}
	var replay customerimport.Report
	last(&replay)
	if replay.Items[0].Status != "already_imported" {
		t.Fatal(replay)
	}
	var n int64
	if err = db.Table("starter_customers").Count(&n).Error; err != nil || n != 1 {
		t.Fatal(n, err)
	}
}
