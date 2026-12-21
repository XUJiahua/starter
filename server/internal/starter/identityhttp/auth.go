package identityhttp

import (
	"crypto/subtle"
	"errors"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcauth"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/passwordauth"
	"github.com/gin-gonic/gin"
	"github.com/mojocn/base64Captcha"
	"go.uber.org/zap"
	"golang.org/x/time/rate"
)

type rateEntry struct {
	limiter *rate.Limiter
	seen    time.Time
}
type Limiter struct {
	mu       sync.Mutex
	entries  map[string]rateEntry
	interval time.Duration
	burst    int
	cleaned  time.Time
}

func NewLimiter(interval time.Duration, burst int) *Limiter {
	return &Limiter{entries: map[string]rateEntry{}, interval: interval, burst: burst}
}
func (l *Limiter) allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	if now.Sub(l.cleaned) > time.Minute {
		for k, e := range l.entries {
			if now.Sub(e.seen) > 15*time.Minute {
				delete(l.entries, k)
			}
		}
		l.cleaned = now
	}
	key = passwordauth.Hash(key)
	e, ok := l.entries[key]
	if !ok {
		if len(l.entries) >= 10000 {
			return false
		}
		e = rateEntry{limiter: rate.NewLimiter(rate.Every(l.interval), l.burst)}
	}
	e.seen = now
	l.entries[key] = e
	return e.limiter.AllowN(now, 1)
}
func (l *Limiter) Middleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		p, e := identity.FromContext(c.Request.Context())
		if e != nil {
			respond(c, nil, e)
			return
		}
		if !l.allow(p.Subject) {
			c.AbortWithStatusJSON(429, gin.H{"code": 429, "msg": "操作过于频繁，请稍后重试"})
			return
		}
		c.Next()
	}
}

type AuthOptions struct {
	// OnLogout receives only the hashed canonical reference after commit.
	OnLogout           func(kind, reference string) error
	Admin              *identityadmin.Service
	Local              *passwordauth.Service
	External           *oidcauth.Service
	Mode               string
	AllowLocal, Secure bool
	ControlPlane       bool
	PublicBase         string
	Log                *zap.Logger
}
type Auth struct {
	AuthOptions
	cookie, flowCookie, logoutCookie, origin string
	loginIP, loginUser, publicIP             *Limiter
	attempts                                 captchaAttempts
}

func NewAuth(in AuthOptions) *Auth {
	u, _ := url.Parse(in.PublicBase)
	origin := ""
	if u != nil && u.Host != "" {
		origin = u.Scheme + "://" + u.Host
	}
	cookie, flow, logoutCookie := identitystore.OIDCCookieName, identitystore.OIDCFlowCookieName, identitystore.OIDCLogoutStateCookieName
	if in.ControlPlane {
		cookie, flow, logoutCookie = identitystore.ControlOIDCCookieName, identitystore.ControlOIDCFlowCookieName, identitystore.ControlOIDCLogoutStateCookieName
	}
	if in.Secure {
		cookie = identitystore.SecureCookiePrefix + cookie
		flow = identitystore.SecureCookiePrefix + flow
		logoutCookie = identitystore.SecureCookiePrefix + logoutCookie
	}
	if in.Log == nil {
		in.Log = zap.NewNop()
	}
	return &Auth{AuthOptions: in, cookie: cookie, flowCookie: flow, logoutCookie: logoutCookie, origin: origin, loginIP: NewLimiter(6*time.Second, 10), loginUser: NewLimiter(12*time.Second, 5), publicIP: NewLimiter(2*time.Second, 20), attempts: captchaAttempts{}}
}
func (a *Auth) setCookie(c *gin.Context, name, value string, expiry time.Time) {
	max := int(time.Until(expiry).Seconds())
	if value == "" {
		max = -1
	}
	http.SetCookie(c.Writer, &http.Cookie{Name: name, Value: value, Path: "/", MaxAge: max, Expires: expiry, Secure: a.Secure, HttpOnly: true, SameSite: http.SameSiteLaxMode})
}
func (a *Auth) clear(c *gin.Context, name string) { a.setCookie(c, name, "", time.Unix(1, 0)) }
func (a *Auth) originOK(c *gin.Context) bool {
	return a.origin != "" && subtle.ConstantTimeCompare([]byte(c.GetHeader("Origin")), []byte(a.origin)) == 1
}
func (a *Auth) cookieValue(c *gin.Context, name string) (string, bool) {
	cookies := c.Request.Cookies()
	value := ""
	found := false
	for _, cookie := range cookies {
		if cookie.Name == name {
			if found {
				return "", true
			}
			found = true
			value = cookie.Value
		}
	}
	return value, found
}

// A cookie for the other fixed profile cannot fall back to a local header.
func (a *Auth) foreignProfileCookie(r *http.Request) bool {
	name := identitystore.ControlOIDCCookieName
	if a.ControlPlane {
		name = identitystore.OIDCCookieName
	}
	for _, cookie := range r.Cookies() {
		if cookie.Name == name || cookie.Name == identitystore.SecureCookiePrefix+name {
			return true
		}
	}
	return false
}

// Explicit new SSO login retires ambient cookies for the other fixed profile;
// it never authenticates them or falls back to a local credential.
func (a *Auth) clearForeignProfile(c *gin.Context) {
	names := []string{identitystore.ControlOIDCCookieName, identitystore.ControlOIDCFlowCookieName}
	if a.ControlPlane {
		names = []string{identitystore.OIDCCookieName, identitystore.OIDCFlowCookieName}
	}
	for _, name := range names {
		for _, prefix := range []string{"", identitystore.SecureCookiePrefix} {
			if _, present := a.cookieValue(c, prefix+name); present {
				a.clear(c, prefix+name)
			}
		}
	}
}
func (a *Auth) Authentication(restricted bool) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		ctx := c.Request.Context()
		if a.foreignProfileCookie(c.Request) {
			respond(c, nil, identity.ErrUnauthenticated)
			return
		}
		if cookie, present := a.cookieValue(c, a.cookie); present {
			if c.Request.Method != "GET" && c.Request.Method != "HEAD" && !a.originOK(c) {
				respond(c, nil, access.ErrForbidden)
				return
			}
			verified, _, e := a.External.Authenticate(ctx, cookie)
			if e != nil {
				respond(c, nil, e)
				return
			}
			c.Request = c.Request.WithContext(verified)
		} else {
			verified, _, e := a.Local.Authenticate(ctx, c.GetHeader("x-token"), restricted)
			if e != nil {
				respond(c, nil, e)
				return
			}
			c.Request = c.Request.WithContext(verified)
		}
		c.Next()
	}
}
func (a *Auth) publicRate(c *gin.Context) bool {
	if !a.publicIP.allow(c.ClientIP()) {
		c.AbortWithStatusJSON(429, gin.H{"code": 429, "msg": "请求过于频繁，请稍后重试"})
		return false
	}
	return true
}
func (a *Auth) Register(root *gin.RouterGroup) {
	root.GET("/starter/auth/providers", func(c *gin.Context) {
		if !a.publicRate(c) {
			return
		}
		v, e := a.External.List(c.Request.Context())
		if e != nil {
			respond(c, nil, e)
			return
		}
		respond(c, gin.H{"providers": v, "mode": a.Mode, "allowLocalPasswordLogin": a.AllowLocal}, nil)
	})
	// Existing captcha is supplementary; the rate limiter is always enforced.
	store := base64Captcha.NewMemoryStore(10240, 5*time.Minute)
	root.POST("/base/captcha", func(c *gin.Context) {
		if !a.publicRate(c) {
			return
		}
		if !a.attempts.required(c.ClientIP()) {
			respond(c, gin.H{"captchaId": "", "picPath": "", "captchaLength": 5, "openCaptcha": false}, nil)
			return
		}
		cp := base64Captcha.NewCaptcha(base64Captcha.NewDriverDigit(60, 180, 5, 0.7, 80), store)
		id, img, _, e := cp.Generate()
		if e != nil {
			respond(c, nil, e)
			return
		}
		respond(c, gin.H{"captchaId": id, "picPath": img, "captchaLength": 5, "openCaptcha": true}, nil)
	})
	root.POST("/base/login", func(c *gin.Context) {
		if !a.loginIP.allow(c.ClientIP()) {
			c.AbortWithStatusJSON(429, gin.H{"code": 429, "msg": "登录尝试过于频繁，请稍后重试"})
			return
		}
		var in struct {
			Username    string `json:"username"`
			Password    string `json:"password"`
			CaptchaID   string `json:"captchaId"`
			Captcha     string `json:"captcha"`
			OpenCaptcha bool   `json:"openCaptcha"`
		}
		if !decode(c, &in) {
			return
		}
		if !a.loginUser.allow(strings.ToLower(in.Username)) || (a.attempts.required(c.ClientIP()) && !store.Verify(in.CaptchaID, in.Captcha, true)) {
			a.attempts.record(c.ClientIP(), false)
			a.Log.Warn("starter_login_rejected")
			respond(c, nil, identity.ErrUnauthenticated)
			return
		}
		if _, present := a.cookieValue(c, a.cookie); present || a.foreignProfileCookie(c.Request) {
			respond(c, nil, identity.ErrUnauthenticated)
			return
		}
		result, e := a.Local.Login(c.Request.Context(), in.Username, in.Password)
		if e != nil {
			a.attempts.record(c.ClientIP(), false)
			a.Log.Warn("starter_login_rejected")
			respond(c, nil, e)
			return
		}
		a.attempts.record(c.ClientIP(), true)
		respond(c, result, nil)
	})
	root.GET("/starter/auth/oidc/:provider/login", func(c *gin.Context) {
		if !a.publicRate(c) {
			return
		}
		flow, e := a.External.Start(c.Request.Context(), c.Param("provider"), "login", "")
		if e != nil {
			respond(c, nil, e)
			return
		}
		a.clearForeignProfile(c)
		a.setCookie(c, a.flowCookie, flow.State, flow.ExpiresAt)
		c.Header("Cache-Control", "no-store")
		c.Redirect(http.StatusFound, flow.AuthorizationURL)
	})
	root.GET("/starter/auth/oidc/:provider/callback", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if !a.publicRate(c) {
			return
		}
		stateCookie, _ := a.cookieValue(c, a.flowCookie)
		if c.Query("error") != "" {
			a.clear(c, a.flowCookie)
			c.Redirect(http.StatusFound, a.origin+"/#/login?external=failed")
			return
		}
		result, e := a.External.Callback(c.Request.Context(), c.Param("provider"), c.Query("state"), stateCookie, c.Query("code"))
		if e != nil {
			a.clear(c, a.flowCookie)
			a.Log.Warn("starter_oidc_callback_rejected")
			c.Redirect(http.StatusFound, a.origin+"/#/login?external=failed")
			return
		}
		if result.LinkPending {
			c.Redirect(http.StatusFound, a.origin+"/#/starter/account?link=ready")
			return
		}
		a.clear(c, a.flowCookie)
		a.clearForeignProfile(c)
		a.setCookie(c, a.cookie, result.Token, result.AbsoluteExpiresAt)
		c.Redirect(http.StatusFound, a.origin+"/#/starter")
	})
	root.POST("/starter/auth/logout", func(c *gin.Context) {
		kind, reference := "local", ""
		if a.foreignProfileCookie(c.Request) {
			a.clearForeignProfile(c)
			respond(c, nil, identity.ErrUnauthenticated)
			return
		}
		if raw, present := a.cookieValue(c, a.cookie); present {
			if !a.originOK(c) {
				respond(c, nil, access.ErrForbidden)
				return
			}
			kind, reference = "oidc", passwordauth.Hash(raw)
			if e := a.External.Logout(c.Request.Context(), raw); e != nil {
				respond(c, nil, e)
				return
			}
		} else {
			reference = passwordauth.Hash(c.GetHeader("x-token"))
			if e := a.Local.Logout(c.Request.Context(), c.GetHeader("x-token")); e != nil {
				respond(c, nil, e)
				return
			}
		}
		if a.OnLogout != nil && a.OnLogout(kind, reference) != nil {
			// Canonical logout is committed. Page secrets have already been
			// removed. A failed quota cleanup cannot undo the logout.
			a.Log.Warn("starter_logout_cleanup_failed")
		}
		a.clear(c, a.cookie)
		a.clear(c, a.flowCookie)
		respond(c, nil, nil)
	})
	root.POST("/starter/auth/logout/unified", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		if !a.originOK(c) {
			respond(c, nil, access.ErrForbidden)
			return
		}
		if c.Request.URL.RawQuery != "" {
			respond(c, nil, access.ErrInvalid)
			return
		}
		body, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, 1))
		if err != nil || len(body) != 0 {
			respond(c, nil, access.ErrInvalid)
			return
		}
		if a.foreignProfileCookie(c.Request) {
			a.clearForeignProfile(c)
			respond(c, nil, identity.ErrUnauthenticated)
			return
		}
		raw, present := a.cookieValue(c, a.cookie)
		if !present {
			respond(c, nil, identity.ErrUnauthenticated)
			return
		}
		target, e := a.External.BeginUnifiedLogout(c.Request.Context(), raw)
		if e != nil {
			if errors.Is(e, identity.ErrUnauthenticated) || errors.Is(e, oidcclient.ErrUnauthenticated) {
				a.clear(c, a.cookie)
				a.clear(c, a.flowCookie)
			}
			respond(c, nil, e)
			return
		}
		a.setCookie(c, a.logoutCookie, target.State, target.ExpiresAt)
		respond(c, gin.H{"redirectUrl": target.RedirectURL, "issuedAt": target.IssuedAt, "expiresAt": target.ExpiresAt}, nil)
	})
	root.GET("/starter/auth/logout/callback", func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		failed := func() {
			a.clear(c, a.logoutCookie)
			c.Redirect(http.StatusFound, a.origin+"/#/login?logout=failed")
		}
		if len(c.Request.URL.RawQuery) > 512 {
			failed()
			return
		}
		query, err := url.ParseQuery(c.Request.URL.RawQuery)
		if err != nil || len(query) != 1 || len(query["state"]) != 1 {
			failed()
			return
		}
		state := query["state"][0]
		if len(state) < 16 || len(state) > 64 {
			failed()
			return
		}
		stateCookieCount := 0
		sessionCookieCount := 0
		stateCookie, sessionCookie := "", ""
		for _, cookie := range c.Request.Cookies() {
			switch cookie.Name {
			case a.logoutCookie:
				stateCookieCount++
				stateCookie = cookie.Value
			case a.cookie:
				sessionCookieCount++
				sessionCookie = cookie.Value
			}
		}
		if stateCookieCount != 1 || len(stateCookie) < 16 || len(stateCookie) > 64 || sessionCookieCount > 1 || len(sessionCookie) > 512 {
			failed()
			return
		}
		if sessionCookieCount == 1 && sessionCookie == "" {
			failed()
			return
		}
		a.clear(c, a.logoutCookie)
		e := a.External.CompleteUnifiedLogout(c.Request.Context(), sessionCookie, state, stateCookie)
		if e == nil {
			a.clear(c, a.cookie)
			a.clear(c, a.flowCookie)
			c.Redirect(http.StatusFound, a.origin+"/#/login?loggedOut=1")
			return
		}
		// Only a server-validated session-absent cleanup clears a stale local
		// session cookie; mismatch/consumed/invalid callbacks never touch a
		// current or newly created session cookie.
		if errors.Is(e, oidcauth.ErrLogoutSessionAbsent) {
			a.clear(c, a.cookie)
			a.clear(c, a.flowCookie)
		}
		c.Redirect(http.StatusFound, a.origin+"/#/login?logout=failed")
	})
	password := root.Group("/starter/auth")
	password.Use(a.Authentication(true))
	password.POST("/change-password", func(c *gin.Context) {
		var in struct {
			CurrentPassword string `json:"currentPassword"`
			NewPassword     string `json:"newPassword"`
		}
		if !decode(c, &in) {
			return
		}
		respond(c, nil, a.Local.ChangePassword(c.Request.Context(), in.CurrentPassword, in.NewPassword))
	})
	account := root.Group("/starter/account")
	account.Use(a.Authentication(false))
	account.GET("", func(c *gin.Context) { v, e := a.Admin.Self(c.Request.Context()); respond(c, v, e) })
	account.POST("/external-login", func(c *gin.Context) {
		if !a.originOK(c) {
			respond(c, nil, access.ErrForbidden)
			return
		}
		var in struct {
			ProviderID string `json:"providerId"`
			Password   string `json:"password"`
		}
		if !decode(c, &in) {
			return
		}
		if !a.loginUser.allow(identity.Authentication(c.Request.Context()).SessionHash) {
			c.AbortWithStatusJSON(429, gin.H{"code": 429, "msg": "验证过于频繁，请稍后重试"})
			return
		}
		flow, e := a.External.Start(c.Request.Context(), in.ProviderID, "link", in.Password)
		if e != nil {
			respond(c, nil, e)
			return
		}
		a.setCookie(c, a.flowCookie, flow.State, flow.ExpiresAt)
		respond(c, gin.H{"authorizationUrl": flow.AuthorizationURL}, nil)
	})
	account.POST("/external-login/complete", func(c *gin.Context) {
		if !a.originOK(c) {
			respond(c, nil, access.ErrForbidden)
			return
		}
		cookie, _ := a.cookieValue(c, a.flowCookie)
		e := a.External.Complete(c.Request.Context(), cookie)
		if e == nil {
			a.clear(c, a.flowCookie)
		}
		respond(c, nil, e)
	})
}
