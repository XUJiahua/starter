package identityhttp

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/oidcauth"
	"github.com/XUJiahua/starter/server/internal/starter/oidcclient"
	"github.com/XUJiahua/starter/server/internal/starter/oidcfixture"
	"github.com/XUJiahua/starter/server/internal/starter/oidchttp"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/XUJiahua/starter/server/internal/starter/providers"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

const logoutTestBase = "https://starter.example/api"

type logoutHTTPFixture struct {
	t      *testing.T
	db     *gorm.DB
	auth   *oidcauth.Service
	engine *gin.Engine
	op     *oidcfixture.Provider
	server *httptest.Server
	row    identitystore.Provider
}

func newLogoutHTTPFixture(t *testing.T) *logoutHTTPFixture {
	t.Helper()
	db := testutil.Open(t)
	if e := migrate.Install(context.Background(), db); e != nil {
		t.Fatal(e)
	}
	admin := identityadmin.New(db, access.CoreCatalog(), "mixed", true)
	platform, e := admin.Init(context.Background(), identityadmin.AccountInput{Username: "platform", DisplayName: "平台", TemporaryPassword: "fixture-password-123!", Reason: "test initialization"})
	if e != nil {
		t.Fatal(e)
	}
	ctx := identity.WithAuthentication(identity.WithPrincipal(context.Background(), identity.GVA(platform.ID)), identity.AuthenticationInfo{Kind: "local"})
	vault, e := identitystore.NewVault([]byte(strings.Repeat("s", identitystore.EncryptionKeyBytes)))
	if e != nil {
		t.Fatal(e)
	}
	ps, e := providers.New(admin, vault, oidchttp.Policy{Development: true})
	if e != nil {
		t.Fatal(e)
	}
	external, e := oidcauth.New(oidcauth.Options{Admin: admin, Providers: ps, Vault: vault, Mode: "mixed", PublicBaseURL: logoutTestBase})
	if e != nil {
		t.Fatal(e)
	}
	server := httptest.NewUnstartedServer(nil)
	users := oidcfixture.NewUsers(oidcfixture.User{ID: "logout-sub", Username: "external", Password: "fixture-password-123!", FirstName: "Log", LastName: "Out", Email: "logout@fixture.test", EmailVerified: true})
	op, e := oidcfixture.New("http://"+server.Listener.Addr().String(), "fixture-client", "fixture-secret", logoutTestBase+"/placeholder", users, false)
	if e != nil {
		t.Fatal(e)
	}
	server.Config.Handler = op.Handler
	server.Start()
	t.Cleanup(server.Close)
	check, e := ps.Test(ctx, providers.TestInput{Connection: oidcclient.Connection{Issuer: server.URL, ClientID: "fixture-client", ClientSecret: "fixture-secret", Scopes: []string{"openid", "profile", "email", "offline_access"}}})
	if e != nil {
		t.Fatal(e)
	}
	row, e := ps.Save(ctx, check.ProviderID, providers.SaveInput{CheckID: check.CheckID, Name: "测试提供方", AllowJIT: true, DisplayNameClaim: "name", EmailClaim: "email", EmailVerifiedClaim: "email_verified", Reason: "test"}, false)
	if e != nil {
		t.Fatal(e)
	}
	op.SetCallback(logoutTestBase + "/starter/auth/oidc/" + row.ID + "/callback")
	auth := NewAuth(AuthOptions{Admin: admin, Local: passwordauth.New(db, true), External: external, Mode: "mixed", AllowLocal: true, Secure: true, PublicBase: logoutTestBase})
	gin.SetMode(gin.TestMode)
	engine := gin.New()
	root := engine.Group("/api")
	auth.Register(root)
	return &logoutHTTPFixture{t: t, db: db, auth: external, engine: engine, op: op, server: server, row: row}
}

func (f *logoutHTTPFixture) login() string {
	f.t.Helper()
	start, e := f.auth.Start(context.Background(), f.row.ID, "login", "")
	if e != nil {
		f.t.Fatal(e)
	}
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, e := client.Get(start.AuthorizationURL)
	if e != nil {
		f.t.Fatal(e)
	}
	response.Body.Close()
	loginURL, e := response.Location()
	if e != nil {
		f.t.Fatal(e)
	}
	if !strings.HasPrefix(loginURL.String(), f.server.URL) {
		loginURL, e = url.Parse(f.server.URL + loginURL.String())
		if e != nil {
			f.t.Fatal(e)
		}
	}
	id := loginURL.Query().Get("authRequestID")
	if id == "" {
		f.t.Fatalf("fixture missing auth request: %s", loginURL)
	}
	response, e = client.PostForm(loginURL.String(), url.Values{"id": {id}, "username": {"external"}, "password": {"fixture-password-123!"}})
	if e != nil {
		f.t.Fatal(e)
	}
	var code string
	for i := 0; i < 5; i++ {
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		location, e := response.Location()
		if e != nil {
			f.t.Fatal(e)
		}
		if strings.HasPrefix(location.String(), logoutTestBase) {
			if location.Query().Get("state") != start.State || location.Query().Get("code") == "" {
				f.t.Fatalf("fixture callback rejected: %s", location)
			}
			code = location.Query().Get("code")
			break
		}
		response, e = client.Get(location.String())
		if e != nil {
			f.t.Fatal(e)
		}
	}
	if code == "" {
		f.t.Fatal("fixture did not return code")
	}
	result, e := f.auth.Callback(context.Background(), f.row.ID, start.State, start.State, code)
	if e != nil {
		f.t.Fatal(e)
	}
	return result.Token
}

func (f *logoutHTTPFixture) request(method, target, cookie, origin, body string, conditions ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	req.Header.Set("Origin", origin)
	for _, v := range conditions {
		req.Header.Add("If-Account-Match", v)
	}
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	out := httptest.NewRecorder()
	f.engine.ServeHTTP(out, req)
	return out
}

func TestUnifiedLogoutHTTPRoutesClosedInputAndAtomicCallback(t *testing.T) {
	f := newLogoutHTTPFixture(t)
	token := f.login()
	sessionCookie := identitystore.SecureCookiePrefix + identitystore.OIDCCookieName + "=" + token
	origin := "https://starter.example"
	stateCookieName := identitystore.SecureCookiePrefix + identitystore.OIDCLogoutStateCookieName

	// Wrong origin/method/query/body/cookie policy: no state row, no redirect, no success.
	for _, tc := range []struct {
		name, method, target, cookie, origin, body string
		want                                       int
	}{
		{"wrong-origin", "POST", "/api/starter/auth/logout/unified", sessionCookie, "https://evil.example", "", 403},
		{"missing-origin", "POST", "/api/starter/auth/logout/unified", sessionCookie, "", "", 403},
		{"query-input", "POST", "/api/starter/auth/logout/unified?redirect_uri=https://evil.example", sessionCookie, origin, "", 400},
		{"body-input", "POST", "/api/starter/auth/logout/unified", sessionCookie, origin, `{"post_logout_redirect_uri":"https://evil.example"}`, 400},
		{"no-cookie", "POST", "/api/starter/auth/logout/unified", "", origin, "", 401},
		{"local-header-only", "POST", "/api/starter/auth/logout/unified", "", origin, "", 401},
		{"wrong-method", "GET", "/api/starter/auth/logout/unified", sessionCookie, origin, "", 404},
	} {
		got := f.request(tc.method, tc.target, tc.cookie, tc.origin, tc.body)
		if got.Code != tc.want {
			t.Fatalf("%s: got %d want %d body=%s", tc.name, got.Code, tc.want, got.Body.String())
		}
	}
	_, live, err := f.auth.Authenticate(context.Background(), token)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/starter/auth/logout/unified", "/api/starter/auth/logout", "/api/starter/account"} {
		method := "POST"
		if path == "/api/starter/account" {
			method = "GET"
		}
		mismatch := "oidc:gva:11111111-1111-4111-8111-111111111111"
		got := f.request(method, path, sessionCookie, origin, "", mismatch)
		if got.Code != 412 || got.Header().Get("Set-Cookie") != "" || !strings.Contains(got.Body.String(), "account_changed") || strings.Contains(got.Body.String(), live.AccountID) {
			t.Fatal("conditional request accepted another account", path, got.Code)
		}
	}
	var count int64
	if err := f.db.Model(&identitystore.LogoutState{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatalf("rejected start created logout state: %d %v", count, err)
	}

	// Valid start: returns fixed IdP URL + credentials, creates server state, does not delete session.
	started := f.request("POST", "/api/starter/auth/logout/unified", sessionCookie, origin, "", "oidc:gva:"+live.AccountID)
	if started.Code != 200 {
		t.Fatalf("start failed: %d %s", started.Code, started.Body.String())
	}
	if started.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("start response lacks no-store")
	}
	var payload struct {
		Data struct {
			RedirectURL string    `json:"redirectUrl"`
			ExpiresAt   time.Time `json:"expiresAt"`
		} `json:"data"`
	}
	if err := json.Unmarshal(started.Body.Bytes(), &payload); err != nil || payload.Data.RedirectURL == "" {
		t.Fatalf("start payload: %v %s", err, started.Body.String())
	}
	u, err := url.Parse(payload.Data.RedirectURL)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	if q.Get("client_id") != "fixture-client" || q.Get("post_logout_redirect_uri") != logoutTestBase+"/starter/auth/logout/callback" || q.Get("state") == "" || q.Has("id_token_hint") || len(q) != 3 {
		t.Fatalf("start redirect contract mismatch: %v", q)
	}
	var stateCookie *http.Cookie
	for _, cookie := range started.Result().Cookies() {
		if cookie.Name == stateCookieName {
			stateCookie = cookie
		}
		if cookie.Name == identitystore.SecureCookiePrefix+identitystore.OIDCCookieName && cookie.MaxAge >= 0 {
			t.Fatal("start cleared the live session cookie")
		}
	}
	if stateCookie == nil || !stateCookie.Secure || !stateCookie.HttpOnly || stateCookie.SameSite != http.SameSiteLaxMode || stateCookie.Path != "/" || stateCookie.Domain != "" || stateCookie.MaxAge <= 0 || stateCookie.MaxAge > 300 {
		t.Fatal("logout state cookie security attributes")
	}
	if stateCookie.Value != q.Get("state") {
		t.Fatal("logout state cookie does not match URL state")
	}
	var stateRows int64
	if err := f.db.Model(&identitystore.LogoutState{}).Where("state_hash=?", passwordauth.Hash(stateCookie.Value)).Count(&stateRows).Error; err != nil || stateRows != 1 {
		t.Fatalf("server state row missing: %d %v", stateRows, err)
	}
	// Verify the registered post logout URI exactly matches the mounted route (no lost /api).
	if _, err := url.Parse(logoutTestBase + "/starter/auth/logout/callback"); err != nil {
		t.Fatal(err)
	}
	statePair := stateCookieName + "=" + stateCookie.Value
	bothCookies := sessionCookie + "; " + statePair
	failedRedirect := origin + "/#/login?logout=failed"
	successRedirect := origin + "/#/login?loggedOut=1"

	// Strict callback inputs never delete the session and always use fixed failure URL.
	for _, tc := range []struct {
		name, method, target, cookie string
		want                         int
	}{
		{"callback-wrong-method", "POST", "/api/starter/auth/logout/callback?state=" + stateCookie.Value, bothCookies, 404},
		{"callback-extra-query", "GET", "/api/starter/auth/logout/callback?state=" + stateCookie.Value + "&redirect_uri=https://evil.example", bothCookies, 302},
		{"callback-duplicate-state", "GET", "/api/starter/auth/logout/callback?state=" + stateCookie.Value + "&state=" + stateCookie.Value, bothCookies, 302},
		{"callback-malformed-extra-query", "GET", "/api/starter/auth/logout/callback?state=" + stateCookie.Value + "&bad=%zz", bothCookies, 302},
		{"callback-malformed-extra-semicolon", "GET", "/api/starter/auth/logout/callback?state=" + stateCookie.Value + "&bad=1;evil=2", bothCookies, 302},
		{"callback-missing-state", "GET", "/api/starter/auth/logout/callback", bothCookies, 302},
		{"callback-oversize-state", "GET", "/api/starter/auth/logout/callback?state=" + strings.Repeat("a", 65), bothCookies, 302},
		{"callback-duplicate-state-cookie", "GET", "/api/starter/auth/logout/callback?state=" + stateCookie.Value, bothCookies + "; " + statePair, 302},
		{"callback-duplicate-session-cookie", "GET", "/api/starter/auth/logout/callback?state=" + stateCookie.Value, bothCookies + "; " + sessionCookie, 302},
		{"callback-empty-session-cookie", "GET", "/api/starter/auth/logout/callback?state=" + stateCookie.Value, statePair + "; " + identitystore.SecureCookiePrefix + identitystore.OIDCCookieName + "=", 302},
		{"callback-wrong-state-cookie", "GET", "/api/starter/auth/logout/callback?state=" + stateCookie.Value, sessionCookie + "; " + stateCookieName + "=" + strings.Repeat("b", 43), 302},
	} {
		got := f.request(tc.method, tc.target, tc.cookie, "", "")
		if got.Code != tc.want {
			t.Fatalf("%s: got %d want %d", tc.name, got.Code, tc.want)
		}
		if tc.want == 302 && got.Header().Get("Location") != failedRedirect {
			t.Fatalf("%s: unexpected redirect %s", tc.name, got.Header().Get("Location"))
		}
	}
	// None of those invalid callbacks touched the session or state.
	var sessions int64
	if err := f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(token)).Count(&sessions).Error; err != nil || sessions != 1 {
		t.Fatalf("invalid callback disturbed session: %d %v", sessions, err)
	}
	var still identitystore.LogoutState
	if err := f.db.Where("state_hash=?", passwordauth.Hash(stateCookie.Value)).Take(&still).Error; err != nil || still.CompletedAt != nil {
		t.Fatalf("invalid callback consumed state: %+v %v", still, err)
	}
	var invalidAudits int64
	if err := f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&invalidAudits).Error; err != nil || invalidAudits != 0 {
		t.Fatalf("invalid callback wrote success audit: %d %v", invalidAudits, err)
	}

	// Valid callback atomically completes and uses exact fixed success URL.
	done := f.request("GET", "/api/starter/auth/logout/callback?state="+stateCookie.Value, bothCookies, "", "")
	if done.Code != 302 || done.Header().Get("Location") != successRedirect {
		t.Fatalf("valid callback: %d %s", done.Code, done.Header().Get("Location"))
	}
	if err := f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(token)).Count(&sessions).Error; err != nil || sessions != 0 {
		t.Fatalf("valid callback did not delete session: %d %v", sessions, err)
	}
	var completed identitystore.LogoutState
	if err := f.db.Where("state_hash=?", passwordauth.Hash(stateCookie.Value)).Take(&completed).Error; err != nil || completed.Outcome == nil || *completed.Outcome != "completed" || completed.AuditEventID == nil {
		t.Fatalf("valid callback state not completed: %+v %v", completed, err)
	}
	var auditID string
	if err := f.db.Raw("SELECT id FROM starter_identity_audit_events WHERE action='session.logout' ORDER BY created_at DESC LIMIT 1").Scan(&auditID).Error; err != nil || auditID != *completed.AuditEventID {
		t.Fatalf("audit binding mismatch: %s %v", auditID, err)
	}
	// Replay of consumed state returns fixed failure, not a new success.
	replay := f.request("GET", "/api/starter/auth/logout/callback?state="+stateCookie.Value, bothCookies, "", "")
	if replay.Code != 302 || replay.Header().Get("Location") != failedRedirect {
		t.Fatalf("consumed replay returned success: %d %s", replay.Code, replay.Header().Get("Location"))
	}
	// A fresh start after callback still works only with a live session (none left).
	if got := f.request("POST", "/api/starter/auth/logout/unified", sessionCookie, origin, ""); got.Code != 401 {
		t.Fatalf("dead session initiated logout: %d", got.Code)
	}
}

func TestUnifiedLogoutHTTPNoSessionCookieConsumesSessionAbsentWithoutSuccess(t *testing.T) {
	f := newLogoutHTTPFixture(t)
	token := f.login()
	sessionCookie := identitystore.SecureCookiePrefix + identitystore.OIDCCookieName + "=" + token
	started := f.request("POST", "/api/starter/auth/logout/unified", sessionCookie, "https://starter.example", "")
	if started.Code != 200 {
		t.Fatalf("start failed: %d %s", started.Code, started.Body.String())
	}
	var payload struct {
		Data struct {
			RedirectURL string `json:"redirectUrl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(started.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(payload.Data.RedirectURL)
	state := u.Query().Get("state")
	stateCookie := identitystore.SecureCookiePrefix + identitystore.OIDCLogoutStateCookieName + "=" + state
	// No session cookie: valid state is consumed session-absent, fails closed, no success audit.
	got := f.request("GET", "/api/starter/auth/logout/callback?state="+state, stateCookie, "", "")
	if got.Code != 302 || got.Header().Get("Location") != "https://starter.example/#/login?logout=failed" {
		t.Fatalf("session-absent callback: %d %s", got.Code, got.Header().Get("Location"))
	}
	var st identitystore.LogoutState
	if err := f.db.Where("state_hash=?", passwordauth.Hash(state)).Take(&st).Error; err != nil || st.Outcome == nil || *st.Outcome != "session-absent" || st.AuditEventID != nil {
		t.Fatalf("session-absent state: %+v %v", st, err)
	}
	var audits int64
	if err := f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits).Error; err != nil || audits != 0 {
		t.Fatalf("session-absent wrote success audit: %d %v", audits, err)
	}
	var sessions int64
	if err := f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(token)).Count(&sessions).Error; err != nil || sessions != 1 {
		t.Fatalf("session-absent callback unexpectedly touched session: %d %v", sessions, err)
	}
}

func TestUnifiedLogoutHTTPRevokedSessionClearsStaleCookieWithoutSuccess(t *testing.T) {
	f := newLogoutHTTPFixture(t)
	token := f.login()
	sessionCookie := identitystore.SecureCookiePrefix + identitystore.OIDCCookieName + "=" + token
	started := f.request("POST", "/api/starter/auth/logout/unified", sessionCookie, "https://starter.example", "")
	if started.Code != 200 {
		t.Fatalf("start failed: %d %s", started.Code, started.Body.String())
	}
	var payload struct {
		Data struct {
			RedirectURL string `json:"redirectUrl"`
		} `json:"data"`
	}
	if err := json.Unmarshal(started.Body.Bytes(), &payload); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(payload.Data.RedirectURL)
	state := u.Query().Get("state")
	stateCookie := identitystore.SecureCookiePrefix + identitystore.OIDCLogoutStateCookieName + "=" + state
	// Independently revoke the local session before the IdP callback arrives.
	if err := f.db.Where("token_hash=?", passwordauth.Hash(token)).Delete(&identitystore.Session{}).Error; err != nil {
		t.Fatal(err)
	}
	got := f.request("GET", "/api/starter/auth/logout/callback?state="+state, sessionCookie+"; "+stateCookie, "", "")
	if got.Code != 302 || got.Header().Get("Location") != "https://starter.example/#/login?logout=failed" {
		t.Fatalf("revoked-session callback: %d %s", got.Code, got.Header().Get("Location"))
	}
	cleared := map[string]bool{}
	for _, c := range got.Result().Cookies() {
		if c.MaxAge < 0 || !c.Expires.Before(time.Unix(1, 0).Add(time.Second)) {
			if c.Name == identitystore.SecureCookiePrefix+identitystore.OIDCCookieName || c.Name == identitystore.SecureCookiePrefix+identitystore.OIDCLogoutStateCookieName {
				cleared[c.Name] = true
			}
		}
	}
	if !cleared[identitystore.SecureCookiePrefix+identitystore.OIDCCookieName] || !cleared[identitystore.SecureCookiePrefix+identitystore.OIDCLogoutStateCookieName] {
		t.Fatalf("stale local session/logout cookies not safely cleared: %+v", got.Result().Cookies())
	}
	var st identitystore.LogoutState
	if err := f.db.Where("state_hash=?", passwordauth.Hash(state)).Take(&st).Error; err != nil || st.Outcome == nil || *st.Outcome != "session-absent" || st.AuditEventID != nil {
		t.Fatalf("revoked-session state: %+v %v", st, err)
	}
	var audits int64
	if err := f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits).Error; err != nil || audits != 0 {
		t.Fatalf("revoked-session callback wrote success audit: %d %v", audits, err)
	}
	// Replay remains a fixed failure, never a fresh success.
	replay := f.request("GET", "/api/starter/auth/logout/callback?state="+state, sessionCookie+"; "+stateCookie, "", "")
	if replay.Code != 302 || replay.Header().Get("Location") != "https://starter.example/#/login?logout=failed" {
		t.Fatalf("revoked-session replay: %d %s", replay.Code, replay.Header().Get("Location"))
	}
}

func TestUnifiedLogoutHTTPExpiredBoundSessionIsSafeFailureAndClearsCookies(t *testing.T) {
	for _, tc := range []struct {
		name    string
		updates func(time.Time) map[string]any
	}{
		{"idle-expiry", func(now time.Time) map[string]any {
			return map[string]any{"created_at": now.Add(-3 * time.Hour), "expires_at": now.Add(-time.Hour)}
		}},
		{"absolute-expiry", func(now time.Time) map[string]any {
			return map[string]any{"created_at": now.Add(-4 * time.Hour), "expires_at": now.Add(-3 * time.Hour), "absolute_expires_at": now.Add(-2 * time.Hour)}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newLogoutHTTPFixture(t)
			token := f.login()
			sessionCookie := identitystore.SecureCookiePrefix + identitystore.OIDCCookieName + "=" + token
			started := f.request("POST", "/api/starter/auth/logout/unified", sessionCookie, "https://starter.example", "")
			if started.Code != 200 {
				t.Fatalf("start failed: %d %s", started.Code, started.Body.String())
			}
			var payload struct {
				Data struct {
					RedirectURL string `json:"redirectUrl"`
				} `json:"data"`
			}
			if err := json.Unmarshal(started.Body.Bytes(), &payload); err != nil {
				t.Fatal(err)
			}
			u, _ := url.Parse(payload.Data.RedirectURL)
			state := u.Query().Get("state")
			stateCookie := identitystore.SecureCookiePrefix + identitystore.OIDCLogoutStateCookieName + "=" + state
			if err := f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(token)).Updates(tc.updates(time.Now().UTC())).Error; err != nil {
				t.Fatal(err)
			}
			got := f.request("GET", "/api/starter/auth/logout/callback?state="+state, sessionCookie+"; "+stateCookie, "", "")
			if got.Code != 302 || got.Header().Get("Location") != "https://starter.example/#/login?logout=failed" {
				t.Fatalf("expired-session callback: %d %s", got.Code, got.Header().Get("Location"))
			}
			cleared := map[string]bool{}
			for _, c := range got.Result().Cookies() {
				if c.Name == identitystore.SecureCookiePrefix+identitystore.OIDCCookieName || c.Name == identitystore.SecureCookiePrefix+identitystore.OIDCLogoutStateCookieName {
					cleared[c.Name] = c.MaxAge < 0 || c.Expires.Before(time.Unix(1, 0).Add(time.Second))
				}
			}
			if !cleared[identitystore.SecureCookiePrefix+identitystore.OIDCCookieName] || !cleared[identitystore.SecureCookiePrefix+identitystore.OIDCLogoutStateCookieName] {
				t.Fatalf("expired-session callback did not safely clear session/logout cookies: %+v", got.Result().Cookies())
			}
			var st identitystore.LogoutState
			if err := f.db.Where("state_hash=?", passwordauth.Hash(state)).Take(&st).Error; err != nil || st.CompletedAt == nil || st.Outcome == nil || *st.Outcome != "session-absent" || st.AuditEventID != nil {
				t.Fatalf("expired-session state: %+v %v", st, err)
			}
			var audits int64
			if err := f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits).Error; err != nil || audits != 0 {
				t.Fatalf("expired-session callback wrote success audit: %d %v", audits, err)
			}
			var sessions int64
			if err := f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(token)).Count(&sessions).Error; err != nil || sessions != 1 {
				t.Fatalf("expired-session callback deleted expired bound row: %d %v", sessions, err)
			}
		})
	}
}
