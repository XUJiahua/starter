package identityhttp

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/oidcauth"
	"github.com/XUJiahua/starter/server/internal/starter/oidchttp"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/XUJiahua/starter/server/internal/starter/providers"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/gin-gonic/gin"
)

func TestCookiePrecedenceOriginAndRestrictedBoundary(t *testing.T) {
	db := testutil.Open(t)
	if e := migrate.Install(context.Background(), db); e != nil {
		t.Fatal(e)
	}
	admin := identityadmin.New(db, access.CoreCatalog(), "local", true)
	_, e := admin.Init(context.Background(), identityadmin.AccountInput{Username: "admin.test", TemporaryPassword: "temporary-test-password-123!", Reason: "test initialization"})
	if e != nil {
		t.Fatal(e)
	}
	local := passwordauth.New(db, true)
	restricted, e := local.Login(context.Background(), "admin.test", "temporary-test-password-123!")
	if e != nil {
		t.Fatal(e)
	}
	ps, e := providers.New(admin, nil, oidchttp.Policy{Development: true})
	if e != nil {
		t.Fatal(e)
	}
	external, e := oidcauth.New(oidcauth.Options{Admin: admin, Providers: ps, Mode: "local"})
	if e != nil {
		t.Fatal(e)
	}
	auth := NewAuth(AuthOptions{Admin: admin, Local: local, External: external, Mode: "local", AllowLocal: true, Secure: true, PublicBase: "https://starter.example/api"})
	gin.SetMode(gin.TestMode)
	r := gin.New()
	root := r.Group("/api")
	auth.Register(root)
	root.GET("/protected", auth.Authentication(false), func(c *gin.Context) { c.Status(204) })
	root.POST("/protected", auth.Authentication(false), func(c *gin.Context) { c.Status(204) })
	request := func(method, path, token, cookie, origin, body string, conditions ...string) *httptest.ResponseRecorder {
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		if token != "" {
			req.Header.Set("x-token", token)
		}
		if cookie != "" {
			req.Header.Set("Cookie", cookie)
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		for _, value := range conditions {
			req.Header.Add("If-Account-Match", value)
		}
		out := httptest.NewRecorder()
		r.ServeHTTP(out, req)
		return out
	}
	if got := request("GET", "/api/protected", restricted.Token, "", "", ""); got.Code != 401 {
		t.Fatal("temporary session escaped restriction", got.Code)
	}
	if got := request("POST", "/api/starter/auth/change-password", restricted.Token, "", "", "{}", "oidc:gva:"+restricted.AccountID); got.Code != 412 {
		t.Fatal("wrong method accepted on first password change", got.Code)
	}
	change := request("POST", "/api/starter/auth/change-password", restricted.Token, "", "", `{"currentPassword":"temporary-test-password-123!","newPassword":"formal-test-password-456!"}`, "local:gva:"+restricted.AccountID)
	if change.Code != 200 {
		t.Fatal(change.Code, change.Body.String())
	}
	formal, e := local.Login(context.Background(), "admin.test", "formal-test-password-456!")
	if e != nil {
		t.Fatal(e)
	}
	if got := request("GET", "/api/protected", formal.Token, "", "", ""); got.Code != 204 {
		t.Fatal(got.Code)
	}
	for _, attempt := range []struct{ body, code string }{
		{`{"currentPassword":"wrong-password-value","newPassword":"different-password-123!"}`, "invalid_current_password"},
		{`{"currentPassword":"formal-test-password-456!","newPassword":"formal-test-password-456!"}`, "password_unchanged"},
	} {
		got := request("POST", "/api/starter/auth/change-password", formal.Token, "", "", attempt.body)
		if got.Code != 400 || !strings.Contains(got.Body.String(), `"identityCode":"`+attempt.code+`"`) {
			t.Fatal("input error contract", got.Code, got.Body.String())
		}
		if live := request("GET", "/api/protected", formal.Token, "", "", ""); live.Code != 204 {
			t.Fatal("input error lost session", live.Code)
		}
	}
	for _, cookie := range []string{identitystore.SecureCookiePrefix + identitystore.OIDCCookieName + "=invalid", identitystore.SecureCookiePrefix + identitystore.OIDCCookieName + "=", identitystore.SecureCookiePrefix + identitystore.OIDCCookieName + "=one; " + identitystore.SecureCookiePrefix + identitystore.OIDCCookieName + "=two"} {
		if got := request("GET", "/api/protected", formal.Token, cookie, "", "", "wrong"); got.Code != 401 {
			t.Fatal("precondition ran before cookie authentication", got.Code)
		}
		if got := request("POST", "/api/protected", formal.Token, cookie, "", "", "wrong"); got.Code != 403 {
			t.Fatal("precondition ran before Origin check", got.Code)
		}
		if got := request("GET", "/api/protected", formal.Token, cookie, "", ""); got.Code != 401 {
			t.Fatal("external cookie fell back to header", got.Code)
		}
		for _, origin := range []string{"", "https://evil.example", "https://starter.example.evil"} {
			if got := request("POST", "/api/protected", formal.Token, cookie, origin, ""); got.Code != 403 {
				t.Fatal("cookie mutation bypassed Origin", got.Code)
			}
			if got := request("POST", "/api/starter/auth/logout", formal.Token, cookie, origin, ""); got.Code != 403 {
				t.Fatal("logout bypassed Origin", got.Code)
			}
		}
	}
	if got := request("GET", "/api/protected", "", "x-token="+formal.Token, "", ""); got.Code != 401 {
		t.Fatal("ambient local cookie accepted", got.Code)
	}
	if got := request("GET", "/api/protected", "external.jwt.token", "", "", ""); got.Code != 401 {
		t.Fatal("direct external token accepted", got.Code)
	}
	logout := request("POST", "/api/starter/auth/logout", formal.Token, identitystore.SecureCookiePrefix+identitystore.OIDCCookieName+"=invalid", "https://starter.example", "")
	if logout.Code != 200 {
		t.Fatal(logout.Code, logout.Body.String())
	}
	for _, cookie := range logout.Result().Cookies() {
		if !cookie.Secure || !cookie.HttpOnly || cookie.SameSite != http.SameSiteLaxMode || cookie.Path != "/" || cookie.Domain != "" || cookie.MaxAge != -1 {
			t.Fatal("unsafe cookie", cookie.Name)
		}
	}
	// Logging out the invalid external cookie must not revoke the valid local
	// header through a fallback path. That credential needs an explicit logout.
	if got := request("GET", "/api/protected", formal.Token, "", "", ""); got.Code != 204 {
		t.Fatal("invalid cookie selected local logout", got.Code)
	}
	const logoutPath = "/api/starter/auth/logout"
	condition := "local:gva:" + formal.AccountID
	for _, mismatch := range [][]string{{"oidc:gva:" + formal.AccountID}, {""}, {condition, condition}} {
		out := request("POST", logoutPath, formal.Token, "", "", "", mismatch...)
		if out.Code != 412 || out.Header().Get("Set-Cookie") != "" || !strings.Contains(out.Body.String(), "account_changed") {
			t.Fatal("conditional logout changed or accepted the wrong session", out.Code)
		}
	}
	if got := request("GET", "/api/protected", formal.Token, "", "", "", condition); got.Code != 204 {
		t.Fatal("mismatch revoked local login")
	}
	for i := 0; i < 2; i++ {
		if got := request("POST", logoutPath, formal.Token, "", "", "", condition); got.Code != 200 {
			t.Fatal("conditional cleanup should be idempotent", got.Code)
		}
	}
	if got := request("GET", "/api/protected", formal.Token, "", "", "", condition); got.Code != 401 {
		t.Fatal("confirmed logout did not revoke local login")
	}

}

func TestCaptchaAndRateBudgetsAreServerOwnedAndBounded(t *testing.T) {
	var attempts captchaAttempts
	for i := 0; i < 5; i++ {
		if attempts.required("test-ip") {
			t.Fatal("captcha too early")
		}
		attempts.record("test-ip", false)
	}
	if !attempts.required("test-ip") {
		t.Fatal("captcha not required after failed attempts")
	}
	attempts.record("test-ip", true)
	if attempts.required("test-ip") {
		t.Fatal("successful authentication did not reset captcha")
	}
	l := NewLimiter(time.Hour, 2)
	if !l.allow("secret-value") || !l.allow("secret-value") || l.allow("secret-value") {
		t.Fatal("limiter did not enforce budget")
	}
	if _, exists := l.entries["secret-value"]; exists {
		t.Fatal("raw identifier retained in limiter")
	}
	if !l.allow("different") {
		t.Fatal("unrelated caller inherited budget")
	}
	for i := len(l.entries); i < 10000; i++ {
		l.entries[string(rune(i))] = rateEntry{seen: time.Now()}
	}
	if l.allow("new-key-after-saturation") {
		t.Fatal("unbounded limiter allocation")
	}
}
