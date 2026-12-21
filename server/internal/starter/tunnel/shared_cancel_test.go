package tunnel

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"gorm.io/gorm"
)

func cancellationRequest(res *http.Response, app Application) *http.Request {
	r := sharedBrowserRequest(res, app.PublicHost, res.Header.Get("Location"))
	r.Method = "POST"
	r.URL.Path = pageCancelPath
	r.Header.Set("Origin", "https://"+app.PublicHost)
	return r
}
func cancellationModule(m *Module) {
	m.streams = make(chan struct{}, 16)
	m.pending = make(chan struct{}, pendingRequestLimit)
}
func TestSharedCancelAcknowledgementAndOtherPage(t *testing.T) {
	f, m, app := sharedFixture(t)
	cancellationModule(m)
	ref := fixtureReference()
	first, a := enterSharedPage(t, f, m, app, ref)
	second, b := enterSharedPage(t, f, m, app, ref)
	a.jar = map[string]http.Cookie{"issues_flow": {Value: "pending"}}
	w := httptest.NewRecorder()
	m.cancelSharedPage(t.Context(), w, cancellationRequest(first, app))
	if w.Code != 200 {
		t.Fatalf("cancel: %d", w.Code)
	}
	if !strings.Contains(w.Body.String(), "已取消登录") {
		t.Fatal("missing acknowledged UI")
	}
	var sessions, audits int64
	if e := f.db.Model(&gatewaySession{}).Where("token_hash=?", a.sessionHash).Count(&sessions).Error; e != nil || sessions != 0 {
		t.Fatal("grant remains", e)
	}
	if e := f.db.Model(&audit.Event{}).Where("action=? AND resource_id=?", "tunnel.pages.cancel", a.id).Count(&audits).Error; e != nil || audits != 1 {
		t.Fatal("missing unique audit", e)
	}
	cookies := w.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != pageCookiePrefix+a.id || cookies[0].MaxAge != -1 {
		t.Fatal("wrong cookie clear")
	}
	for _, p := range []*pageContext{a} {
		if m.pages.activeLocked(p) || p.jar != nil {
			t.Fatal("cancelled page active")
		}
	}
	own := sharedBrowserRequest(second, app.PublicHost, second.Header.Get("Location"))
	group, _ := gatewayCookie(own)
	if p, _, err := m.pages.resolve(own, group); err != nil || p != b {
		t.Fatal("other page changed", err)
	}
	repeated := httptest.NewRecorder()
	m.cancelSharedPage(t.Context(), repeated, cancellationRequest(first, app))
	if repeated.Code != 410 {
		t.Fatal("unknown context claimed successful cleanup")
	}
	var after int64
	f.db.Model(&audit.Event{}).Where("action=?", "tunnel.pages.cancel").Count(&after)
	if after != audits || m.SharedDialCount() != 0 {
		t.Fatal("repeat audited or dialed")
	}
}
func TestSharedCancelAuditFailureDeniesUntilExplicitRetry(t *testing.T) {
	f, m, app := sharedFixture(t)
	cancellationModule(m)
	res, p := enterSharedPage(t, f, m, app, fixtureReference())
	p.jar = map[string]http.Cookie{"issues_flow": {Value: "pending"}}
	const hook = "shared-cancel-audit-fault"
	if e := f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == (audit.Event{}).TableName() {
			tx.AddError(errors.New("synthetic audit failure"))
		}
	}); e != nil {
		t.Fatal(e)
	}
	w := httptest.NewRecorder()
	m.cancelSharedPage(t.Context(), w, cancellationRequest(res, app))
	if w.Header().Get("Referrer-Policy") != "same-origin" || w.Code != 503 || len(w.Result().Cookies()) != 0 || !p.cancelling || p.jar != nil || m.pages.pages[p.id] != p {
		t.Fatal("failure falsely acknowledged or lost retry proof")
	}
	var n int64
	if e := f.db.Model(&gatewaySession{}).Where("token_hash=?", p.sessionHash).Count(&n).Error; e != nil || n != 1 {
		t.Fatal("delete did not roll back", e)
	}
	r := sharedBrowserRequest(res, app.PublicHost, res.Header.Get("Location"))
	group, _ := gatewayCookie(r)
	if _, _, e := m.pages.resolve(r, group); e == nil {
		t.Fatal("failed cleanup revived page")
	}
	proxy := sharedProxy{store: &m.pages, page: p, db: f.db, build: strings.Repeat("a", 64)}
	late := &http.Response{StatusCode: 200, Header: http.Header{"X-Issues-Build": {proxy.build}, "X-Issues-Tenant": {app.TenantID}, "X-Issues-Authentication": {"local"}}, Request: r}
	if e := proxy.receive(late); e == nil || p.jar != nil {
		t.Fatal("late response revived cancelled jar")
	}
	if e := f.db.Callback().Create().Remove(hook); e != nil {
		t.Fatal(e)
	}
	retry := httptest.NewRecorder()
	m.cancelSharedPage(t.Context(), retry, cancellationRequest(res, app))
	if retry.Code != 200 {
		t.Fatal("explicit same-proof retry failed", retry.Code)
	}
}
func TestSharedCancelFullCapacityDeniesBeforeWaiting(t *testing.T) {
	f, m, app := sharedFixture(t)
	cancellationModule(m)
	res, p := enterSharedPage(t, f, m, app, fixtureReference())
	for i := 0; i < cap(m.streams); i++ {
		m.streams <- struct{}{}
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan struct{})
	w := httptest.NewRecorder()
	go func() { defer close(done); m.cancelSharedPage(ctx, w, cancellationRequest(res, app)) }()
	runtimeEventually(t, time.Now().Add(time.Second), func() bool { m.pages.mu.Lock(); defer m.pages.mu.Unlock(); return p.cancelling && p.jar == nil })
	m.pages.mu.Lock()
	active := m.pages.activeLocked(p)
	m.pages.mu.Unlock()
	if active {
		t.Fatal("saturated page remains usable")
	}
	cancel()
	<-done
	if w.Code != 503 || len(m.streams) != 16 || m.SharedDialCount() != 0 {
		t.Fatal("capacity changed or false success")
	}
	<-m.streams
	retry := httptest.NewRecorder()
	m.cancelSharedPage(t.Context(), retry, cancellationRequest(res, app))
	if retry.Code != 200 {
		t.Fatal("capacity recovery explicit retry", retry.Code)
	}
	for len(m.streams) > 0 {
		<-m.streams
	}
}
func TestSharedCancelRejectsClosedBoundaryWithoutMutation(t *testing.T) {
	f, m, app := sharedFixture(t)
	cancellationModule(m)
	res, p := enterSharedPage(t, f, m, app, fixtureReference())
	for _, kind := range []string{"method", "origin", "duplicate-origin", "extra-query", "body", "proof", "duplicate-proof", "deployment"} {
		t.Run(kind, func(t *testing.T) {
			r := cancellationRequest(res, app)
			switch kind {
			case "method":
				r.Method = "GET"
			case "origin":
				r.Header.Set("Origin", "https://other.example")
			case "duplicate-origin":
				r.Header.Add("Origin", r.Header.Get("Origin"))
			case "extra-query":
				r.URL.RawQuery += "&extra=1"
			case "body":
				r.ContentLength = 1
			case "proof":
				r.Header.Set("Cookie", "__Host-starter_gateway="+p.sourceCookie)
			case "duplicate-proof":
				r.AddCookie(&http.Cookie{Name: pageCookiePrefix + p.id, Value: p.browserProof})
			case "deployment":
				r.URL.RawQuery = strings.ReplaceAll(r.URL.RawQuery, app.ID, "00000000-0000-4000-8000-000000000000")
			}
			w := httptest.NewRecorder()
			m.cancelSharedPage(t.Context(), w, r)
			if w.Code < 400 || p.cancelling || p.token == "" || len(w.Result().Cookies()) != 0 || m.SharedDialCount() != 0 {
				t.Fatal("invalid cancel changed state")
			}
		})
	}
}
