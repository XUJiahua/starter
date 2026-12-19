package tunnel

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
)

func TestGatewayLogoutCallbackRejectsBeforeBrokerDial(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	principal, _ := identity.FromContext(f.alice)
	module, e := NewModule(context.Background(), f.db, ModuleOptions{
		Build: testConnectionHello().Info, ConsoleURL: "https://console.example", ApplicationHosts: []string{"edge.example"},
		Capture: func(context.Context, *http.Request) (SessionReference, error) { return fixtureReference(), nil },
		Verify:  func(context.Context, SessionReference) (identity.Principal, error) { return principal, nil },
	})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := module.Close(ctx); err != nil {
			t.Error("module close failed")
		}
	})
	handler, e := module.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
	if e != nil {
		t.Fatal(e)
	}
	control := httptest.NewUnstartedServer(handler)
	control.Config.ConnContext = ConnectionContext
	control.Start()
	defer control.Close()
	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	do := func(path, cookie string) *http.Response {
		req, err := http.NewRequest("GET", control.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = "edge.example"
		if cookie != "" {
			req.AddCookie(&http.Cookie{Name: "__Host-starter_gateway", Value: cookie})
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		resp.Body.Close()
		return resp
	}
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	gatewaySecret, e := f.s.ConsumeEntry(f.alice, launchToken(t, launch), "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	state := strings.Repeat("A", 43)
	expires := time.Now().UTC().Add(2 * time.Minute)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state, expires); e != nil {
		t.Fatal(e)
	}
	// Invalid/duplicate/extra query is closed at the gateway before any cookie,
	// pending, device or broker handling.
	for _, path := range []string{
		"/api/starter/auth/logout/callback",
		"/api/starter/auth/logout/callback?state=" + state + "&other=1",
		"/api/starter/auth/logout/callback?state=" + state + "&state=" + state,
		"/api/starter/auth/logout/callback?state=short",
	} {
		resp := do(path, gatewaySecret)
		if resp.StatusCode != 400 || resp.Header.Get("X-Starter-Tunnel-Error") != "" {
			t.Fatalf("invalid callback query was not rejected before routing: %s %d %v", path, resp.StatusCode, resp.Header)
		}
	}
	// Missing gateway cookie is rejected at the cookie stage, not anonymously.
	resp := do("/api/starter/auth/logout/callback?state="+state, "")
	if resp.StatusCode != 401 || resp.Header.Get("X-Starter-Tunnel-Stage") != "gateway_cookie" || resp.Header.Get("X-Starter-Tunnel-Error") != "gateway_gateway_authentication" {
		t.Fatalf("missing gateway cookie was not rejected pre-dial: %d %v", resp.StatusCode, resp.Header)
	}
	// Missing pending context with a real gateway cookie is rejected during
	// initial authorization with gateway authentication, before approved
	// device/broker checks (which would classify as agent_unavailable).
	resp = do("/api/starter/auth/logout/callback?state="+strings.Repeat("B", 43), gatewaySecret)
	if resp.StatusCode != 401 || resp.Header.Get("X-Starter-Tunnel-Stage") != "initial_authorization" || resp.Header.Get("X-Starter-Tunnel-Error") != "gateway_gateway_authentication" {
		t.Fatalf("missing pending context reached device/dial stage: %d %v", resp.StatusCode, resp.Header)
	}
	// Valid pending without an approved agent proceeds past pending validation
	// and is refused at the device/connection stage; still no broker dial.
	resp = do("/api/starter/auth/logout/callback?state="+state, gatewaySecret)
	if resp.StatusCode != 401 && resp.StatusCode != 503 {
		t.Fatalf("no-agent callback status: %d", resp.StatusCode)
	}
	if resp.Header.Get("X-Starter-Tunnel-Stage") != "initial_authorization" || resp.Header.Get("X-Starter-Tunnel-Error") == "gateway_gateway_authentication" {
		t.Fatalf("valid pending did not reach device binding check: %d %v", resp.StatusCode, resp.Header)
	}
	// Already-consumed pending is rejected before device/dial.
	if e = f.s.ConsumeGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state, strings.Repeat("a", 64)); e != nil {
		t.Fatal(e)
	}
	resp = do("/api/starter/auth/logout/callback?state="+state, gatewaySecret)
	if resp.StatusCode != 401 || resp.Header.Get("X-Starter-Tunnel-Stage") != "initial_authorization" || resp.Header.Get("X-Starter-Tunnel-Error") != "gateway_gateway_authentication" {
		t.Fatalf("replayed pending reached device/dial stage: %d %v", resp.StatusCode, resp.Header)
	}
	// Expired pending is rejected before device/dial.
	state2 := strings.Repeat("C", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state2, expires); e != nil {
		t.Fatal(e)
	}
	if e = f.db.Model(&gatewayLogoutPending{}).Where("state_hash=?", logoutStateHash(state2)).Updates(map[string]any{"created_at": time.Now().UTC().Add(-10 * time.Minute), "expires_at": time.Now().UTC().Add(-time.Minute)}).Error; e != nil {
		t.Fatal(e)
	}
	resp = do("/api/starter/auth/logout/callback?state="+state2, gatewaySecret)
	if resp.StatusCode != 401 || resp.Header.Get("X-Starter-Tunnel-Stage") != "initial_authorization" || resp.Header.Get("X-Starter-Tunnel-Error") != "gateway_gateway_authentication" {
		t.Fatalf("expired pending reached device/dial stage: %d %v", resp.StatusCode, resp.Header)
	}
}

func TestGatewayObserverRecordsOnlyTrustedUnifiedLogoutResponse(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	gatewaySecret, e := f.s.ConsumeEntry(f.alice, launchToken(t, launch), "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	module := &Module{service: f.s}
	state := strings.Repeat("A", 43)
	body := []byte(`{"code":0,"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + state + `","expiresAt":"` + time.Now().UTC().Add(2*time.Minute).Format(time.RFC3339Nano) + `"}}`)
	observe := module.observeUnifiedLogoutResponse(context.Background(), gatewaySecret, "edge.example", app)
	response := &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(body))}
	if e = observe(response); e != nil {
		t.Fatal(e)
	}
	restored, e := io.ReadAll(response.Body)
	if e != nil || !bytes.Equal(restored, body) {
		t.Fatal("observer did not preserve upstream response body")
	}
	if got, e := f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state, ""); e != nil || got.ID != app.ID {
		t.Fatalf("observer did not record pending: %+v %v", got, e)
	}
	// A response pointing at a different host/path must not create pending.
	badState := strings.Repeat("D", 43)
	badBody := []byte(`{"code":0,"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fother.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + badState + `","expiresAt":"` + time.Now().UTC().Add(2*time.Minute).Format(time.RFC3339Nano) + `"}}`)
	badResponse := &http.Response{StatusCode: 200, Body: io.NopCloser(bytes.NewReader(badBody))}
	if e = module.observeUnifiedLogoutResponse(context.Background(), gatewaySecret, "edge.example", app)(badResponse); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", badState, ""); e == nil {
		t.Fatal("observer recorded cross-host redirect")
	}
	// Non-200 initiation response must not create pending.
	nonOKState := strings.Repeat("E", 43)
	nonOK := []byte(`{"code":0,"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + nonOKState + `","expiresAt":"` + time.Now().UTC().Add(2*time.Minute).Format(time.RFC3339Nano) + `"}}`)
	nonOKResponse := &http.Response{StatusCode: 409, Body: io.NopCloser(bytes.NewReader(nonOK))}
	if e = module.observeUnifiedLogoutResponse(context.Background(), gatewaySecret, "edge.example", app)(nonOKResponse); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", nonOKState, ""); e == nil {
		t.Fatal("observer recorded non-200 initiation")
	}
}
