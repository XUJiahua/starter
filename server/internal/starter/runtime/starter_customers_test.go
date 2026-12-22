package runtime

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"

	"github.com/XUJiahua/starter/server/internal/starter/customers"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/gin-gonic/gin"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func customerPath(tenant, id string) string {
	path := "/starter/tenants/" + tenant + "/customers"
	if id != "" {
		path += "/" + id
	}
	return path
}
func customerSetup(t *testing.T) (*attachmentFixture, []customers.Record) {
	t.Helper()
	f := attachmentSetup(t)
	suiteConfig.Starter.Customers = true
	s := customers.New(f.db)
	rows := []customers.Record{}
	for _, item := range []struct {
		user                int
		tenant, name, phone string
	}{{0, "alpha", "Alice private", "111-test"}, {1, "alpha", "Bob private", "222-test"}, {0, "beta", "Beta private", "333-test"}} {
		ctx := identity.WithPrincipal(context.Background(), identity.Principal{Subject: f.subjects[item.user]})
		row, e := s.Create(ctx, item.tenant, item.name, item.phone)
		mustAdmin(t, e)
		rows = append(rows, row)
	}
	f.engine = Routers()
	return f, rows
}
func TestCustomerPolicyMatrix(t *testing.T) {
	for i, name := range []string{"anonymous", "no_adapter", "owner_list", "peer_owner", "foreign_tenant", "readonly", "no_admin_bypass", "server_identity", "strict_dto", "versions", "soft_delete", "audit_rollback", "pagination", "tenant_write", "live_revoke", "live_account", "ambient_cookie", "disabled_feature", "role_change", "unicode_bounds"} {
		t.Run(fmt.Sprintf("%02d_%s", i+1, name), func(t *testing.T) {
			f, rows := customerSetup(t)
			list := customerPath("alpha", "")
			path := customerPath("alpha", rows[0].ID)
			ctx := context.Background()
			switch i {
			case 0:
				f.call(t, -1, "GET", list, "", 401)
				f.call(t, -1, "POST", list, `{"name":"new","phone":""}`, 401)
			case 1:
				engine := gin.New()
				customers.Register(engine.Group("/starter"), customers.New(f.db))
				w := httptest.NewRecorder()
				engine.ServeHTTP(w, httptest.NewRequest("GET", list, nil))
				if w.Code != 401 {
					t.Fatal(w.Code)
				}
			case 2:
				var got []customers.Record
				attachmentData(t, f.call(t, 0, "GET", list, "", 200), &got)
				if len(got) != 1 || got[0].ID != rows[0].ID || got[0].Phone != "111-test" {
					t.Fatal(got)
				}
			case 3:
				peer := customerPath("alpha", rows[1].ID)
				for _, method := range []string{"GET", "PATCH", "DELETE"} {
					body := `{"version":1}`
					if method == "PATCH" {
						body = `{"name":"forged","phone":"","version":1}`
					}
					f.call(t, 0, method, peer, body, 404)
				}
			case 4:
				f.call(t, 0, "GET", customerPath("alpha", rows[2].ID), "", 404)
				f.call(t, 1, "GET", customerPath("beta", rows[2].ID), "", 403)
			case 5:
				var got []customers.Record
				attachmentData(t, f.call(t, 2, "GET", list, "", 200), &got)
				if len(got) != 2 {
					t.Fatal(got)
				}
				f.call(t, 2, "POST", list, `{"name":"no","phone":""}`, 403)
				f.call(t, 2, "PATCH", path, `{"name":"no","phone":"","version":1}`, 403)
				f.call(t, 2, "DELETE", path, `{"version":1}`, 403)
			case 6:
				for _, user := range []int{3, 4} {
					f.call(t, user, "GET", list, "", 403)
					f.call(t, user, "POST", list, `{"name":"no","phone":""}`, 403)
				}
			case 7:
				var got customers.Record
				attachmentData(t, f.call(t, 0, "POST", list, `{"name":"Created","phone":"+1 test"}`, 200), &got)
				if got.TenantID != "alpha" || got.OwnerID != f.subjects[0] || got.Version != 1 {
					t.Fatal(got)
				}
			case 8:
				for _, body := range []string{`{"name":"x","phone":"","ownerId":"forged"}`, `{"name":"x","phone":"","tenantId":"beta"}`, `{"name":"x","NAME":"y"}`, `{"name":"x","name":"y"}`, `{"name":"x","phone":true}`, `{"name":"x"} {}`, `{"name":""}`} {
					f.call(t, 0, "POST", list, body, 400)
				}
				f.call(t, 0, "DELETE", path, `{"version":1,"ownerId":"forged"}`, 400)
			case 9:
				var got customers.Record
				attachmentData(t, f.call(t, 0, "PATCH", path, `{"name":"Revised","phone":"changed","version":1}`, 200), &got)
				if got.Version != 2 || got.OwnerID != rows[0].OwnerID {
					t.Fatal(got)
				}
				f.call(t, 0, "PATCH", path, `{"name":"stale","phone":"","version":1}`, 409)
				f.call(t, 0, "DELETE", path, `{"version":1}`, 409)
			case 10:
				f.call(t, 0, "DELETE", path, `{"version":1}`, 200)
				f.call(t, 0, "GET", path, "", 404)
				f.call(t, 0, "PATCH", path, `{"name":"restore","phone":"","version":2}`, 404)
				var row customers.Record
				mustAdmin(t, f.db.Where("id=?", rows[0].ID).Take(&row).Error)
				if row.DeletedAt == nil || row.Version != 2 {
					t.Fatal("missing tombstone")
				}
			case 11:
				mustAdmin(t, testfixture.FailAuditWrites(f.db))
				f.call(t, 0, "POST", list, `{"name":"rollback","phone":"private-test"}`, 500)
				f.call(t, 0, "PATCH", path, `{"name":"rollback","phone":"private-test","version":1}`, 500)
				f.call(t, 0, "DELETE", path, `{"version":1}`, 500)
				var row customers.Record
				mustAdmin(t, f.db.Where("id=?", rows[0].ID).Take(&row).Error)
				var count int64
				mustAdmin(t, f.db.Table("starter_customers").Count(&count).Error)
				if row.Name != rows[0].Name || row.Phone != rows[0].Phone || row.Version != 1 || row.DeletedAt != nil || count != 3 {
					t.Fatal("audit failure partially committed")
				}
			case 12:
				mustAdmin(t, f.db.Model(&customers.Record{}).Where("id=?", rows[1].ID).Update("id", "00000000-0000-4000-8000-000000000000").Error)
				var got []customers.Record
				attachmentData(t, f.call(t, 0, "GET", list+"?limit=1", "", 200), &got)
				if len(got) != 1 || got[0].ID != rows[0].ID {
					t.Fatal("scope applied after limit")
				}
				for _, q := range []string{"limit=0", "limit=101", "offset=-1", "offset=100001", "limit=bad"} {
					f.call(t, 0, "GET", list+"?"+q, "", 400)
				}
			case 13:
				mustAdmin(t, testfixture.SetCRUD(ctx, f.db, modules.Catalog(), "alpha", f.subjects[2], "tenant", "tenant"))
				var got customers.Record
				attachmentData(t, f.call(t, 2, "PATCH", customerPath("alpha", rows[1].ID), `{"name":"Tenant edit","phone":"allowed","version":1}`, 200), &got)
				if got.OwnerID != f.subjects[1] {
					t.Fatal("tenant write reassigned owner")
				}
			case 14:
				mustAdmin(t, testfixture.SetCRUD(ctx, f.db, modules.Catalog(), "alpha", f.subjects[0], "none", "none"))
				f.call(t, 0, "GET", path, "", 403)
				f.call(t, 0, "DELETE", path, `{"version":1}`, 403)
			case 15:
				mustAdmin(t, f.db.Exec("UPDATE starter_accounts SET enabled=FALSE WHERE id=?", strings.TrimPrefix(f.subjects[0], "gva:")).Error)
				f.call(t, 0, "GET", path, "", 401)
			case 16:
				r := httptest.NewRequest("DELETE", path, strings.NewReader(`{"version":1}`))
				r.Header.Set("Content-Type", "application/json")
				r.AddCookie(&http.Cookie{Name: "x-token", Value: f.tokens[0]})
				w := httptest.NewRecorder()
				f.engine.ServeHTTP(w, r)
				if w.Code != 401 {
					t.Fatal("ambient cookie wrote", w.Code)
				}
			case 17:
				suiteConfig.Starter.Customers = false
				f.engine = Routers()
				f.call(t, 0, "GET", list, "", 404)
				caps := f.call(t, 0, "GET", "/starter/capabilities", "", 200)
				if strings.Contains(strings.Split(caps.Body.String(), `"spaces"`)[0], `"customers"`) {
					t.Fatal(caps.Body.String())
				}
			case 18:
				if f.db.Exec("UPDATE starter_accounts SET authority_id=999").Error == nil {
					t.Fatal("obsolete active authority pointer accepted")
				}
				f.call(t, 0, "GET", path, "", 200)
			case 19:
				raw, _ := json.Marshal(map[string]string{"name": strings.Repeat("名", 200), "phone": strings.Repeat("号", 64)})
				f.call(t, 0, "POST", list, string(raw), 200)
				for _, input := range []map[string]string{{"name": strings.Repeat("名", 201), "phone": ""}, {"name": "valid", "phone": strings.Repeat("号", 65)}, {"name": "bad\nname", "phone": ""}, {"name": "valid", "phone": "bad\nphone"}} {
					raw, _ := json.Marshal(input)
					f.call(t, 0, "POST", list, string(raw), 400)
				}
			}
		})
	}
}
