package runtime

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
)

// Both callers can update the same work order. Switching the credential must
// fail the precondition even when ordinary scope and version checks would pass.
func TestAccountMatchRejectsReplacementBeforeBusinessAccess(t *testing.T) {
	f, customers := customerSetup(t)
	suiteConfig.Starter.Modules = []string{"workorders"}
	f.engine = Routers()
	const orders = "/starter/tenants/alpha/workorders"
	var order struct {
		ID, Status string
		Version    int
	}
	attachmentData(t, f.call(t, 0, "POST", orders, `{"title":"Pinned","status":"open","priority":1,"urgent":false}`, 200), &order)
	path := orders + "/" + order.ID
	customer := customerPath("alpha", customers[0].ID)
	const patch = `{"title":"Pinned","status":"closed","priority":1,"urgent":false,"version":1}`
	alice, bob, reader := "local:"+f.subjects[0], "local:"+f.subjects[1], "local:"+f.subjects[2]
	call := func(user int, method, path, body string, status int, conditions ...string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		if user >= 0 {
			r.Header.Set("x-token", f.tokens[user])
		}
		for _, value := range conditions {
			r.Header.Add("If-Account-Match", value)
		}
		out := httptest.NewRecorder()
		f.engine.ServeHTTP(out, r)
		if out.Code != status {
			t.Fatalf("%s %s want %d got %d", method, path, status, out.Code)
		}
		if status == 412 {
			var refusal struct {
				Code  int
				Error struct{ Key string }
				Data  json.RawMessage
			}
			mustAdmin(t, json.Unmarshal(out.Body.Bytes(), &refusal))
			if refusal.Code != 412 || refusal.Error.Key != "account_changed" || refusal.Data != nil || out.Header().Get("Set-Cookie") != "" || out.Header().Get("Cache-Control") != "no-store" || strings.Contains(out.Body.String(), "gva:") {
				t.Fatal("unexpected or identifying precondition failure")
			}
		}
		return out
	}
	call(-1, "GET", customer, "", 401, alice)
	call(0, "GET", customer, "", 200, alice)
	call(1, "GET", customer, "", 404, bob)
	call(1, "GET", customerPath("beta", ""), "", 403, bob)
	call(2, "PATCH", path, patch, 403, reader)
	mustAdmin(t, testfixture.SetCRUD(context.Background(), f.db, modules.Catalog(), "alpha", f.subjects[1], "tenant", "tenant"))
	count := func() int64 {
		var n int64
		mustAdmin(t, f.db.Model(&audit.Event{}).Count(&n).Error)
		return n
	}
	before := count()
	call(1, "PATCH", path, patch, 412, alice)
	revisions := `{"items":[{"id":"` + order.ID + `","version":1}]`
	call(1, "POST", batchPreview, revisions+"}", 412, alice)
	call(1, "POST", batchStatus, revisions+`,"status":"closed"}`, 412, alice)
	call(0, "POST", batchPreview, revisions+"}", 200, alice)
	for _, conditions := range [][]string{{""}, {"*"}, {"oidc:" + f.subjects[0]}, {alice, alice}, {alice, bob}, {alice + ", " + bob}, {strings.ToUpper(alice)}} {
		call(0, "GET", customer, "", 412, conditions...)
	}
	call(1, "GET", orders, "", 412, alice)
	call(1, "GET", path, "", 412, alice)
	call(1, "DELETE", customer, `{"version":1}`, 412, alice)
	call(1, "POST", customerPath("alpha", ""), `{"name":"wrong account","phone":""}`, 412, alice)
	attachmentData(t, call(1, "GET", path, "", 200, bob), &order)
	if order.Status != "open" || order.Version != 1 || count() != before {
		t.Fatal("rejected action changed data or audit")
	}
	call(0, "GET", customer, "", 200)
	call(1, "PATCH", path, patch, 200, bob)
	call(1, "PATCH", path, patch, 409, bob)
	var event audit.Event
	mustAdmin(t, f.db.Where("resource_id = ? AND action = ?", order.ID, "workorders.update").Take(&event).Error)
	if event.Actor != f.subjects[1] || count() != before+1 {
		t.Fatal("expected exactly one audited update by the authenticated caller")
	}
	mustAdmin(t, testfixture.SetCRUD(context.Background(), f.db, modules.Catalog(), "alpha", f.subjects[1], "none", "none"))
	call(1, "GET", path, "", 403, bob)
	mustAdmin(t, f.db.Exec("UPDATE starter_accounts SET enabled=FALSE WHERE id=?", strings.TrimPrefix(f.subjects[1], "gva:")).Error)
	call(1, "GET", path, "", 401, alice)
}
