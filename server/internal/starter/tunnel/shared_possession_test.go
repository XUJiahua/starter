package tunnel

import (
	"context"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func enterSharedPage(t *testing.T, f *serviceFixture, m *Module, app Application, ref SessionReference) (*http.Response, *pageContext) {
	t.Helper()
	launch, err := f.s.Launch(f.alice, app.TenantID, app.ID, app.Version, ref)
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	m.entry(t.Context(), w, httptest.NewRequest("GET", launch.EntryURL, nil))
	res := w.Result()
	if res.StatusCode != 303 {
		t.Fatalf("entry: %d", res.StatusCode)
	}
	u, err := url.Parse(res.Header.Get("Location"))
	if err != nil {
		t.Fatal(err)
	}
	p := m.pages.pages[u.Query().Get("ctx")]
	if p == nil {
		t.Fatal("missing published page")
	}
	return res, p
}
func sharedBrowserRequest(res *http.Response, host, path string) *http.Request {
	r := httptest.NewRequest("GET", path, nil)
	r.Host = host
	for _, c := range res.Cookies() {
		if c.MaxAge >= 0 {
			r.AddCookie(c)
		}
	}
	return r
}
func TestSharedDifferentBrowsersCannotUseExistingPage(t *testing.T) {
	f, m, app := sharedFixture(t)
	ref := fixtureReference()
	first, a := enterSharedPage(t, f, m, app, ref)
	second, b := enterSharedPage(t, f, m, app, ref)
	if a.source != b.source {
		t.Fatal("regression requires same canonical source")
	}
	a.jar = map[string]http.Cookie{"issues_session": {Name: "issues_session", Value: "first-browser-only"}}
	root := sharedBrowserRequest(second, app.PublicHost, "/")
	w := httptest.NewRecorder()
	m.choosePage(t.Context(), w, root)
	if strings.Contains(w.Body.String(), "ctx="+a.id) {
		t.Fatal("second browser enumerated first browser page")
	}
	if !strings.Contains(w.Body.String(), "ctx="+b.id) {
		t.Fatal("own page missing from chooser")
	}
	copied := sharedBrowserRequest(second, app.PublicHost, first.Header.Get("Location"))
	group, err := gatewayCookie(copied)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = m.pages.resolve(copied, group); err == nil {
		t.Fatal("second valid ticket unlocked first browser jar")
	}
	own := sharedBrowserRequest(first, app.PublicHost, first.Header.Get("Location"))
	group, err = gatewayCookie(own)
	if err != nil {
		t.Fatal(err)
	}
	if p, _, err := m.pages.resolve(own, group); err != nil || p != a {
		t.Fatal("same-browser copied logical link failed", err)
	}
	if m.SharedDialCount() != 0 {
		t.Fatal("proof checks dialed business broker")
	}
}

func TestSharedParallelBrowserPageProofsAndStrictCookies(t *testing.T) {
	f, m, app := sharedFixture(t)
	ref := fixtureReference()
	first, a := enterSharedPage(t, f, m, app, ref)
	second, b := enterSharedPage(t, f, m, app, ref)
	// Two independent first-entry responses carry distinct cookie names, so
	// either browser response order retains both proofs in the same browser.
	r := sharedBrowserRequest(first, app.PublicHost, "/")
	for _, c := range second.Cookies() {
		if strings.HasPrefix(c.Name, pageCookiePrefix) {
			r.AddCookie(c)
		}
	}
	w := httptest.NewRecorder()
	m.choosePage(t.Context(), w, r)
	if !strings.Contains(w.Body.String(), "ctx="+a.id) || !strings.Contains(w.Body.String(), "ctx="+b.id) {
		t.Fatal("parallel first-entry proofs overwrote one another")
	}
	if a.browserProof == b.browserProof {
		t.Fatal("page proof reused")
	}
	for _, kind := range []string{"missing", "wrong", "duplicate", "malformed-name", "quoted", "oversized"} {
		t.Run(kind, func(t *testing.T) {
			bad := sharedBrowserRequest(first, app.PublicHost, first.Header.Get("Location"))
			switch kind {
			case "missing":
				bad.Header.Set("Cookie", "__Host-starter_gateway="+a.sourceCookie)
			case "wrong":
				bad.Header.Set("Cookie", "__Host-starter_gateway="+a.sourceCookie+"; "+pageCookiePrefix+a.id+"="+b.browserProof)
			case "duplicate":
				bad.AddCookie(&http.Cookie{Name: pageCookiePrefix + a.id, Value: a.browserProof})
			case "malformed-name":
				bad.Header.Add("Cookie", pageCookiePrefix+"invalid=value")
			case "quoted":
				bad.Header.Set("Cookie", pageCookiePrefix+a.id+"=\""+a.browserProof+"\"")
			case "oversized":
				bad.Header.Add("Cookie", pageCookiePrefix+a.id+"="+strings.Repeat("x", 8193))
			}
			group, _ := gatewayCookie(bad)
			if _, _, e := m.pages.resolve(bad, group); e == nil {
				t.Fatal("invalid proof accepted")
			}
		})
	}
	m.pages.discard(a)
	launch, err := f.s.Launch(f.alice, app.TenantID, app.ID, app.Version, ref)
	if err != nil {
		t.Fatal(err)
	}
	entry := httptest.NewRequest("GET", launch.EntryURL, nil)
	for _, c := range first.Cookies() {
		entry.AddCookie(c)
	}
	out := httptest.NewRecorder()
	m.entry(t.Context(), out, entry)
	cleared := false
	for _, c := range out.Result().Cookies() {
		if c.Name == pageCookiePrefix+a.id && c.MaxAge < 0 {
			cleared = true
		}
	}
	if !cleared || !m.pages.activeLocked(b) {
		t.Fatal("stale cleanup lost live page or failed to clear absent cookie")
	}
}

func TestSharedMissingBrowserProofRejectsAtRealGatewayBeforeAuthentication(t *testing.T) {
	f, m, app := sharedFixture(t)
	m.root = t.Context()
	cancellationModule(m)
	res, p := enterSharedPage(t, f, m, app, fixtureReference())
	m.options.Verify = func(context.Context, SessionReference) (identity.Principal, error) {
		t.Error("invalid page proof reached canonical verifier")
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	srv := httptest.NewUnstartedServer(http.HandlerFunc(m.gateway))
	srv.Config.ConnContext = ConnectionContext
	srv.StartTLS()
	defer srv.Close()
	for _, kind := range []string{"missing", "wrong", "duplicate"} {
		req, err := http.NewRequestWithContext(t.Context(), "GET", srv.URL+res.Header.Get("Location"), nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Host = app.PublicHost
		req.AddCookie(&http.Cookie{Name: "__Host-starter_gateway", Value: p.sourceCookie})
		if kind != "missing" {
			value := p.browserProof
			if kind == "wrong" {
				value = strings.Repeat("B", 43)
			}
			req.AddCookie(&http.Cookie{Name: pageCookiePrefix + p.id, Value: value})
			if kind == "duplicate" {
				req.AddCookie(&http.Cookie{Name: pageCookiePrefix + p.id, Value: value})
			}
		}
		out, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal("request failed")
		}
		out.Body.Close()
		if out.StatusCode != 401 || m.SharedDialCount() != 0 {
			t.Fatal("browser proof was not rejected pre-dial", out.StatusCode)
		}
	}
}
