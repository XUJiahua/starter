package runtime

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/config"
	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

func TestIdentityRuntimeOnlineGovernanceAndBusinessBoundary(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := testutil.Open(t)
	mustAdmin(t, migrate.Install(context.Background(), db))
	admin := identityadmin.New(db, access.CoreCatalog(), "local", true)
	_, e := admin.Init(context.Background(), identityadmin.AccountInput{Username: "platform", DisplayName: "平台", TemporaryPassword: "fixture-password-123!", Reason: "disposable runtime"})
	mustAdmin(t, e)
	local := passwordauth.New(db, true)
	login := func(username, temporary string) (string, string) {
		t.Helper()
		result, e := local.Login(context.Background(), username, temporary)
		mustAdmin(t, e)
		restricted := result.Token
		ctx, _, e := local.Authenticate(context.Background(), restricted, true)
		mustAdmin(t, e)
		mustAdmin(t, local.ChangePassword(ctx, temporary, "changed-password-456!"))
		result, e = local.Login(context.Background(), username, "changed-password-456!")
		mustAdmin(t, e)
		return result.Token, restricted
	}
	platform, _ := login("platform", "fixture-password-123!")
	cfg := config.Server{System: config.System{RouterPrefix: "/api", DbType: "sqlite", DisableAutoMigrate: true}, Starter: config.Starter{Environment: "development", Projects: true, Customers: true}}
	engine, e := New(db, cfg, zap.NewNop())
	mustAdmin(t, e)
	call := func(method, path, token, body string, status int, cookie bool) map[string]json.RawMessage {
		t.Helper()
		r := httptest.NewRequest(method, "/api/starter"+path, strings.NewReader(body))
		r.Header.Set("x-token", token)
		r.Header.Set("Content-Type", "application/json")
		if cookie {
			r.AddCookie(&http.Cookie{Name: "starter_oidc", Value: "invalid"})
		}
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		if w.Code != status {
			t.Fatalf("%s %s: got %d, want %d: %s", method, path, w.Code, status, w.Body.String())
		}
		var out map[string]json.RawMessage
		mustAdmin(t, json.Unmarshal(w.Body.Bytes(), &out))
		return out
	}
	// Administrators cannot choose temporary passwords or tenant IDs.
	call("POST", "/platform/accounts", platform, `{"username":"owner","displayName":"所有者","email":"owner@fixture.test","temporaryPassword":"fixture-password-123!","reason":"开户"}`, 400, false)
	created := call("POST", "/platform/accounts", platform, `{"username":"owner","displayName":"所有者","email":"owner@fixture.test","reason":"开户"}`, 200, false)
	var account identityadmin.CreatedAccount
	mustAdmin(t, json.Unmarshal(created["data"], &account))
	if len(account.TemporaryPassword) < 20 || strings.Contains(string(created["data"]), "fixture-password") {
		t.Fatal("temporary password not generated once")
	}
	call("POST", "/platform/tenants", platform, `{"id":"readable-slug","displayName":"星河工作室","initialOwnerAccountId":"`+account.ID+`","reason":"开租户"}`, 400, false)
	body, _ := json.Marshal(identityadmin.TenantInput{DisplayName: "星河工作室", InitialOwnerAccountID: account.ID, Reason: "开租户"})
	tenantData := call("POST", "/platform/tenants", platform, string(body), 200, false)
	var tenant identitystore.Tenant
	mustAdmin(t, json.Unmarshal(tenantData["data"], &tenant))
	if tenant.ID != "xing-he-gong-zuo-shi" {
		t.Fatalf("tenant slug %q", tenant.ID)
	}
	again := call("POST", "/platform/tenants", platform, string(body), 200, false)
	var second identitystore.Tenant
	mustAdmin(t, json.Unmarshal(again["data"], &second))
	if !strings.HasPrefix(second.ID, "xing-he-gong-zuo-shi-") || len(second.ID) != len(tenant.ID)+7 {
		t.Fatalf("conflict suffix %q", second.ID)
	}
	call("GET", "/tenants/xing-he-gong-zuo-shi/projects", platform, "", 403, false)
	owner, restricted := login("owner", account.TemporaryPassword)
	call("GET", "/capabilities", restricted, "", 401, false)
	call("GET", "/capabilities", owner, "", 401, true)
	call("GET", "/platform/accounts", owner, "", 403, false)
	project := call("POST", "/tenants/xing-he-gong-zuo-shi/projects", owner, `{"title":"在线项目"}`, 200, false)
	var row struct {
		ID    string `json:"id"`
		Owner struct {
			Name string `json:"name"`
		} `json:"owner"`
	}
	mustAdmin(t, json.Unmarshal(project["data"], &row))
	if row.Owner.Name != "所有者" {
		t.Fatal("owner write response lost display")
	}
	read := call("GET", "/tenants/xing-he-gong-zuo-shi/projects/"+row.ID, owner, "", 200, false)
	if string(project["data"]) != string(read["data"]) {
		t.Fatalf("persisted write representation differs from read")
	}
	call("POST", "/tenants/xing-he-gong-zuo-shi/projects", owner, `{"title":"forged","ownerId":"foreign"}`, 400, false)
	result := call("GET", "/tenants/xing-he-gong-zuo-shi/account-search?q=owner", owner, "", 200, false)
	var directory []map[string]any
	mustAdmin(t, json.Unmarshal(result["data"], &directory))
	if len(directory) != 1 || len(directory[0]) != 5 || directory[0]["emailUnverified"] != false {
		t.Fatal("directory projection drift")
	}
	for _, key := range []string{"accountId", "displayName", "email", "inTenant", "emailUnverified"} {
		if _, ok := directory[0][key]; !ok {
			t.Fatal("missing minimal directory field", key)
		}
	}
	call("PATCH", "/platform/tenants/xing-he-gong-zuo-shi", platform, `{"id":"changed","displayName":"新名","version":1,"reason":"尝试改ID"}`, 400, false)
	call("GET", "/capabilities", "legacy.jwt.token", "", 401, false)
	// Operations is off in this configuration; HTTP audit events still correlate.
	var missing, total int64
	mustAdmin(t, db.Table("starter_identity_audit_events").Where("action IN ?", []string{"account.create", "tenant.create"}).Count(&total).Error)
	mustAdmin(t, db.Table("starter_identity_audit_events").Where("action IN ? AND (request_id='' OR trace_id='' OR span_id='')", []string{"account.create", "tenant.create"}).Count(&missing).Error)
	if total != 3 || missing != 0 {
		t.Fatalf("audit correlation without Operations: %d of %d missing", missing, total)
	}
}
