// Package acceptance owns the fixed, independently maintained CRUD policy checks.
// The generator must not import or emit these checks. No test runs in parallel:
// every check owns its database and exercises the real opaque-session adapter.
package acceptance

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/access"
	starteraudit "github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identityhttp"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/modulecontract"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

var Checks = []string{
	"01_anonymous_list", "02_anonymous_create", "03_server_ownership", "04_persisted_fields",
	"05_owner_list", "06_tenant_list", "07_foreign_tenant_get", "08_foreign_tenant_update", "09_foreign_tenant_delete",
	"10_peer_get", "11_peer_update", "12_peer_delete", "13_tenant_reader", "14_readonly_create", "15_readonly_update", "16_readonly_delete",
	"17_no_admin_bypass", "18_live_revocation", "19_mass_assignment", "20_version_conflicts", "21_atomic_audit", "22_audit_failure_rollback",
	"23_strict_field_validation", "24_bounded_pagination", "25_scope_before_pagination", "26_disabled_account", "27_deleted_account", "28_invalid_resource_input",
}

type Register func(*gin.RouterGroup, *gorm.DB)
type fixture struct {
	t                *testing.T
	db               *gorm.DB
	engine           *gin.Engine
	spec             modulecontract.Manifest
	tokens, subjects []string
	alice, bob, beta string
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func object(raw []byte) map[string]interface{} {
	var m map[string]interface{}
	_ = json.Unmarshal(raw, &m)
	return m
}
func encoded(v interface{}) string { b, _ := json.Marshal(v); return string(b) }
func (f *fixture) path(tenant, id string) string {
	p := "/starter/tenants/" + tenant + "/" + f.spec.Name
	if id != "" {
		p += "/" + id
	}
	return p
}
func (f *fixture) call(user int, method, path, body string, status int) json.RawMessage {
	f.t.Helper()
	req := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	req.Header.Set("Content-Type", "application/json")
	if user >= 0 {
		req.Header.Set("x-token", f.tokens[user])
	}
	req.Header.Set("x-owner-id", "forged")
	req.Header.Set("x-tenant-id", "beta")
	req.Header.Set("x-role", "admin")
	w := httptest.NewRecorder()
	f.engine.ServeHTTP(w, req)
	if w.Code != status {
		f.t.Fatalf("%s %s: want %d got %d: %s", method, path, status, w.Code, w.Body.String())
	}
	var envelope struct {
		Code int             `json:"code"`
		Data json.RawMessage `json:"data"`
	}
	must(f.t, json.Unmarshal(w.Body.Bytes(), &envelope))
	if status == 200 && envelope.Code != 0 {
		f.t.Fatalf("non-success envelope: %s", w.Body.String())
	}
	return envelope.Data
}
func (f *fixture) create(user int, tenant string) string {
	row := object(f.call(user, "POST", f.path(tenant, ""), string(f.spec.Acceptance.Create), 200))
	id, ok := row["id"].(string)
	if !ok {
		f.t.Fatal("missing resource id")
	}
	return id
}
func (f *fixture) update(version int) string {
	values := object(f.spec.Acceptance.Update)
	values["version"] = version
	return encoded(values)
}
func (f *fixture) list(user int, tenant, query string) []map[string]interface{} {
	var rows []map[string]interface{}
	must(f.t, json.Unmarshal(f.call(user, "GET", f.path(tenant, "")+query, "", 200), &rows))
	if rows == nil {
		f.t.Fatal("list must be [] rather than null")
	}
	return rows
}
func (f *fixture) grant(user int, read, write string) {
	_, err := testfixture.SetPermissions(context.Background(), f.db, f.catalog(), "alpha", f.subjects[user], testfixture.CRUD(f.catalog(), read, write))
	must(f.t, err)
}
func (f *fixture) fields(raw []byte, expected []byte) {
	f.t.Helper()
	row := object(raw)
	for key, value := range object(expected) {
		if !reflect.DeepEqual(row[key], value) {
			f.t.Fatalf("persisted %s: got %#v want %#v", key, row[key], value)
		}
	}
}
func setup(t *testing.T, spec modulecontract.Manifest, register Register) *fixture {
	t.Helper()
	must(t, spec.Validate())
	gin.SetMode(gin.TestMode)
	db := testutil.Open(t)
	local := passwordauth.New(db, true)
	must(t, migrate.Install(context.Background(), db))
	f := &fixture{t: t, db: db, spec: spec, engine: gin.New()}
	for i := 0; i < 4; i++ {
		uid := uuid.New()
		must(t, testfixture.Account(context.Background(), db, "gva:"+uid.String()))
		jwtToken, e := testfixture.Token(context.Background(), db, "gva:"+uid.String())
		must(t, e)
		f.tokens = append(f.tokens, jwtToken)
		f.subjects = append(f.subjects, "gva:"+uid.String())
	}
	catalog := access.CoreCatalog()
	catalog.Modules = append(catalog.Modules, access.CRUDSpec(spec.Name))
	members := []testfixture.MemberInput{{Subject: f.subjects[0], Enabled: true, RoleRead: "own", RoleWrite: "own"}, {Subject: f.subjects[1], Enabled: true, RoleRead: "own", RoleWrite: "own"}, {Subject: f.subjects[2], Enabled: true, RoleRead: "tenant", RoleWrite: "none"}}
	_, err := testfixture.Bootstrap(context.Background(), db, catalog, "alpha", members, f.subjects[:3])
	must(t, err)
	_, err = testfixture.Bootstrap(context.Background(), db, catalog, "beta", []testfixture.MemberInput{{Subject: f.subjects[0], Enabled: true, RoleRead: "own", RoleWrite: "own"}}, f.subjects[:1])
	must(t, err)

	platform, e := testfixture.Bootstrap(context.Background(), db, catalog, "", nil, nil)
	must(t, e)
	must(t, testfixture.BindRole(context.Background(), db, catalog, "", f.subjects[3], platform.AdminRole, true))
	auth := identityhttp.NewAuth(identityhttp.AuthOptions{Local: local})
	group := f.engine.Group("/starter")
	group.Use(auth.Authentication(false))
	register(group, db)
	f.alice = f.create(0, "alpha")
	f.bob = f.create(1, "alpha")
	f.beta = f.create(0, "beta")
	return f
}

// Run keeps the denominator fixed. Every check gets a fresh real database and
// exercises HTTP -> opaque session -> live account -> membership -> role permissions -> generated code.
func Run(t *testing.T, spec modulecontract.Manifest, register Register) {
	for i, name := range Checks {
		t.Run(name, func(t *testing.T) {
			f := setup(t, spec, register)
			alpha := f.path("alpha", f.alice)
			switch i + 1 {
			case 1:
				f.call(-1, "GET", f.path("alpha", ""), "", 401)
				// Omitting the HTTP auth adapter must still fail in the business service.
				naked := gin.New()
				register(naked.Group("/starter"), f.db)
				f.engine = naked
				f.call(-1, "GET", f.path("alpha", ""), "", 401)
			case 2:
				f.call(-1, "POST", f.path("alpha", ""), string(spec.Acceptance.Create), 401)
			case 3:
				created := object(f.call(0, "POST", f.path("alpha", ""), string(spec.Acceptance.Create), 200))
				id, _ := created["id"].(string)
				row := object(f.call(0, "GET", f.path("alpha", id), "", 200))
				// A write response is the same representation as a later read, owner display included.
				if !reflect.DeepEqual(created, row) {
					t.Fatalf("create response differs from read: %v vs %v", created, row)
				}
				if row["ownerId"] != f.subjects[0] || row["tenantId"] != "alpha" || row["version"] != float64(1) {
					t.Fatalf("server ownership/version: %v", row)
				}
				// The owner is presented by tenant display name only, never by username.
				if owner, _ := row["owner"].(map[string]interface{}); owner == nil || owner["name"] != "Disposable fixture" || owner["former"] != false || len(owner) != 2 {
					t.Fatalf("owner display: %v", row["owner"])
				}
			case 4:
				f.fields(f.call(0, "GET", alpha, "", 200), spec.Acceptance.Create)
			case 5:
				rows := f.list(0, "alpha", "")
				if len(rows) != 1 || rows[0]["id"] != f.alice {
					t.Fatal("owner list leaked rows")
				}
			case 6:
				rows := f.list(0, "beta", "")
				if len(rows) != 1 || rows[0]["id"] != f.beta {
					t.Fatal("tenant list leaked rows")
				}
			case 7:
				f.call(0, "GET", f.path("beta", f.alice), "", 404)
			case 8:
				f.call(0, "PATCH", f.path("beta", f.alice), f.update(1), 404)
			case 9:
				f.call(0, "DELETE", f.path("beta", f.alice), `{"version":1}`, 404)
			case 10:
				f.call(0, "GET", f.path("alpha", f.bob), "", 404)
			case 11:
				f.call(0, "PATCH", f.path("alpha", f.bob), f.update(1), 404)
			case 12:
				f.call(0, "DELETE", f.path("alpha", f.bob), `{"version":1}`, 404)
			case 13:
				rows := f.list(2, "alpha", "")
				if len(rows) != 2 {
					t.Fatal("tenant reader should see both owners")
				}
				for _, r := range rows {
					if r["tenantId"] != "alpha" {
						t.Fatal("cross-tenant leak")
					}
				}
				// A revoked owner's records stay readable to the tenant reader but show as a former member.
				must(t, f.db.Exec("UPDATE starter_tenant_members SET enabled=? WHERE tenant_id=? AND account_id=?", false, "alpha", strings.TrimPrefix(f.subjects[1], "gva:")).Error)
				for _, r := range f.list(2, "alpha", "") {
					owner, _ := r["owner"].(map[string]interface{})
					if r["ownerId"] == f.subjects[1] && (owner["former"] != true || owner["name"] != "") {
						t.Fatalf("revoked owner display: %v", owner)
					}
					if r["ownerId"] == f.subjects[0] && owner["name"] != "Disposable fixture" {
						t.Fatalf("member owner display: %v", owner)
					}
				}
			case 14:
				f.call(2, "POST", f.path("alpha", ""), string(spec.Acceptance.Create), 403)
			case 15:
				f.call(2, "PATCH", alpha, f.update(1), 403)
			case 16:
				f.call(2, "DELETE", alpha, `{"version":1}`, 403)
			case 17:
				f.call(3, "GET", f.path("alpha", ""), "", 403)
				f.call(3, "POST", f.path("alpha", ""), string(spec.Acceptance.Create), 403)
			case 18:
				f.grant(0, "none", "none")
				f.call(0, "GET", alpha, "", 403)
				f.call(0, "PATCH", alpha, f.update(1), 403)
			case 19:
				for _, key := range []string{"tenantId", "ownerId", "id", "createdAt", "version"} {
					values := object(spec.Acceptance.Create)
					values[key] = "forged"
					f.call(0, "POST", f.path("alpha", ""), encoded(values), 400)
				}
			case 20:
				row := f.call(0, "PATCH", alpha, f.update(1), 200)
				f.fields(row, spec.Acceptance.Update)
				if object(row)["version"] != float64(2) {
					t.Fatal("version did not advance")
				}
				f.call(0, "PATCH", alpha, f.update(1), 409)
				f.call(0, "DELETE", alpha, `{"version":1}`, 409)
				f.call(0, "DELETE", alpha, `{"version":2}`, 200)
				f.call(0, "GET", alpha, "", 404)
			case 21:
				id := f.create(0, "alpha")
				path := f.path("alpha", id)
				f.call(0, "PATCH", path, f.update(1), 200)
				f.call(0, "DELETE", path, `{"version":2}`, 200)
				var events []starteraudit.Event
				must(t, f.db.Where("resource_id = ? AND action LIKE ?", id, spec.Name+".%").Order("action").Find(&events).Error)
				if len(events) != 3 {
					t.Fatalf("want 3 audits, got %d", len(events))
				}
				for j, action := range []string{"create", "delete", "update"} {
					e := events[j]
					if e.Action != spec.Name+"."+action || e.Actor != f.subjects[0] || e.TenantID != "alpha" {
						t.Fatalf("invalid audit: %+v", e)
					}
				}
			case 22:
				must(t, testfixture.FailAuditWrites(f.db))
				f.call(0, "POST", f.path("alpha", ""), string(spec.Acceptance.Create), 500)
				f.call(0, "PATCH", alpha, f.update(1), 500)
				f.call(0, "DELETE", alpha, `{"version":1}`, 500)
				rows := f.list(0, "alpha", "")
				if len(rows) != 1 || rows[0]["version"] != float64(1) {
					t.Fatal("audit failure changed business data")
				}
				f.fields(f.call(0, "GET", alpha, "", 200), spec.Acceptance.Create)
			case 23:
				for _, field := range spec.Fields {
					values := object(spec.Acceptance.Create)
					delete(values, field.Name)
					f.call(0, "POST", f.path("alpha", ""), encoded(values), 400)
					for _, bad := range []interface{}{nil, []interface{}{}} {
						values = object(spec.Acceptance.Create)
						values[field.Name] = bad
						f.call(0, "POST", f.path("alpha", ""), encoded(values), 400)
					}
					values = object(spec.Acceptance.Create)
					switch field.Type {
					case "string":
						values[field.Name] = ""
					case "integer":
						values[field.Name] = *field.Maximum + 1
					case "boolean":
						values[field.Name] = "true"
					}
					f.call(0, "POST", f.path("alpha", ""), encoded(values), 400)
				}
				f.call(0, "POST", f.path("alpha", ""), string(spec.Acceptance.Create)+` {}`, 400)
				first := spec.Fields[0].Name
				body := string(spec.Acceptance.Create)
				body = body[:len(body)-1] + fmt.Sprintf(",%q:null}", first)
				f.call(0, "POST", f.path("alpha", ""), body, 400)
			case 24:
				for _, q := range []string{"?limit=0", "?limit=101", "?offset=-1", "?offset=100001", "?limit=nope"} {
					f.call(0, "GET", f.path("alpha", "")+q, "", 400)
				}
			case 25:
				for j := 0; j < 3; j++ {
					f.create(1, "alpha")
					f.create(0, "alpha")
				}
				seen := map[string]bool{}
				for j := 0; j < 4; j++ {
					rows := f.list(0, "alpha", fmt.Sprintf("?limit=1&offset=%d", j))
					if len(rows) != 1 {
						t.Fatal("scope applied after pagination")
					}
					id := rows[0]["id"].(string)
					if seen[id] || rows[0]["ownerId"] != f.subjects[0] {
						t.Fatal("duplicate or unscoped page")
					}
					seen[id] = true
				}
				if len(f.list(0, "alpha", "?limit=1&offset=4")) != 0 {
					t.Fatal("pagination boundary incorrect")
				}
			case 26:
				must(t, f.db.Exec("UPDATE starter_accounts SET enabled=FALSE WHERE id=?", strings.TrimPrefix(f.subjects[0], "gva:")).Error)
				f.call(0, "GET", alpha, "", 401)
			case 27:
				must(t, f.db.Exec("UPDATE starter_accounts SET deleted_at=? WHERE id=?", time.Now(), strings.TrimPrefix(f.subjects[0], "gva:")).Error)
				f.call(0, "GET", alpha, "", 401)
			case 28:
				f.call(0, "GET", f.path("alpha", "not-a-uuid"), "", 400)
				f.call(0, "GET", f.path("bad!", ""), "", 400)
				f.call(0, "DELETE", alpha, `{"version":0}`, 400)
			default:
				t.Fatal("acceptance check missing implementation")
			}
		})
	}
}
