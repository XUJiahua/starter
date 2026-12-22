package identityhttp

import (
	"context"
	"net/http/httptest"
	"testing"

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

func TestFixedProfileCookiesNeverSelectLocalFallback(t *testing.T) {
	db := testutil.Open(t)
	ctx := context.Background()
	if e := migrate.Install(ctx, db); e != nil {
		t.Fatal(e)
	}
	admin := identityadmin.New(db, access.CoreCatalog(), "local", true)
	_, e := admin.Init(ctx, identityadmin.AccountInput{Username: "profile.admin", TemporaryPassword: "temporary-profile-pass-123!", Reason: "profile test"})
	if e != nil {
		t.Fatal(e)
	}
	local := passwordauth.New(db, true)
	restricted, e := local.Login(ctx, "profile.admin", "temporary-profile-pass-123!")
	if e != nil {
		t.Fatal(e)
	}
	restrictedContext, _, e := local.Authenticate(ctx, restricted.Token, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = local.ChangePassword(restrictedContext, "temporary-profile-pass-123!", "formal-profile-pass-456!"); e != nil {
		t.Fatal(e)
	}
	login, e := local.Login(ctx, "profile.admin", "formal-profile-pass-456!")
	if e != nil {
		t.Fatal(e)
	}
	ps, e := providers.New(admin, nil, oidchttp.Policy{Development: true})
	if e != nil {
		t.Fatal(e)
	}
	for _, control := range []bool{false, true} {
		external, e := oidcauth.New(oidcauth.Options{Admin: admin, Providers: ps, Mode: "local", ControlPlane: control})
		if e != nil {
			t.Fatal(e)
		}
		auth := NewAuth(AuthOptions{Admin: admin, Local: local, External: external, Mode: "local", AllowLocal: true, Secure: true, ControlPlane: control, PublicBase: "https://profile.test/api"})
		engine := gin.New()
		root := engine.Group("/api")
		auth.Register(root)
		root.GET("/protected", auth.Authentication(false), func(c *gin.Context) { c.Status(204) })
		request := func(method, path, cookie string) int {
			r := httptest.NewRequest(method, path, nil)
			r.Header.Set("x-token", login.Token)
			r.Header.Set("Origin", "https://profile.test")
			if cookie != "" {
				r.Header.Set("Cookie", cookie)
			}
			w := httptest.NewRecorder()
			engine.ServeHTTP(w, r)
			return w.Code
		}
		own, foreign := identitystore.OIDCCookieName, identitystore.ControlOIDCCookieName
		if control {
			own, foreign = foreign, own
		}
		own = identitystore.SecureCookiePrefix + own
		for _, cookie := range []string{own + "=", own + "=invalid", own + "=one; " + own + "=two", foreign + "=", identitystore.SecureCookiePrefix + foreign + "=invalid"} {
			if got := request("GET", "/api/protected", cookie); got != 401 {
				t.Fatalf("profile cookie fell back: %d", got)
			}
		}
		if got := request("POST", "/api/starter/auth/logout", identitystore.SecureCookiePrefix+foreign+"=invalid"); got != 401 {
			t.Fatalf("foreign profile logout accepted: %d", got)
		}
		if got := request("GET", "/api/protected", ""); got != 204 {
			t.Fatalf("foreign logout revoked local credential: %d", got)
		}
	}
}
