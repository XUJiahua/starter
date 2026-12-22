package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	starterdb "github.com/XUJiahua/starter/server/internal/starter/dbopen"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestOfflineRestoredTrustCommandIsAtomicAndRequiresStoppedAcknowledgement(t *testing.T) {
	root := t.TempDir()
	dsn := filepath.Join(root, "restore.sqlite")
	t.Setenv("STARTER_DATABASE_DSN", dsn)
	db, e := gorm.Open(starterdb.SQLite(dsn), &gorm.Config{Logger: logger.Discard})
	if e != nil {
		t.Fatal("fixture open failed")
	}
	pool, e := db.DB()
	if e != nil {
		t.Fatal("fixture pool failed")
	}
	defer pool.Close()
	if e = migrate.Install(context.Background(), db); e != nil {
		t.Fatal("fixture install failed")
	}
	now := time.Now().UTC()
	site := tunnel.Site{Record: tunnel.Record{ID: uuid.NewString(), TenantID: "alpha", OwnerID: "gva:" + uuid.NewString(), Title: "Restored topology", Enabled: true, Version: 1, CreatedAt: now, UpdatedAt: now}}
	agent := tunnel.Agent{Record: tunnel.Record{ID: uuid.NewString(), TenantID: "alpha", OwnerID: site.OwnerID, Title: "Restored machine", Enabled: true, Version: 3, CreatedAt: now, UpdatedAt: now}, SiteID: site.ID, Generation: 2, CredentialHash: strings.Repeat("e", 64)}
	if e = db.Create(&site).Error; e != nil {
		t.Fatal("site fixture failed")
	}
	if e = db.Create(&agent).Error; e != nil {
		t.Fatal("agent fixture failed")
	}
	seedResetIdentity(t, db)
	oldArgs, oldOut := os.Args, os.Stdout
	t.Cleanup(func() { os.Args = oldArgs; os.Stdout = oldOut })
	output, e := os.Create(filepath.Join(root, "report.json"))
	if e != nil {
		t.Fatal("report fixture failed")
	}
	defer output.Close()
	os.Stdout = output
	invoke := func(ack bool) error {
		os.Args = []string{"starterctl", "tunnel-restore-reset", "-driver", "sqlite"}
		if ack {
			os.Args = append(os.Args, "-ack-stopped")
		}
		return run()
	}
	unchanged := func() {
		var count int64
		var row tunnel.Agent
		if db.Table("starter_sessions").Count(&count).Error != nil || count != 3 || db.Where("id=?", agent.ID).Take(&row).Error != nil || row.Generation != 2 || row.Version != 3 || row.CredentialHash == "" {
			t.Fatal("failed quarantine partially committed")
		}
	}
	if invoke(false) == nil {
		t.Fatal("missing acknowledgement accepted")
	}
	unchanged()
	os.Args = []string{"starterctl", "tunnel-restore-reset", "-driver", "sqlite", "-ack-stopped", "-tenant", "alpha"}
	if run() == nil {
		t.Fatal("global restore reset silently ignored tenant selector")
	}
	unchanged()
	// Fail the last substep, after identity/gateway resets wrote their own audits.
	if e = db.Exec("CREATE TRIGGER restore_audit_fault BEFORE INSERT ON starter_audit_events WHEN NEW.action='tunnel.credentials.reset' BEGIN SELECT RAISE(ABORT,'fixture late audit failure'); END;").Error; e != nil {
		t.Fatal("late fault fixture failed")
	}
	if invoke(true) == nil {
		t.Fatal("late audit failure accepted")
	}
	unchanged()
	if e = db.Exec("DROP TRIGGER restore_audit_fault").Error; e != nil {
		t.Fatal("late fault removal failed")
	}
	if e = invoke(true); e != nil {
		t.Fatal("quarantine command failed")
	}
	if _, e = output.Seek(0, 0); e != nil {
		t.Fatal("report seek failed")
	}
	var report restoreTrustReport
	if e = json.NewDecoder(output).Decode(&report); e != nil || report.Format != "starter-tunnel-restore-reset/v1" || report.Identity.Sessions != 3 || report.Devices.Agents != 1 || report.Devices.Credentials != 1 || report.Devices.AuditID == "" {
		t.Fatal("structured restore reset report incomplete")
	}
	var after tunnel.Agent
	if e = db.Where("id=?", agent.ID).Take(&after).Error; e != nil || after.CredentialHash != "" || after.Generation != 3 || after.Version != 4 || after.OwnerID != agent.OwnerID || after.SiteID != agent.SiteID {
		t.Fatal("quarantine topology or generation incorrect")
	}
}
