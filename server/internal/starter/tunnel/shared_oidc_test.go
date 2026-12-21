package tunnel

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

// Use the actual HTTP admission handler and owned TLS socket. The pending
// authorization response is test-owned; no RP or broker dial is permitted for
// any of these invalid callbacks.
func TestSharedNativeOIDCActualHTTPRejectsBeforeDial(t *testing.T) {
	// These callbacks do not change the prepared account/site/Agent. Build that
	// baseline once; keep every page, grant, module and owned TLS server isolated.
	f, baseline, app := sharedFixture(t)
	for _, name := range []string{"missing-proof", "wrong-proof", "different-browser", "unknown-state", "wrong-path", "wrong-pin", "issuer", "duplicate", "malformed", "expired", "consumed", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			m := &Module{service: f.s, options: baseline.options, root: t.Context(), streams: make(chan struct{}, 16), pending: make(chan struct{}, pendingRequestLimit)}
			t.Cleanup(func() {
				m.pages.drain()
				if err := m.pages.join(f.s); err != nil {
					t.Error(err)
				}
				var grants int64
				if err := f.db.Model(&gatewaySession{}).Count(&grants).Error; err != nil || grants != 0 {
					t.Error("callback case retained a gateway grant")
				}
			})
			_, p := enterSharedPage(t, f, m, app, fixtureReference())
			a := sharedOIDCApproval{"https://idp.example/realms/business", "issues-a", sharedOIDCCallback(app.PublicHost, app.SiteID), m.options.SharedEntryDigests[app.PublicHost]}
			attempt, err := m.pages.beginOIDC(p, a)
			if err != nil {
				t.Fatal(err)
			}
			state := strings.Repeat("e", 42) + "A"
			m.pages.mu.Lock()
			err = m.pages.recordOIDCLocked(p, attempt, state)
			m.pages.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			r := nativeCallbackRequest(p, a, state)
			switch name {
			case "missing-proof":
				r.Header.Set("Cookie", "__Host-starter_gateway="+p.sourceCookie)
			case "wrong-proof":
				r.Header.Set("Cookie", "__Host-starter_gateway="+p.sourceCookie+"; "+pageCookiePrefix+p.id+"="+strings.Repeat("x", 42)+"A")
			case "different-browser":
				r.Header.Set("Cookie", "__Host-starter_gateway=another-browser; "+pageCookiePrefix+p.id+"="+p.browserProof)
			case "unknown-state":
				r.URL.RawQuery = "state=" + strings.Repeat("x", 42) + "A&code=one-code"
			case "wrong-path":
				r.URL.Path = sharedOIDCCallbackPrefix + uuid.NewString()
			case "wrong-pin":
				p.oidcPending.request.approval.entryDigest = strings.Repeat("f", 64)
			case "issuer":
				q := r.URL.Query()
				q.Set("iss", "https://other.example/realms/business")
				r.URL.RawQuery = q.Encode()
			case "duplicate":
				r.URL.RawQuery += "&state=" + state
			case "malformed":
				r.URL.RawQuery += "&extra=%zz"
			case "expired":
				p.oidcPending.request.expires = time.Now().Add(-time.Second)
			case "consumed":
				if err := m.pages.consumeOIDC(p, p.oidcPending, "earlier-request"); err != nil {
					t.Fatal(err)
				}
			case "cancelled":
				p.cancelling = true
			}
			server := httptest.NewUnstartedServer(http.HandlerFunc(m.gateway))
			server.Config.ConnContext = ConnectionContext
			server.StartTLS()
			defer server.Close()
			request, err := http.NewRequestWithContext(t.Context(), "GET", server.URL+r.URL.RequestURI(), nil)
			if err != nil {
				t.Fatal(err)
			}
			request.Host, request.Header = app.PublicHost, r.Header.Clone()
			response, err := server.Client().Do(request)
			if err != nil {
				t.Fatal("owned callback request failed")
			}
			_, _ = io.Copy(io.Discard, response.Body)
			response.Body.Close()
			if response.StatusCode != http.StatusUnauthorized || m.SharedDialCount() != 0 {
				t.Fatal("invalid callback was not rejected before the business dial", response.StatusCode, m.SharedDialCount())
			}
		})
	}
}

func nativePage(t *testing.T) (*pageStore, *pageContext, sharedOIDCApproval) {
	t.Helper()
	s := &pageStore{}
	p, err := s.reserve(pageSource{host: "business.example"})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publish(t.Context(), p, "server-session", pageBinding{tenant: "alpha", deployment: uuid.NewString(), expires: time.Now().Add(5 * time.Minute)}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.discard(p) })
	return s, p, sharedOIDCApproval{"https://idp.example/realms/business", "issues-a", sharedOIDCCallback(p.source.host, uuid.NewString()), strings.Repeat("a", 64)}
}

func nativeNavigation(a sharedOIDCApproval, state string) string {
	return a.issuer + "/protocol/openid-connect/auth?" + url.Values{"response_type": {"code"}, "client_id": {a.client}, "redirect_uri": {a.callback}, "scope": {"openid profile email"}, "state": {state}, "nonce": {(strings.Repeat("b", 42) + "A")}, "code_challenge": {(strings.Repeat("c", 42) + "A")}, "code_challenge_method": {"S256"}}.Encode()
}

func nativeCallbackRequest(p *pageContext, a sharedOIDCApproval, state string) *http.Request {
	u, _ := url.Parse(a.callback)
	r := httptest.NewRequest("GET", u.Path+"?"+url.Values{"state": {state}, "code": {"one-code"}, "iss": {a.issuer}, "session_state": {uuid.NewString()}}.Encode(), nil)
	r.Host = p.source.host
	r.AddCookie(&http.Cookie{Name: "__Host-starter_gateway", Value: p.sourceCookie})
	r.AddCookie(&http.Cookie{Name: pageCookiePrefix + p.id, Value: p.browserProof})
	return r
}

func nativeResponse(p *pageContext, build, location, path string) *http.Response {
	h := http.Header{"X-Issues-Tenant": {p.binding.tenant}, "X-Issues-Build": {build}, "X-Issues-Authentication": {"native-oidc"}, "Set-Cookie": {(&http.Cookie{Name: "issues_flow", Value: (strings.Repeat("d", 42) + "A"), Path: "/", MaxAge: 60, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}).String()}}
	if location != "" {
		h.Set("Location", location)
	}
	status := 200
	if location != "" {
		status = 303
	}
	return &http.Response{StatusCode: status, Header: h, Request: &http.Request{URL: &url.URL{Path: path}}}
}

func TestSharedNativeOIDCApprovalAndClosedNavigation(t *testing.T) {
	s, p, a := nativePage(t)
	req, err := s.beginOIDC(p, a)
	if err != nil {
		t.Fatal(err)
	}
	state := (strings.Repeat("a", 42) + "A")
	raw := nativeNavigation(a, state)
	if got, err := req.redirect(raw); err != nil || got != state {
		t.Fatal("approved navigation rejected", err)
	}
	for _, bad := range []string{strings.Replace(raw, "idp.example", "evil.example", 1), raw + "&prompt=login", raw + "&state=" + state, strings.Replace(raw, "S256", "plain", 1), strings.Replace(raw, "issues-a", "issues-b", 1), strings.Replace(raw, "nonce=", "nonce=%zz", 1), strings.Replace(raw, "response_type=code", "response_type=token", 1)} {
		if _, err := req.redirect(bad); err == nil {
			t.Fatal("unapproved navigation accepted")
		}
	}
	for _, issuer := range []string{"http://idp.example/realms/business", "https://business.example/realms/business", "https://control.example/realms/business", "https://idp.example/realms/master", "https://idp.example/realms/a/../business", "https://idp.example/realms/business?x=1", "https://idp.example:99999/realms/business", "https://user@idp.example/realms/business"} {
		if validSharedIssuer(issuer, p.source.host, "https://control.example") {
			t.Fatal("invalid issuer approved")
		}
	}
	if !validSharedIssuer(a.issuer, p.source.host, "https://control.example") {
		t.Fatal("valid fixed issuer refused")
	}
}

func TestSharedNativeOIDCGenerationClaimAndLateResponse(t *testing.T) {
	s, p, a := nativePage(t)
	build := strings.Repeat("f", 64)
	first, _ := s.beginOIDC(p, a)
	second, _ := s.beginOIDC(p, a)
	old := sharedProxy{store: s, page: p, build: build, native: first, nativeRequired: true}
	if old.receive(nativeResponse(p, build, nativeNavigation(a, (strings.Repeat("a", 42)+"A")), "/relay")) == nil || len(p.jar) != 0 || p.oidcPending != nil {
		t.Fatal("old response published")
	}
	current := sharedProxy{store: s, page: p, build: build, native: second, nativeRequired: true}
	state := (strings.Repeat("e", 42) + "A")
	if err := current.receive(nativeResponse(p, build, nativeNavigation(a, state), "/relay")); err != nil {
		t.Fatal(err)
	}
	r := nativeCallbackRequest(p, a, state)
	page, _, flow, err := s.resolveOIDC(r, p.sourceCookie, a.entryDigest)
	if err != nil || page != p {
		t.Fatal("bound callback refused", err)
	}
	var wins atomic.Int32
	var wg sync.WaitGroup
	for _, id := range []string{"request-one", "request-two"} {
		wg.Go(func() {
			if s.consumeOIDC(p, flow, id) == nil {
				wins.Add(1)
			}
		})
	}
	wg.Wait()
	if wins.Load() != 1 {
		t.Fatal("callback claimed more than once")
	}
	if !s.oidcValid(p, flow, flow.consumedBy) || s.oidcValid(p, flow, "foreign-request") {
		t.Fatal("claim renewal lost request binding")
	}
	if _, _, _, err := s.resolveOIDC(r, p.sourceCookie, a.entryDigest); err == nil {
		t.Fatal("replay resolved")
	}
	callback := sharedProxy{store: s, page: p, build: build, callback: flow, callbackRequestID: flow.consumedBy, nativeRequired: true}
	_, err = s.beginOIDC(p, a)
	if err != nil {
		t.Fatal(err)
	}
	late := nativeResponse(p, build, "", "/oidc/callback")
	late.Header.Set("Set-Cookie", (&http.Cookie{Name: "issues_session", Value: (strings.Repeat("g", 42) + "A"), Path: "/", MaxAge: 300, Secure: true, HttpOnly: true, SameSite: http.SameSiteStrictMode}).String())
	if callback.receive(late) == nil || p.jar["issues_session"].Value != "" {
		t.Fatal("late consumed callback overwrote new generation")
	}
	if s.oidcValid(p, flow, flow.consumedBy) {
		t.Fatal("reinit retained old lease")
	}
}

func TestSharedNativeOIDCCallbackProofExpiryAndGrammar(t *testing.T) {
	for _, name := range []string{"missing-proof", "wrong-proof", "different-group", "wrong-host", "wrong-path", "wrong-pin", "issuer", "duplicate", "unknown", "malformed", "both-code-error", "expired", "cancelled"} {
		t.Run(name, func(t *testing.T) {
			s, p, a := nativePage(t)
			request, _ := s.beginOIDC(p, a)
			state := (strings.Repeat("e", 42) + "A")
			s.mu.Lock()
			err := s.recordOIDCLocked(p, request, state)
			s.mu.Unlock()
			if err != nil {
				t.Fatal(err)
			}
			r := nativeCallbackRequest(p, a, state)
			group, pin := p.sourceCookie, a.entryDigest
			switch name {
			case "missing-proof":
				r.Header.Del("Cookie")
				r.AddCookie(&http.Cookie{Name: "__Host-starter_gateway", Value: group})
			case "wrong-proof":
				r.Header.Del("Cookie")
				r.AddCookie(&http.Cookie{Name: pageCookiePrefix + p.id, Value: (strings.Repeat("x", 42) + "A")})
			case "different-group":
				group = "another-browser"
			case "wrong-host":
				r.Host = "other.example"
			case "wrong-path":
				r.URL.Path = sharedOIDCCallbackPrefix + uuid.NewString()
			case "wrong-pin":
				pin = strings.Repeat("c", 64)
			case "issuer":
				q := r.URL.Query()
				q.Set("iss", "https://other.example/realms/business")
				r.URL.RawQuery = q.Encode()
			case "duplicate":
				r.URL.RawQuery += "&state=" + state
			case "unknown":
				r.URL.RawQuery += "&ctx=" + p.id
			case "malformed":
				r.URL.RawQuery += "&ignored=%zz"
			case "both-code-error":
				r.URL.RawQuery += "&error=access_denied"
			case "expired":
				p.oidcPending.request.expires = time.Now().Add(-time.Second)
			case "cancelled":
				p.cancelling = true
			}
			if _, _, _, err := s.resolveOIDC(r, group, pin); err == nil {
				t.Fatal("invalid native callback resolved")
			}
			if p.oidcClaim != nil {
				t.Fatal("invalid callback consumed flow")
			}
		})
	}
}

func TestSharedNativeOIDCErrorConsumesOnceAndRedactsDescription(t *testing.T) {
	s, p, a := nativePage(t)
	request, _ := s.beginOIDC(p, a)
	state := (strings.Repeat("e", 42) + "A")
	s.mu.Lock()
	err := s.recordOIDCLocked(p, request, state)
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	r := nativeCallbackRequest(p, a, state)
	q := r.URL.Query()
	q.Del("code")
	q.Set("error", "access_denied")
	q.Set("error_description", "private-canary")
	r.URL.RawQuery = q.Encode()
	_, _, flow, err := s.resolveOIDC(r, p.sourceCookie, a.entryDigest)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.consumeOIDC(p, flow, "error-request"); err != nil {
		t.Fatal(err)
	}
	f := sharedOIDCForward(r, p)
	if f.URL.Path != "/oidc/callback" || f.URL.Query().Get("ctx") != p.id || f.URL.Query().Get("error") != "authentication_failed" || strings.Contains(f.URL.RawQuery, "canary") {
		t.Fatal("error projection leaked or lost binding")
	}
	if s.consumeOIDC(p, flow, "error-request") == nil {
		t.Fatal("error callback replay accepted")
	}
}

func TestSharedNativeOIDCStateCollisionWithPendingOrClaimedPage(t *testing.T) {
	s, first, approval := nativePage(t)
	second, err := s.reserve(first.source)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.publish(t.Context(), second, "second-session", pageBinding{tenant: "beta", deployment: uuid.NewString(), expires: time.Now().Add(time.Minute)}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.discard(second) })
	one, _ := s.beginOIDC(first, approval)
	two, _ := s.beginOIDC(second, approval)
	state := strings.Repeat("e", 42) + "A"
	s.mu.Lock()
	err = s.recordOIDCLocked(first, one, state)
	s.mu.Unlock()
	if err != nil {
		t.Fatal(err)
	}
	for _, claimed := range []bool{false, true} {
		if claimed {
			if err = s.consumeOIDC(first, first.oidcPending, "first-request"); err != nil {
				t.Fatal(err)
			}
		}
		s.mu.Lock()
		err = s.recordOIDCLocked(second, two, state)
		s.mu.Unlock()
		if err == nil || second.oidcPending != nil {
			t.Fatal("duplicate state could select a different pending or claimed page")
		}
	}
}
