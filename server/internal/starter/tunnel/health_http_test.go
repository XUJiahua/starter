package tunnel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/routecontract"
	"github.com/gin-gonic/gin"
)

func TestHealthHTTPActualWSSJourneyStrictDTOAndIndependentKeys(t *testing.T) {
	var calls atomic.Int32
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" {
			calls.Add(1)
		}
		w.WriteHeader(204)
	})
	a.start(t)
	approved, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if err != nil || approved.State != "admitted" {
		t.Fatal("real WSS admission failed", err)
	}
	engine := gin.New()
	routecontract.Register(engine.Group("/api/starter"), a.m.ManagementRoutes())
	base := "/api/starter/tenants/alpha/tunnel/applications/" + a.app.ID
	request := func(ctx context.Context, method, path, body string) *httptest.ResponseRecorder {
		t.Helper()
		r := httptest.NewRequest(method, path, strings.NewReader(body)).WithContext(ctx)
		r.Header.Set("X-Principal", "forged")
		r.Header.Set("Authorization", "Bearer fake-machine")
		w := httptest.NewRecorder()
		engine.ServeHTTP(w, r)
		return w
	}
	config := fmt.Sprintf(`{"enabled":true,"method":"GET","path":"/ready","applicationVersion":%d,"version":0}`, a.app.Version)
	for _, extra := range []string{`,"ownerId":"forged"}`, `,"tenantId":"beta"}`, `,"method":"HEAD"}`, `} {}`} {
		if w := request(a.f.alice, "PATCH", base+"/health-profile", strings.TrimSuffix(config, "}")+extra); w.Code != 400 {
			t.Fatal("ambiguous or forged health DTO admitted")
		}
	}
	if w := request(context.Background(), "PATCH", base+"/health-profile", config); w.Code != 401 {
		t.Fatal("identity hints authorized health configuration")
	}
	if w := request(a.f.bob, "PATCH", base+"/health-profile", config); w.Code != 404 {
		t.Fatal("same-tenant foreign owner configured health")
	}
	if w := request(a.f.alice, "PATCH", strings.Replace(base, "/alpha/", "/beta/", 1)+"/health-profile", config); w.Code != 404 {
		t.Fatal("foreign tenant configured health")
	}
	w := request(a.f.alice, "PATCH", base+"/health-profile", config)
	if w.Code != 200 {
		t.Fatal("explicit health config failed")
	}
	var profileResponse struct {
		Data HealthProfile `json:"data"`
	}
	if json.Unmarshal(w.Body.Bytes(), &profileResponse) != nil {
		t.Fatal("health profile response invalid")
	}
	p := profileResponse.Data
	check := fmt.Sprintf(`{"profileVersion":%d,"routingRevision":%d}`, p.Version, a.app.RoutingRevision)
	if w = request(context.Background(), "POST", base+"/health-check", check); w.Code != 401 {
		t.Fatal("anonymous health check accepted")
	}
	if w = request(a.f.alice, "POST", base+"/health-check", strings.TrimSuffix(check, "}")+`,"targetURL":"http://other.invalid"}`); w.Code != 400 {
		t.Fatal("request URL selected health target")
	}
	for _, key := range []string{"tunnel.agents.credential", "tunnel.agents.verify", "tunnel.applications.probe", "tunnel.applications.connect", "tunnel.applications.diagnostics"} {
		a.f.removePermission(t, key)
	}
	w = request(a.f.alice, "POST", base+"/health-check", check)
	var resultResponse struct {
		Data HealthCheckResult `json:"data"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &resultResponse) != nil || resultResponse.Data.Healthy == nil || !*resultResponse.Data.Healthy || !resultResponse.Data.HistoryStored || calls.Load() != 1 {
		t.Fatal("health check inferred old credential/probe/connect permissions or failed real target")
	}
	w = request(a.f.alice, "GET", base+"/health-history?window=1h", "")
	var history struct {
		Data []HealthSample `json:"data"`
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &history) != nil || len(history.Data) != 1 {
		t.Fatal("actual profile observation missing in HTTP history")
	}
	changed := fmt.Sprintf(`{"enabled":true,"method":"HEAD","path":"/other","expectedStatus":204,"applicationVersion":%d,"version":%d}`, a.app.Version, p.Version)
	if w = request(a.f.alice, "PATCH", base+"/health-profile", changed); w.Code != 200 {
		t.Fatal("versioned profile edit failed")
	}
	if w = request(a.f.alice, "POST", base+"/health-check", check); w.Code != 409 || calls.Load() != 1 {
		t.Fatal("old profile issued another target request")
	}
	a.f.removePermission(t, "tunnel.applications.health.configure")
	if w = request(a.f.alice, "PATCH", base+"/health-profile", changed); w.Code != 403 {
		t.Fatal("read/history inferred configure permission")
	}
	a.f.removePermission(t, "tunnel.applications.health.history")
	if w = request(a.f.alice, "GET", base+"/health-history", ""); w.Code != 403 {
		t.Fatal("read/check inferred history permission")
	}
	a.f.removePermission(t, "tunnel.applications.health.check")
	if w = request(a.f.alice, "POST", base+"/health-check", check); w.Code != 403 || calls.Load() != 1 {
		t.Fatal("ordinary read inferred check permission")
	}
	if w = request(a.f.alice, "GET", base+"/health-profile", ""); w.Code != 200 {
		t.Fatal("ordinary app read unexpectedly required health mutation rights")
	}
}
