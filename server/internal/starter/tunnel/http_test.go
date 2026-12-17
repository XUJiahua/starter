package tunnel

import (
	"context"
	"encoding/json"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/routecontract"
	"github.com/gin-gonic/gin"
	"github.com/google/uuid"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestManagementHTTPRejectsHintsAnonymousAndMachineSecrets(t *testing.T) {
	f := setupService(t)
	routes := Routes(f.s, HTTPOptions{})
	if e := routecontract.Validate(routes); e != nil {
		t.Fatal(e)
	}
	engine := gin.New()
	routecontract.Register(engine.Group("/api/starter"), routes)
	request := httptest.NewRequest("POST", "/api/starter/tenants/alpha/tunnel/sites", strings.NewReader(`{"title":"Site","enabled":true}`))
	response := httptest.NewRecorder()
	engine.ServeHTTP(response, request)
	if response.Code != 401 {
		t.Fatal("anonymous management accepted")
	}
	authenticated := gin.New()
	authenticated.Use(func(c *gin.Context) { c.Request = c.Request.WithContext(f.alice); c.Next() })
	routecontract.Register(authenticated.Group("/api/starter"), routes)
	for _, body := range []string{`{"title":"Site","enabled":true,"tenantId":"beta"}`, `{"title":"Site","enabled":true,"ownerId":"forged"}`, `{"title":"Site","title":"duplicate"}`, `{"title":"Site"} {}`} {
		r := httptest.NewRequest("POST", "/api/starter/tenants/alpha/tunnel/sites", strings.NewReader(body))
		w := httptest.NewRecorder()
		authenticated.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Fatal("forged/ambiguous DTO accepted")
		}
	}
	machine := httptest.NewRequest(http.MethodGet, "/api/starter/tenants/alpha/tunnel/sites", nil)
	machine.Header.Set("Authorization", "Bearer fake-machine-secret")
	machine.Header.Set("X-Principal", "gva:forged")
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, machine)
	if w.Code != 401 {
		t.Fatal("machine hints entered management")
	}
	_, e := f.s.ListSites(context.Background(), "alpha", 10, 0)
	if e == nil {
		t.Fatal("missing authenticated route widened service")
	}
}

func TestOnboardingHTTPRejectsIdentityHintsAndUnpermittedWrites(t *testing.T) {
	f := setupService(t)
	input := setupInput(registerEntries(t, f))
	routes := Routes(f.s, HTTPOptions{})
	engine := gin.New()
	routecontract.Register(engine.Group("/api/starter"), routes)
	path := "/api/starter/tenants/alpha/tunnel/setups"
	request := func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("Authorization", "Bearer forged-machine")
		r.Header.Set("X-Principal", "gva:forged")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	raw, _ := json.Marshal(input)
	if request(context.Background(), "POST", path, string(raw)).Code != 401 || request(context.Background(), "GET", path, "").Code != 401 {
		t.Fatal("identity hints admitted setup management")
	}
	for _, extra := range []string{`"ownerId":"forged"`, `"tenantId":"beta"`, `"publicHost":"forged.example"`, `"requestId":"` + input.RequestID + `"`} {
		body := strings.TrimSuffix(string(raw), "}") + "," + extra + "}"
		if request(f.alice, "POST", path, body).Code != 400 {
			t.Fatal("forged or duplicate setup DTO admitted")
		}
	}
	if request(f.alice, "POST", path, string(raw)).Code != 200 {
		t.Fatal("legitimate setup refused")
	}
	saved, e := f.s.GetSetup(f.alice, "alpha", input.RequestID, true)
	if e != nil {
		t.Fatal(e)
	}
	f.removePermission(t, "tunnel.applications.create")
	input.RequestID = uuid.NewString()
	raw, _ = json.Marshal(input)
	if request(f.alice, "POST", path, string(raw)).Code != 403 {
		t.Fatal("direct create bypassed permission")
	}
	f.removePermission(t, "tunnel.applications.update")
	raw, _ = json.Marshal(SetupEdit{Title: "forbidden", TargetURL: "http://wrong.example:8080", Version: 1, ApplicationVersion: 1})
	if request(f.alice, "PATCH", path+"/"+saved.Setup.ID, string(raw)).Code != 403 {
		t.Fatal("direct edit bypassed permission")
	}
	var count int64
	if e = f.db.Model(&Setup{}).Count(&count).Error; e != nil || count != 1 {
		t.Fatal("rejected HTTP created a partial setup", e)
	}
}
