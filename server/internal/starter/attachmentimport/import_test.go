package attachmentimport

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/attachments"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type fixture struct {
	db         *gorm.DB
	root, path string
	plan       Plan
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := &fixture{db: testutil.Open(t), root: t.TempDir(), path: filepath.Join(t.TempDir(), "plan.json"), plan: Plan{Format: Format, SourceID: "legacy-local-v1"}}
	ctx := context.Background()
	for _, err := range []error{migrate.Install(ctx, f.db), f.db.Exec("CREATE TABLE exa_file_upload_and_downloads (id BIGINT PRIMARY KEY,name TEXT,key TEXT,url TEXT,deleted_at TIMESTAMP)").Error} {
		if err != nil {
			t.Fatal(err)
		}
	}
	for i, tenant := range []string{"alpha", "beta"} {
		id := int64(i + 1)
		u := uuid.NewString()
		subject := "gva:" + u
		key := fmt.Sprintf("file%d.txt", id)
		data := []byte("legacy-content-" + key)
		if err := testfixture.Account(ctx, f.db, subject); err != nil {
			t.Fatal(err)
		}
		if err := f.db.Create(&sourceRow{ID: id, Name: "untrusted legacy name", Key: key, URL: "https://unreachable.invalid/never-fetch"}).Error; err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(f.root, key), data, 0600); err != nil {
			t.Fatal(err)
		}
		f.plan.Entries = append(f.plan.Entries, Entry{LegacyID: id, Key: key, TenantID: tenant, OwnerID: subject, Name: fmt.Sprintf("Reviewed %d.txt", id), SizeBytes: int64(len(data)), SHA256: attachments.Digest(data)})
	}
	for _, v := range f.plan.Entries {
		if _, err := testfixture.Bootstrap(ctx, f.db, access.CoreCatalog(), v.TenantID, []testfixture.MemberInput{{Subject: v.OwnerID, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{v.OwnerID}); err != nil {
			t.Fatal(err)
		}
	}
	f.save(t)
	return f
}
func (f *fixture) save(t *testing.T) string {
	t.Helper()
	raw, err := json.Marshal(f.plan)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(f.path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	return attachments.Digest(raw)
}
func (f *fixture) run(t *testing.T, apply bool) Report {
	t.Helper()
	r, err := Run(context.Background(), f.db, f.path, f.root, f.save(t), apply)
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func count(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var n int64
	if err := db.Table(table).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}
func TestCheckIsReadOnly(t *testing.T) {
	f := newFixture(t)
	before := count(t, f.db, "starter_audit_events")
	sql := "PRAGMA query_only=ON"
	reset := "PRAGMA query_only=OFF"
	if f.db.Dialector.Name() == "postgres" {
		sql = "SET default_transaction_read_only=on"
		reset = "SET default_transaction_read_only=off"
	}
	if err := f.db.Exec(sql).Error; err != nil {
		t.Fatal(err)
	}
	defer f.db.Exec(reset)
	r, err := Run(context.Background(), f.db, f.path, f.root, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if r.Status != "checked" || len(r.Items) != 2 || r.Items[0].Status != "ready" {
		t.Fatal(r)
	}
	for _, table := range []string{"starter_attachments", "starter_attachment_blobs", "starter_attachment_imports"} {
		if count(t, f.db, table) != 0 {
			t.Fatal("check wrote", table)
		}
	}
	if count(t, f.db, "starter_audit_events") != before {
		t.Fatal("check wrote audit")
	}
}
func TestApplyReplayRenameAndDeletion(t *testing.T) {
	f := newFixture(t)
	r := f.run(t, true)
	if r.Items[0].Status != "imported" || r.Items[1].Status != "imported" {
		t.Fatal(r)
	}
	for _, table := range []string{"starter_attachments", "starter_attachment_blobs", "starter_attachment_imports"} {
		if count(t, f.db, table) != 2 {
			t.Fatal(table)
		}
	}
	before := count(t, f.db, "starter_audit_events")
	replay := f.run(t, true)
	if replay.Items[0].Status != "already_imported" || count(t, f.db, "starter_audit_events") != before {
		t.Fatal("non-idempotent", replay)
	}
	e := f.plan.Entries[0]
	ctx := identity.WithPrincipal(context.Background(), identity.GVA(strings.TrimPrefix(e.OwnerID, "gva:")))
	svc := attachments.New(f.db)
	renamed, err := svc.Rename(ctx, e.TenantID, r.Items[0].AttachmentID, "Renamed.txt", 1)
	if err != nil {
		t.Fatal(err)
	}
	f.run(t, true)
	got, err := svc.Get(ctx, e.TenantID, renamed.ID)
	if err != nil || got.Name != "Renamed.txt" {
		t.Fatal("replay overwrote rename", err)
	}
	if _, err = svc.Delete(ctx, e.TenantID, got.ID, got.Version); err != nil {
		t.Fatal(err)
	}
	replay = f.run(t, true)
	if replay.Items[0].Status != "already_deleted" || count(t, f.db, "starter_attachment_blobs") != 1 {
		t.Fatal("replay resurrected", replay)
	}
	for _, entry := range f.plan.Entries {
		var src sourceRow
		if err = f.db.Where("id=?", entry.LegacyID).Take(&src).Error; err != nil {
			t.Fatal(err)
		}
		if src.Key != entry.Key || src.Name != "untrusted legacy name" || src.DeletedAt != nil {
			t.Fatal("source modified")
		}
		data, err := os.ReadFile(filepath.Join(f.root, entry.Key))
		if err != nil || attachments.Digest(data) != entry.SHA256 {
			t.Fatal("source file modified", err)
		}
	}
}
func TestReviewedMappingCannotBeReassigned(t *testing.T) {
	for _, mode := range []string{"hash", "owner", "tenant", "source", "name", "target-content"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t)
			r := f.run(t, true)
			before := count(t, f.db, "starter_audit_events")
			sha := f.save(t)
			switch mode {
			case "hash":
				sha = strings.Repeat("0", 64)
			case "owner":
				f.plan.Entries[0].OwnerID = f.plan.Entries[1].OwnerID
			case "tenant":
				f.plan.Entries[0].TenantID = "beta"
			case "source":
				f.plan.SourceID = "other-source"
			case "name":
				f.plan.Entries[0].Name = "Changed.txt"
			case "target-content":
				if err := f.db.Model(&attachments.Blob{}).Where("attachment_id=?", r.Items[0].AttachmentID).Update("data", []byte("bad")).Error; err != nil {
					t.Fatal(err)
				}
			}
			if mode != "hash" {
				sha = f.save(t)
			}
			if _, err := Run(context.Background(), f.db, f.path, f.root, sha, true); err == nil {
				t.Fatal("changed reviewed mapping accepted")
			}
			if count(t, f.db, "starter_attachments") != 2 || count(t, f.db, "starter_audit_events") != before {
				t.Fatal("partial writes")
			}
		})
	}
}
func TestImportRejectsUntrustedSourcesAndOwners(t *testing.T) {
	for _, mode := range []string{"hash", "size", "symlink", "directory", "missing-file", "changed-key", "deleted-source", "disabled-owner", "deleted-owner", "no-membership", "revoked-read", "outside-root", "unknown-json", "duplicate-json", "symlink-plan"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t)
			entry := &f.plan.Entries[0]
			exec := func(sql string, args ...any) {
				t.Helper()
				if err := f.db.Exec(sql, args...).Error; err != nil {
					t.Fatal(err)
				}
			}
			switch mode {
			case "hash":
				entry.SHA256 = strings.Repeat("0", 64)
			case "size":
				entry.SizeBytes++
			case "symlink":
				if err := os.Remove(filepath.Join(f.root, entry.Key)); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(filepath.Join(f.root, f.plan.Entries[1].Key), filepath.Join(f.root, entry.Key)); err != nil {
					t.Fatal(err)
				}
			case "directory":
				_ = os.Remove(filepath.Join(f.root, entry.Key))
				if err := os.Mkdir(filepath.Join(f.root, entry.Key), 0700); err != nil {
					t.Fatal(err)
				}
			case "missing-file":
				_ = os.Remove(filepath.Join(f.root, entry.Key))
			case "changed-key":
				exec("UPDATE exa_file_upload_and_downloads SET key='changed' WHERE id=1")
			case "deleted-source":
				exec("UPDATE exa_file_upload_and_downloads SET deleted_at=CURRENT_TIMESTAMP WHERE id=1")
			case "disabled-owner":
				exec("UPDATE starter_accounts SET enabled=FALSE WHERE id=?", strings.TrimPrefix(f.plan.Entries[0].OwnerID, "gva:"))
			case "deleted-owner":
				exec("UPDATE starter_accounts SET deleted_at=CURRENT_TIMESTAMP WHERE id=?", strings.TrimPrefix(f.plan.Entries[0].OwnerID, "gva:"))
			case "no-membership":
				exec("UPDATE starter_tenant_members SET enabled=FALSE WHERE tenant_id='alpha'")
			case "revoked-read":
				exec("DELETE FROM starter_role_permissions WHERE permission_key='attachments.read'")
			case "outside-root":
				entry.Key = "../outside.txt"
			}
			sha := f.save(t)
			switch mode {
			case "unknown-json":
				_ = os.WriteFile(f.path, []byte(`{"format":"starter-attachment-import/v1","sourceId":"local","entries":[],"owner":"evil"}`), 0600)
			case "duplicate-json":
				_ = os.WriteFile(f.path, []byte(`{"format":"x","format":"y"}`), 0600)
			case "symlink-plan":
				original := f.path
				f.path = filepath.Join(t.TempDir(), "linked.json")
				if err := os.Symlink(original, f.path); err != nil {
					t.Fatal(err)
				}
			}
			// Check rejects independently of the apply digest guard.
			if _, err := Run(context.Background(), f.db, f.path, f.root, sha, false); err == nil {
				t.Fatal("unsafe input accepted")
			}
			if count(t, f.db, "starter_attachments") != 0 || count(t, f.db, "starter_attachment_imports") != 0 {
				t.Fatal("failed check wrote")
			}
		})
	}
}
func TestWholeBatchRollsBackIncludingAudit(t *testing.T) {
	for _, failure := range []string{"second-ledger", "audit"} {
		t.Run(failure, func(t *testing.T) {
			f := newFixture(t)
			before := count(t, f.db, "starter_audit_events")
			callback := "test:fail-import"
			if err := f.db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
				if failure == "audit" && tx.Statement.Table == "starter_audit_events" {
					tx.AddError(errors.New("audit unavailable"))
				}
				if failure == "second-ledger" {
					if row, ok := tx.Statement.Dest.(*ledger); ok && row.LegacyID == 2 {
						tx.AddError(errors.New("ledger failure"))
					}
				}
			}); err != nil {
				t.Fatal(err)
			}
			defer f.db.Callback().Create().Remove(callback)
			if _, err := Run(context.Background(), f.db, f.path, f.root, f.save(t), true); err == nil {
				t.Fatal("fault ignored")
			}
			for _, table := range []string{"starter_attachments", "starter_attachment_blobs", "starter_attachment_imports"} {
				if count(t, f.db, table) != 0 {
					t.Fatal("partial batch", table)
				}
			}
			if count(t, f.db, "starter_audit_events") != before {
				t.Fatal("partial audit")
			}
		})
	}
}
func TestPlanBounds(t *testing.T) {
	f := newFixture(t)
	for _, mode := range []string{"empty", "duplicate-id", "duplicate-key", "101-entries", "over-batch", "over-file", "bad-subject", "bad-name", "bad-source", "oversize-plan"} {
		t.Run(mode, func(t *testing.T) {
			p := f.plan
			p.Entries = append([]Entry(nil), f.plan.Entries...)
			switch mode {
			case "empty":
				p.Entries = nil
			case "duplicate-id":
				p.Entries[1].LegacyID = 1
			case "duplicate-key":
				p.Entries[1].Key = p.Entries[0].Key
			case "101-entries", "over-batch":
				n := 101
				if mode == "over-batch" {
					n = 6
				}
				p.Entries = nil
				for i := 0; i < n; i++ {
					e := f.plan.Entries[0]
					e.LegacyID = int64(i + 1)
					e.Key = fmt.Sprintf("f%d", i)
					e.SizeBytes = attachments.MaxBytes
					p.Entries = append(p.Entries, e)
				}
			case "over-file":
				p.Entries[0].SizeBytes = attachments.MaxBytes + 1
			case "bad-subject":
				p.Entries[0].OwnerID = "admin"
			case "bad-name":
				p.Entries[0].Name = "a\nb"
			case "bad-source":
				p.SourceID = "../x"
			}
			raw, _ := json.Marshal(p)
			if mode == "oversize-plan" {
				raw = append(raw, []byte(strings.Repeat(" ", 1<<20))...)
			}
			if _, err := parse(raw); err == nil {
				t.Fatal("unbounded plan accepted")
			}
		})
	}
}
