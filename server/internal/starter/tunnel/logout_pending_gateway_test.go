package tunnel

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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
	issued := time.Now().UTC()
	expires := issued.Add(2 * time.Minute)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state, issued, expires); e != nil {
		t.Fatal(e)
	}
	// Invalid/duplicate/extra query is closed at the gateway before any cookie,
	// pending, device or broker handling.
	for _, path := range []string{
		"/api/starter/auth/logout/callback",
		"/api/starter/auth/logout/callback?state=" + state + "&other=1",
		"/api/starter/auth/logout/callback?state=" + state + "&state=" + state,
		"/api/starter/auth/logout/callback?state=short",
		"/api/starter/auth/logout/callback?state=%zz",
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
	issued2 := issued.Add(time.Second)
	expires2 := issued2.Add(2 * time.Minute)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state2, issued2, expires2); e != nil {
		t.Fatal(e)
	}
	if e = f.db.Model(&gatewayLogoutPending{}).Where("state_hash=?", logoutStateHash(state2)).Updates(map[string]any{"created_at": time.Now().UTC().Add(-10 * time.Minute), "issued_at": time.Now().UTC().Add(-9 * time.Minute), "expires_at": time.Now().UTC().Add(-time.Minute)}).Error; e != nil {
		t.Fatal(e)
	}
	resp = do("/api/starter/auth/logout/callback?state="+state2, gatewaySecret)
	if resp.StatusCode != 401 || resp.Header.Get("X-Starter-Tunnel-Stage") != "initial_authorization" || resp.Header.Get("X-Starter-Tunnel-Error") != "gateway_gateway_authentication" {
		t.Fatalf("expired pending reached device/dial stage: %d %v", resp.StatusCode, resp.Header)
	}
	// Time crosses pending expiry while the callback waits for the namespace
	// lock: gateway must reject at initial_authorization (before approved device
	// and broker dial), not consume or forward to the app.
	base := time.Now().UTC()
	var clockMu sync.Mutex
	current := base
	gatewayLogoutClock = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return current
	}
	defer func() {
		gatewayLogoutClock = func() time.Time { return time.Now().UTC() }
		gatewayLogoutBeforeLockTestHook = nil
	}()
	state3 := strings.Repeat("D", 43)
	if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state3, base, base.Add(2*time.Minute)); e != nil {
		t.Fatal(e)
	}
	entered := make(chan struct{})
	releaseLock := make(chan struct{})
	gatewayLogoutBeforeLockTestHook = func(context.Context) {
		close(entered)
		<-releaseLock
	}
	type reply struct {
		resp *http.Response
		err  error
	}
	replies := make(chan reply, 1)
	go func() {
		req, _ := http.NewRequest("GET", control.URL+"/api/starter/auth/logout/callback?state="+state3, nil)
		req.Host = "edge.example"
		req.AddCookie(&http.Cookie{Name: "__Host-starter_gateway", Value: gatewaySecret})
		response, err := client.Do(req)
		if err == nil {
			_, _ = io.Copy(io.Discard, response.Body)
			response.Body.Close()
		}
		replies <- reply{response, err}
	}()
	<-entered
	clockMu.Lock()
	current = base.Add(3 * time.Minute)
	clockMu.Unlock()
	close(releaseLock)
	gatewayLogoutBeforeLockTestHook = nil
	result := <-replies
	if result.err != nil {
		t.Fatal(result.err)
	}
	if result.resp.StatusCode != 401 || result.resp.Header.Get("X-Starter-Tunnel-Stage") != "initial_authorization" || result.resp.Header.Get("X-Starter-Tunnel-Error") != "gateway_gateway_authentication" {
		t.Fatalf("lock-wait expired pending reached device/dial stage: %d %v", result.resp.StatusCode, result.resp.Header)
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
	body := []byte(`{"code":0,"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + state + `","issuedAt":"` + time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano) + `","expiresAt":"` + time.Now().UTC().Add(2*time.Minute).Format(time.RFC3339Nano) + `"}}`)
	observe := module.observeUnifiedLogoutResponse(context.Background(), gatewaySecret, "edge.example", app)
	response := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body))}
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
	badBody := []byte(`{"code":0,"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fother.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + badState + `","issuedAt":"` + time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano) + `","expiresAt":"` + time.Now().UTC().Add(2*time.Minute).Format(time.RFC3339Nano) + `"}}`)
	badResponse := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(badBody))}
	if e = module.observeUnifiedLogoutResponse(context.Background(), gatewaySecret, "edge.example", app)(badResponse); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", badState, ""); e == nil {
		t.Fatal("observer recorded cross-host redirect")
	}
	// Non-200 initiation response must not create pending.
	nonOKState := strings.Repeat("E", 43)
	nonOK := []byte(`{"code":0,"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + nonOKState + `","issuedAt":"` + time.Now().UTC().Add(-time.Second).Format(time.RFC3339Nano) + `","expiresAt":"` + time.Now().UTC().Add(2*time.Minute).Format(time.RFC3339Nano) + `"}}`)
	nonOKResponse := &http.Response{StatusCode: 409, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(nonOK))}
	if e = module.observeUnifiedLogoutResponse(context.Background(), gatewaySecret, "edge.example", app)(nonOKResponse); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", nonOKState, ""); e == nil {
		t.Fatal("observer recorded non-200 initiation")
	}
}

type observerTestBody struct {
	mu       sync.Mutex
	data     []byte
	offset   int
	failErr  error
	block    chan struct{}
	started  chan struct{}
	closed   int
	closedCh chan struct{}
}

func (b *observerTestBody) Read(p []byte) (int, error) {
	b.mu.Lock()
	if b.block != nil && b.offset >= len(b.data) {
		if b.started != nil {
			select {
			case <-b.started:
			default:
				close(b.started)
			}
		}
		b.mu.Unlock()
		<-b.block
		b.mu.Lock()
	}
	start := b.offset
	if start >= len(b.data) {
		err := b.failErr
		b.mu.Unlock()
		if err != nil {
			return 0, err
		}
		return 0, io.EOF
	}
	end := start + len(p)
	if end > len(b.data) {
		end = len(b.data)
	}
	n := copy(p, b.data[start:end])
	b.offset = end
	var err error
	if b.offset == len(b.data) && b.failErr != nil {
		err = b.failErr
	}
	b.mu.Unlock()
	return n, err
}

func (b *observerTestBody) Close() error {
	b.mu.Lock()
	b.closed++
	if b.closed == 1 && b.closedCh != nil {
		close(b.closedCh)
	}
	b.mu.Unlock()
	return nil
}

func TestGatewayObserverPreservesBodyBoundsErrorsAndCancellation(t *testing.T) {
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
	now := time.Now().UTC()
	issued := now.Add(-time.Second).Format(time.RFC3339Nano)
	expires := now.Add(2 * time.Minute).Format(time.RFC3339Nano)
	state := strings.Repeat("A", 43)
	valid := []byte(`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + state + `","issuedAt":"` + issued + `","expiresAt":"` + expires + `"}}`)
	consume := func(body *observerTestBody, header string, ctx context.Context) ([]byte, error, *http.Response) {
		resp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {header}}, Body: body}
		err := module.observeUnifiedLogoutResponse(ctx, gatewaySecret, "edge.example", app)(resp)
		raw, _ := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		return raw, err, resp
	}
	// Wrong content type is passed through untouched without reading/recording.
	wrong := &observerTestBody{data: valid}
	raw, err, _ := consume(wrong, "text/plain", context.Background())
	if err != nil || !bytes.Equal(raw, valid) || wrong.closed != 1 {
		t.Fatalf("wrong content type altered body/close: err=%v equal=%v closed=%d", err, bytes.Equal(raw, valid), wrong.closed)
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", state, ""); e == nil {
		t.Fatal("wrong content type recorded pending")
	}
	// Bad JSON preserves bytes and original close semantics (not closed early).
	badJSON := &observerTestBody{data: []byte("not-json")}
	raw, err, _ = consume(badJSON, "application/json; charset=utf-8", context.Background())
	if err != nil || string(raw) != "not-json" || badJSON.closed != 1 {
		t.Fatalf("bad JSON changed body/close: %v %q %d", err, raw, badJSON.closed)
	}
	// Malformed URL query is rejected (ParseQuery error not ignored) and passes through.
	badQuery := &observerTestBody{data: []byte(`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=%zz","issuedAt":"` + issued + `","expiresAt":"` + expires + `"}}`)}
	raw, err, _ = consume(badQuery, "application/json", context.Background())
	if err != nil || len(raw) == 0 || badQuery.closed != 1 {
		t.Fatalf("malformed query failed response contract: %v %d", err, badQuery.closed)
	}
	// Overflow >16KiB passes through all bytes unchanged and records no pending.
	// It is not JSON, so parsing is skipped but the bounded read/overflow path is used.
	overflowData := append(make([]byte, 0, gatewayLogoutResponseLimit+100), bytes.Repeat([]byte("x"), gatewayLogoutResponseLimit+100)...)
	overflow := &observerTestBody{data: overflowData}
	raw, err, _ = consume(overflow, "application/json", context.Background())
	if err != nil || !bytes.Equal(raw, overflowData) || overflow.closed != 1 {
		t.Fatalf("overflow altered bytes/close: err=%v equal=%v closed=%d", err, bytes.Equal(raw, overflowData), overflow.closed)
	}
	// Read interruption returns error and closes the original body.
	interrupted := &observerTestBody{data: valid, failErr: errors.New("upstream read interrupted")}
	raw, err, _ = consume(interrupted, "application/json", context.Background())
	if !errors.Is(err, interrupted.failErr) || interrupted.closed != 1 {
		t.Fatalf("read interruption not propagated/closed: %v closed=%d", err, interrupted.closed)
	}
	// Blocking/slow upstream respects context cancellation and close releases it.
	block := make(chan struct{})
	started := make(chan struct{})
	slow := &observerTestBody{data: nil, block: block, started: started, closedCh: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	slowResp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: slow}
	done := make(chan error, 1)
	go func() { done <- module.observeUnifiedLogoutResponse(ctx, gatewaySecret, "edge.example", app)(slowResp) }()
	<-started
	cancel()
	select {
	case err = <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("slow body cancellation error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("slow body ignored context cancellation")
	}
	select {
	case <-slow.closedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("slow body was not closed on cancellation")
	}
	close(block)
	// Finite read timeout also returns, closes, and releases the request path.
	block2 := make(chan struct{})
	started2 := make(chan struct{})
	timeoutBody := &observerTestBody{data: nil, block: block2, started: started2, closedCh: make(chan struct{})}
	oldTimeout := gatewayLogoutResponseReadTimeout
	gatewayLogoutResponseReadTimeout = 20 * time.Millisecond
	defer func() { gatewayLogoutResponseReadTimeout = oldTimeout }()
	timeoutResp := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: timeoutBody}
	done = make(chan error, 1)
	go func() {
		done <- module.observeUnifiedLogoutResponse(context.Background(), gatewaySecret, "edge.example", app)(timeoutResp)
	}()
	<-started2
	select {
	case err = <-done:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("slow body timeout error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("slow body ignored bounded read timeout")
	}
	select {
	case <-timeoutBody.closedCh:
	case <-time.After(2 * time.Second):
		t.Fatal("slow body was not closed on timeout")
	}
	close(block2)
}
