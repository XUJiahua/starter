package runtime

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/modules/workorders"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const workorderPath = "/starter/tenants/alpha/workorders"
const batchPreview = workorderPath + "/batch/preview"
const batchStatus = workorderPath + "/batch/status"

func batchSetup(t *testing.T) (*attachmentFixture, []workorders.Record) {
	t.Helper()
	f := attachmentSetup(t)
	suiteConfig.Starter.Modules = []string{"workorders"}
	f.engine = Routers()
	rows := make([]workorders.Record, 5)
	for i, user := range []int{0, 0, 0, 1, 0} {
		path := workorderPath
		if i == 4 {
			path = strings.Replace(path, "alpha", "beta", 1)
		}
		body := fmt.Sprintf(`{"title":"Private %d","status":"open","priority":%d,"urgent":true}`, i, i+1)
		attachmentData(t, f.call(t, user, "POST", path, body, 200), &rows[i])
	}
	return f, rows
}

func batchBody(status string, rows ...workorders.Record) string {
	items := []string{}
	for _, row := range rows {
		items = append(items, fmt.Sprintf(`{"id":%q,"version":%d}`, row.ID, row.Version))
	}
	extra := ""
	if status != "" {
		extra = fmt.Sprintf(`,"status":%q`, status)
	}
	return `{"items":[` + strings.Join(items, ",") + `]` + extra + `}`
}

func TestWorkorderBatchScopeAndStrictInput(t *testing.T) {
	f, rows := batchSetup(t)
	a, b := rows[0], rows[1]
	body := batchBody("closed", a, b)
	for _, command := range []struct{ path, status string }{{batchPreview, ""}, {batchStatus, "closed"}} {
		req := batchBody(command.status, a)
		f.call(t, -1, "POST", command.path, req, 401)
		for _, user := range []int{2, 3, 4} {
			f.call(t, user, "POST", command.path, req, 403)
		}
		for _, hidden := range rows[3:] {
			out := f.call(t, 0, "POST", command.path, batchBody(command.status, hidden), 404)
			if strings.Contains(out.Body.String(), hidden.ID) || strings.Contains(out.Body.String(), hidden.Title) {
				t.Fatal("disclosed hidden order")
			}
		}
		f.call(t, 0, "POST", command.path+"?tenant=beta", req, 400)
		f.call(t, 0, "POST", command.path, batchBody(command.status, a, a), 400)
		f.call(t, 0, "POST", command.path, batchBody(command.status), 400)
	}
	f.call(t, 0, "POST", batchPreview, body, 400)
	for _, bad := range []string{
		body + "{}", strings.Repeat(" ", 16385) + body, "null", batchBody("", a), batchBody(" closed", a), batchBody("future", a),
		strings.Replace(body, `"status"`, `"Status"`, 1),
		strings.Replace(body, `"status"`, `"status":"open","status"`, 1),
		strings.Replace(body, `"items"`, `"tenantId":"beta","items"`, 1),
		strings.Replace(body, b.ID, "not-an-id", 1),
		strings.Replace(body, b.ID, `x","ownerId":"forged","id":"`+b.ID, 1),
		strings.Replace(body, `"version":1}]`, `"version":0}]`, 1),
		strings.Replace(body, `"version":1}]`, `"version":9007199254740992}]`, 1),
		strings.Replace(body, `"version":1}]`, `"version":1,"Version":1}]`, 1),
		strings.Replace(body, `"version":1}]`, `"version":1,"ownerId":"other"}]`, 1),
	} {
		f.call(t, 0, "POST", batchStatus, bad, 400)
	}
	tooMany := []workorders.Record{a}
	for len(tooMany) < 101 {
		tooMany = append(tooMany, workorders.Record{ID: uuid.NewString(), Version: 1})
	}
	f.call(t, 0, "POST", batchStatus, batchBody("closed", tooMany...), 400)
	f.call(t, 0, "POST", batchPreview, batchBody("", tooMany...), 400)
	stale := b
	stale.Version++
	f.call(t, 0, "POST", batchPreview, batchBody("", a, stale), 409)
	var preview []workorders.Record
	attachmentData(t, f.call(t, 0, "POST", batchPreview, batchBody("", b, a), 200), &preview)
	if len(preview) != 2 || preview[0].ID != b.ID || preview[1].ID != a.ID || preview[1].Version != 1 || preview[1].Title != a.Title || preview[1].Status != "open" {
		t.Fatalf("incorrect preview %v", preview)
	}
	for _, scopes := range [][2]string{{"tenant", "own"}, {"own", "tenant"}} {
		mustAdmin(t, testfixture.SetCRUD(context.Background(), f.db, modules.Catalog(), "alpha", f.subjects[0], scopes[0], scopes[1]))
		f.call(t, 0, "POST", batchPreview, batchBody("", rows[3]), 404)
		f.call(t, 0, "POST", batchStatus, batchBody("closed", rows[3]), 404)
	}
	mustAdmin(t, testfixture.SetCRUD(context.Background(), f.db, modules.Catalog(), "alpha", f.subjects[0], "tenant", "tenant"))
	f.call(t, 0, "POST", batchPreview, batchBody("", rows[3]), 200)
	f.call(t, 0, "POST", batchStatus, batchBody("closed", rows[4]), 404)
	var summary struct{ Updated, Skipped, Remaining int }
	attachmentData(t, f.call(t, 0, "POST", batchStatus, batchBody("open", a), 200), &summary)
	if summary.Skipped != 1 || summary.Updated != 0 {
		t.Fatalf("no-op result %+v", summary)
	}
	attachmentData(t, f.call(t, 0, "POST", batchStatus, batchBody("closed", a, rows[3]), 200), &summary)
	if summary.Updated != 2 || summary.Skipped != 0 || summary.Remaining != 0 {
		t.Fatalf("result %+v", summary)
	}
	checkBatchWrites(t, f, rows, 0, 3)
}

func checkBatchWrites(t *testing.T, f *attachmentFixture, rows []workorders.Record, changed ...int) {
	t.Helper()
	expected := map[int]bool{}
	for _, i := range changed {
		expected[i] = true
	}
	var updates []audit.Event
	mustAdmin(t, f.db.Where("action = ?", "workorders.update").Find(&updates).Error)
	if len(updates) != len(changed) {
		t.Fatalf("updates=%d; want %d", len(updates), len(changed))
	}
	for i, initial := range rows {
		var saved workorders.Record
		mustAdmin(t, f.db.Where("id = ?", initial.ID).Take(&saved).Error)
		if expected[i] {
			initial.Status = "closed"
			initial.Version++
			found := false
			for _, e := range updates {
				if e.Actor == f.subjects[0] && e.TenantID == "alpha" && e.ResourceID == initial.ID {
					found = true
				}
			}
			if !found {
				t.Errorf("missing audit for row %d", i)
			}
		}
		if saved.Status != initial.Status || saved.Version != initial.Version || saved.Title != initial.Title || saved.Priority != initial.Priority || saved.Urgent != initial.Urgent || saved.OwnerID != initial.OwnerID || saved.TenantID != initial.TenantID {
			t.Errorf("unexpected change in row %d", i)
		}
	}
}

func TestWorkorderBatchStopsOnFirstFailure(t *testing.T) {
	for failure, code := range map[string]int{"stale": 409, "audit": 500, "revoke": 403, "disable": 401} {
		t.Run(failure, func(t *testing.T) {
			f, rows := batchSetup(t)
			f.call(t, 0, "POST", batchPreview, batchBody("", rows[:3]...), 200)
			items := append([]workorders.Record(nil), rows[:3]...)
			if failure == "stale" {
				items[1].Version++
			}
			// Change the live gate as part of the first commit, or make the
			// second audit fail. No sleeps and no production test hook.
			mustAdmin(t, f.db.Callback().Create().Before("gorm:create").Register("test:batch", func(tx *gorm.DB) {
				e, ok := tx.Statement.Dest.(*audit.Event)
				if !ok || e.Action != "workorders.update" {
					return
				}
				if failure == "audit" && e.ResourceID == rows[1].ID {
					_ = tx.AddError(errors.New("audit failed"))
				}
				if e.ResourceID != rows[0].ID {
					return
				}
				sql := ""
				if failure == "revoke" {
					sql = "UPDATE starter_tenant_members SET enabled=FALSE WHERE tenant_id='alpha' AND account_id=?"
				}
				if failure == "disable" {
					sql = "UPDATE starter_accounts SET enabled=FALSE WHERE id=?"
				}
				if sql != "" {
					_ = tx.AddError(tx.Session(&gorm.Session{NewDB: true}).Exec(sql, strings.TrimPrefix(f.subjects[0], "gva:")).Error)
				}
			}))
			res := f.call(t, 0, "POST", batchStatus, batchBody("closed", items...), code)
			var errBody struct {
				Code     int
				Progress struct{ Updated, Skipped, Remaining int }
			}
			mustAdmin(t, json.Unmarshal(res.Body.Bytes(), &errBody))
			if errBody.Code != code || errBody.Progress.Updated != 1 || errBody.Progress.Skipped != 0 || errBody.Progress.Remaining != 1 || strings.Contains(res.Body.String(), "Private") || strings.Contains(res.Body.String(), rows[1].ID) {
				t.Fatalf("incorrect stopped prefix %s", res.Body.String())
			}
			checkBatchWrites(t, f, rows, 0)
		})
	}
}
