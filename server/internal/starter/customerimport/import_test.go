package customerimport

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/customers"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fixture struct {
	db   *gorm.DB
	path string
	plan Plan
}

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func newFixture(t *testing.T) *fixture {
	t.Helper()
	db := testutil.Open(t)
	ctx := context.Background()
	must(t, migrate.Install(ctx, db))
	must(t, db.Exec("CREATE TABLE exa_customers(id BIGINT PRIMARY KEY,customer_name TEXT,customer_phone_data TEXT,sys_user_id BIGINT,sys_user_authority_id BIGINT,created_at TIMESTAMP,updated_at TIMESTAMP,deleted_at TIMESTAMP)").Error)
	f := &fixture{db: db, path: filepath.Join(t.TempDir(), "plan.json"), plan: Plan{Format: Format, SourceID: "legacy-customers-v1"}}
	for i, tenant := range []string{"alpha", "beta"} {
		id := int64(i + 1)
		u := uuid.NewString()
		must(t, testfixture.Account(ctx, db, "gva:"+u))
		must(t, db.Exec("INSERT INTO exa_customers(id,customer_name,customer_phone_data,sys_user_id,sys_user_authority_id) VALUES(?,?,?,999,888)", id, "Private legacy name", "private-phone-test").Error)
		f.plan.Entries = append(f.plan.Entries, Entry{LegacyID: id, TenantID: tenant, OwnerID: "gva:" + u})
	}
	for _, v := range f.plan.Entries {
		_, err := testfixture.Bootstrap(ctx, db, access.CoreCatalog(), v.TenantID, []testfixture.MemberInput{{Subject: v.OwnerID, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{v.OwnerID})
		must(t, err)
	}
	scanned, e := Scan(ctx, db, 0, 100)
	must(t, e)
	for i, item := range scanned.Items {
		f.plan.Entries[i].SourceSHA256 = item.SourceSHA256
	}
	f.save(t)
	return f
}
func (f *fixture) save(t *testing.T) string {
	t.Helper()
	raw, e := json.Marshal(f.plan)
	must(t, e)
	must(t, os.WriteFile(f.path, raw, 0600))
	return digest(raw)
}
func (f *fixture) run(t *testing.T, apply bool) Report {
	t.Helper()
	r, e := Run(context.Background(), f.db, f.path, f.save(t), apply)
	must(t, e)
	return r
}
func count(t *testing.T, db *gorm.DB, table string) int64 {
	t.Helper()
	var n int64
	must(t, db.Table(table).Count(&n).Error)
	return n
}
func TestReadOnlyScanCheckAndPrivacy(t *testing.T) {
	f := newFixture(t)
	before := count(t, f.db, "starter_audit_events")
	on, off := "PRAGMA query_only=ON", "PRAGMA query_only=OFF"
	if f.db.Dialector.Name() == "postgres" {
		on = "SET default_transaction_read_only=on"
		off = "SET default_transaction_read_only=off"
	}
	must(t, f.db.Exec(on).Error)
	defer f.db.Exec(off)
	page, e := Scan(context.Background(), f.db, 0, 1)
	must(t, e)
	if len(page.Items) != 1 || page.NextID != 1 || !page.Items[0].Valid || *page.Items[0].LegacyUserID != 999 {
		t.Fatal(page)
	}
	next, e := Scan(context.Background(), f.db, page.NextID, 1)
	must(t, e)
	if len(next.Items) != 1 || next.Items[0].LegacyID != 2 {
		t.Fatal(next)
	}
	checked, e := Run(context.Background(), f.db, f.path, "", false)
	must(t, e)
	if checked.Status != "checked" || checked.Items[0].Status != "ready" {
		t.Fatal(checked)
	}
	for _, out := range []any{page, checked} {
		raw, _ := json.Marshal(out)
		if strings.Contains(string(raw), "Private legacy name") || strings.Contains(string(raw), "private-phone-test") {
			t.Fatal("scan/check leaked contact values")
		}
	}
	if count(t, f.db, "starter_customers") != 0 || count(t, f.db, "starter_customer_imports") != 0 || count(t, f.db, "starter_audit_events") != before {
		t.Fatal("read-only check mutated state")
	}
}
func TestApplyExplicitScopesReplayAndDeletion(t *testing.T) {
	f := newFixture(t)
	r := f.run(t, true)
	if r.Items[0].Status != "imported" || r.Items[1].Status != "imported" {
		t.Fatal(r)
	}
	if count(t, f.db, "starter_customers") != 2 || count(t, f.db, "starter_customer_imports") != 2 {
		t.Fatal("missing imported targets")
	}
	e := f.plan.Entries[0]
	ctx := identity.WithPrincipal(context.Background(), identity.Principal{Subject: e.OwnerID})
	service := customers.New(f.db)
	got, err := service.Get(ctx, e.TenantID, r.Items[0].CustomerID)
	must(t, err)
	if got.Name != "Private legacy name" || got.Phone != "private-phone-test" || got.OwnerID != e.OwnerID {
		t.Fatal("source role inferred ownership", got)
	}
	before := count(t, f.db, "starter_audit_events")
	replay := f.run(t, true)
	if replay.Items[0].Status != "already_imported" || count(t, f.db, "starter_audit_events") != before {
		t.Fatal("non-idempotent replay")
	}
	changed, err := service.Update(ctx, e.TenantID, got.ID, "Business revised", "new-contact", got.Version)
	must(t, err)
	f.run(t, true)
	latest, err := service.Get(ctx, e.TenantID, got.ID)
	must(t, err)
	if latest.Name != changed.Name || latest.Phone != changed.Phone {
		t.Fatal("replay overwrote business edit")
	}
	_, err = service.Delete(ctx, e.TenantID, latest.ID, latest.Version)
	must(t, err)
	replay = f.run(t, true)
	if replay.Items[0].Status != "already_deleted" {
		t.Fatal("replay revived deleted customer")
	}
	var source sourceRow
	must(t, sourceQuery(f.db).Where("id=1").Take(&source).Error)
	hash, hashErr := sourceSHA(source)
	must(t, hashErr)
	if hash != e.SourceSHA256 {
		t.Fatal("source changed")
	}
}
func TestSourceDriftAndOwnerChecks(t *testing.T) {
	for _, mode := range []string{"name", "phone", "owner-hint", "role-hint", "updated-at", "deleted", "no-membership", "no-read", "disabled-owner", "deleted-owner", "mapping", "source-id"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t)
			if mode == "mapping" || mode == "source-id" {
				f.run(t, true)
			}
			switch mode {
			case "name":
				must(t, f.db.Exec("UPDATE exa_customers SET customer_name='changed' WHERE id=1").Error)
			case "phone":
				must(t, f.db.Exec("UPDATE exa_customers SET customer_phone_data='changed' WHERE id=1").Error)
			case "owner-hint":
				must(t, f.db.Exec("UPDATE exa_customers SET sys_user_id=1 WHERE id=1").Error)
			case "role-hint":
				must(t, f.db.Exec("UPDATE exa_customers SET sys_user_authority_id=1 WHERE id=1").Error)
			case "updated-at":
				must(t, f.db.Exec("UPDATE exa_customers SET updated_at=? WHERE id=1", time.Now()).Error)
			case "deleted":
				must(t, f.db.Exec("UPDATE exa_customers SET deleted_at=? WHERE id=1", time.Now()).Error)
			case "no-membership":
				must(t, f.db.Exec("UPDATE starter_tenant_members SET enabled=FALSE WHERE tenant_id='alpha'").Error)
			case "no-read":
				must(t, f.db.Exec("DELETE FROM starter_role_permissions WHERE permission_key='customers.read'").Error)
			case "disabled-owner":
				must(t, f.db.Exec("UPDATE starter_accounts SET enabled=FALSE WHERE id=?", strings.TrimPrefix(f.plan.Entries[0].OwnerID, "gva:")).Error)
			case "deleted-owner":
				must(t, f.db.Exec("UPDATE starter_accounts SET deleted_at=CURRENT_TIMESTAMP WHERE id=?", strings.TrimPrefix(f.plan.Entries[0].OwnerID, "gva:")).Error)
			case "mapping":
				f.plan.Entries[0].TenantID = "beta"
				f.plan.Entries[0].OwnerID = f.plan.Entries[1].OwnerID
			case "source-id":
				f.plan.SourceID = "other-source"
			}
			before := count(t, f.db, "starter_customers")
			if _, err := Run(context.Background(), f.db, f.path, f.save(t), true); err == nil {
				t.Fatal("source/mapping drift accepted", mode)
			}
			if count(t, f.db, "starter_customers") != before {
				t.Fatal("partial write on rejected drift")
			}
		})
	}
}
func TestAuditAndSecondLedgerFailureRollBackWholeBatch(t *testing.T) {
	for _, mode := range []string{"audit", "second-ledger"} {
		t.Run(mode, func(t *testing.T) {
			f := newFixture(t)
			before := count(t, f.db, "starter_audit_events")
			must(t, f.db.Callback().Create().Before("gorm:create").Register("test:import-fault", func(tx *gorm.DB) {
				if mode == "audit" && tx.Statement.Table == "starter_audit_events" {
					tx.AddError(errors.New("fault"))
				}
				if mode == "second-ledger" {
					if row, ok := tx.Statement.Dest.(*ledger); ok && row.LegacyID == 2 {
						tx.AddError(errors.New("fault"))
					}
				}
			}))
			defer f.db.Callback().Create().Remove("test:import-fault")
			if _, err := Run(context.Background(), f.db, f.path, f.save(t), true); err == nil {
				t.Fatal("fault ignored")
			}
			if count(t, f.db, "starter_customers") != 0 || count(t, f.db, "starter_customer_imports") != 0 || count(t, f.db, "starter_audit_events") != before {
				t.Fatal("partial batch committed")
			}
		})
	}
}
func TestInvalidRowsAreBoundedNotSilentlyTruncated(t *testing.T) {
	f := newFixture(t)
	must(t, f.db.Exec("UPDATE exa_customers SET customer_name=? WHERE id=1", strings.Repeat("名", 5000)).Error)
	report, e := Scan(context.Background(), f.db, 0, 100)
	must(t, e)
	if report.Items[0].Valid || report.Items[0].SourceSHA256 != "" {
		t.Fatal("oversize row truncated into a valid customer")
	}
	if _, e = Run(context.Background(), f.db, f.path, f.save(t), true); e == nil {
		t.Fatal("invalid source imported")
	}
	for _, args := range []struct {
		after int64
		limit int
	}{{-1, 1}, {0, 0}, {0, 101}} {
		if _, e = Scan(context.Background(), f.db, args.after, args.limit); e == nil {
			t.Fatal("unbounded scan accepted")
		}
	}
}
func TestPlanStrictnessDigestAndMissingTarget(t *testing.T) {
	f := newFixture(t)
	if _, err := Run(context.Background(), f.db, f.path, strings.Repeat("0", 64), true); err == nil {
		t.Fatal("unreviewed plan accepted")
	}
	for _, mode := range []string{"unknown", "duplicate", "case", "field", "empty", "101", "bad-owner", "bad-hash", "oversize"} {
		t.Run(mode, func(t *testing.T) {
			p := f.plan
			p.Entries = append([]Entry(nil), f.plan.Entries...)
			switch mode {
			case "empty":
				p.Entries = nil
			case "101":
				p.Entries = make([]Entry, 101)
			case "bad-owner":
				p.Entries[0].OwnerID = "admin"
			case "bad-hash":
				p.Entries[0].SourceSHA256 = "0"
			}
			raw, _ := json.Marshal(p)
			switch mode {
			case "unknown":
				raw = append(raw[:len(raw)-1], []byte(`,"password":"secret"}`)...)
			case "duplicate":
				raw = append(raw[:len(raw)-1], []byte(`,"sourceId":"other"}`)...)
			case "case":
				raw = append(raw[:len(raw)-1], []byte(`,"SOURCEID":"other"}`)...)
			case "field":
				raw = []byte(strings.Replace(string(raw), `"legacyId":1`, `"LEGACYID":1`, 1))
			case "oversize":
				raw = append(raw, []byte(strings.Repeat(" ", 1<<20))...)
			}
			if _, err := parse(raw); err == nil {
				t.Fatal("unsafe plan accepted", mode)
			}
		})
	}
	r := f.run(t, true)
	// Simulate a corrupt/incomplete restore; ordinary FK enforcement prevents
	// this state, and the importer must still refuse to recreate an absent row.
	if f.db.Dialector.Name() == "postgres" {
		must(t, f.db.Exec("ALTER TABLE starter_customer_imports DROP CONSTRAINT starter_customer_imports_customer_id_fkey").Error)
	} else {
		must(t, f.db.Exec("PRAGMA foreign_keys=OFF").Error)
	}
	must(t, f.db.Where("id=?", r.Items[0].CustomerID).Delete(&customers.Record{}).Error)
	if _, err := Run(context.Background(), f.db, f.path, f.save(t), true); err == nil {
		t.Fatal("missing target recreated")
	}
}

func TestInvalidTimestampNeverProducesAReviewedDigest(t *testing.T) {
	name := "valid"
	invalid := time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
	if _, err := sourceSHA(sourceRow{ID: 1, CustomerName: &name, CreatedAt: &invalid}); err == nil {
		t.Fatal("unencodable timestamp silently hashed")
	}
}
