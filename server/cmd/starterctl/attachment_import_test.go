package main

import (
	"context"
	"encoding/json"
	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/attachmentimport"
	"github.com/XUJiahua/starter/server/internal/starter/attachments"
	starterdb "github.com/XUJiahua/starter/server/internal/starter/dbopen"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestAttachmentImportCLIRequiresReviewedPlanAndNeverWritesOnCheck(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "db.sqlite")
	t.Setenv("STARTER_DATABASE_DSN", path)
	old := os.Args
	t.Cleanup(func() { os.Args = old })
	invoke := func(command string, args ...string) error {
		os.Args = append([]string{"starterctl", command, "-driver", "sqlite"}, args...)
		return run()
	}
	if err := invoke("install"); err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(starterdb.SQLite(path), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	exec := func(sql string, args ...any) {
		t.Helper()
		if err := db.Exec(sql, args...).Error; err != nil {
			t.Fatal(err)
		}
	}
	u := uuid.NewString()
	if err = testfixture.Account(context.Background(), db, "gva:"+u); err != nil {
		t.Fatal(err)
	}
	exec("CREATE TABLE exa_file_upload_and_downloads(id INTEGER PRIMARY KEY,name TEXT,key TEXT,url TEXT,deleted_at TIMESTAMP)")
	exec("INSERT INTO exa_file_upload_and_downloads(id,key) VALUES(1,'old.txt')")
	if _, err = testfixture.Bootstrap(context.Background(), db, access.CoreCatalog(), "alpha", []testfixture.MemberInput{{Subject: "gva:" + u, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{"gva:" + u}); err != nil {
		t.Fatal(err)
	}

	data := []byte("explicit import bytes")
	if err := os.WriteFile(filepath.Join(root, "old.txt"), data, 0600); err != nil {
		t.Fatal(err)
	}
	p := attachmentimport.Plan{Format: attachmentimport.Format, SourceID: "cli-v1", Entries: []attachmentimport.Entry{{LegacyID: 1, Key: "old.txt", TenantID: "alpha", OwnerID: "gva:" + u, Name: "Reviewed.txt", SizeBytes: int64(len(data)), SHA256: attachments.Digest(data)}}}
	raw, err := json.Marshal(p)
	if err != nil {
		t.Fatal(err)
	}
	plan := filepath.Join(root, "plan.json")
	if err = os.WriteFile(plan, raw, 0600); err != nil {
		t.Fatal(err)
	}
	args := []string{"-plan", plan, "-source-root", root}
	if err = invoke("attachment-import-check", args...); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err = db.Table("starter_attachments").Count(&n).Error; err != nil || n != 0 {
		t.Fatal("check wrote", n, err)
	}
	if err = invoke("attachment-import-apply", args...); err == nil {
		t.Fatal("apply without digest accepted")
	}
	if err = invoke("attachment-import-apply", append(args, "-plan-sha256", strings.Repeat("0", 64))...); err == nil {
		t.Fatal("wrong digest accepted")
	}
	if err = invoke("attachment-import-apply", append(args, "-plan-sha256", attachments.Digest(raw))...); err != nil {
		t.Fatal(err)
	}
	if err = db.Table("starter_attachments").Count(&n).Error; err != nil || n != 1 {
		t.Fatal("apply not persisted", n, err)
	}
	if err = invoke("attachment-import-apply", append(args, "-plan-sha256", attachments.Digest(raw))...); err != nil {
		t.Fatal(err)
	}
	if err = db.Table("starter_attachment_imports").Count(&n).Error; err != nil || n != 1 {
		t.Fatal("replay duplicated", n, err)
	}
}
