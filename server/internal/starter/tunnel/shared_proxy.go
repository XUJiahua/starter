package tunnel

import (
	"net/http"
	"net/http/httptrace"
	"net/textproto"
	"net/url"
	"time"

	"gorm.io/gorm"
)

// ReverseProxy relays informational headers before ModifyResponse, and
// net/http can populate undeclared trailers after body EOF. The example
// uses neither channel. Keep both outside the browser response.
type issuesTransport struct{ transport http.RoundTripper }

func (t issuesTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	trace := &httptrace.ClientTrace{Got1xxResponse: func(_ int, h textproto.MIMEHeader) error { clear(h); return nil }}
	res, err := t.transport.RoundTrip(r.WithContext(httptrace.WithClientTrace(r.Context(), trace)))
	if err != nil {
		return nil, err
	}
	copy := *res
	if len(copy.Trailer) == 0 {
		copy.Trailer = nil
	}
	return &copy, nil
}

type sharedProxyKey struct{}
type sharedProxy struct {
	store *pageStore
	page  *pageContext
	db    *gorm.DB
	build string
}

func (p sharedProxy) attach(r *http.Request) {
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	for k := range r.Header {
		switch http.CanonicalHeaderKey(k) {
		case "Accept", "Content-Type", "Origin", "X-Issues-Csrf", "Connection", "Upgrade", "Sec-Websocket-Key", "Sec-Websocket-Version", "Sec-Websocket-Extensions":
		default:
			delete(r.Header, k)
		}
	}
	if !p.store.activeLocked(p.page) {
		return
	}
	r.Header.Set("X-Starter-Issues-Script", issuesScriptPath)
	r.Trailer = nil
	for _, c := range p.page.jar {
		if time.Now().Before(c.Expires) {
			r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
}
func (p sharedProxy) receive(response *http.Response) (result error) {
	h := response.Header
	if p.build == "" || len(h.Values("X-Issues-Tenant")) != 1 || h.Get("X-Issues-Tenant") != p.page.binding.tenant || len(h.Values("X-Issues-Build")) != 1 || h.Get("X-Issues-Build") != p.build {
		return ErrGatewayAuthentication
	}
	raw := h.Values("Set-Cookie")
	for k := range h {
		switch http.CanonicalHeaderKey(k) {
		case "Content-Type", "Content-Length", "Content-Disposition", "Content-Security-Policy", "X-Issues-Sha256", "Location", "Connection", "Upgrade", "Sec-Websocket-Accept":
		default:
			delete(h, k)
		}
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
	if len(response.Trailer) != 0 || len(raw) > 8 || len(h.Values("Location")) > 1 {
		return ErrGatewayAuthentication
	}
	if (response.StatusCode >= 300 && response.StatusCode < 400) != (h.Get("Location") != "") {
		return ErrGatewayAuthentication
	}
	if loc := h.Get("Location"); loc != "" {
		u, err := url.Parse(loc)
		if err != nil || response.StatusCode != http.StatusSeeOther || loc != u.RequestURI() {
			return ErrGatewayAuthentication
		}
		q, ok := issuesRequest("GET", u)
		if !ok || (u.Path != "/" && (u.Path != "/callback" || response.Request.URL.Path != "/relay")) || q.Get("ctx") != p.page.id || q.Get("deployment") != p.page.binding.deployment {
			return ErrGatewayAuthentication
		}
	}
	p.store.mu.Lock()
	var retired string
	defer func() {
		p.store.mu.Unlock()
		if retired != "" {
			result = retireSessions(p.db, []string{retired})
		}
	}()
	now := time.Now()
	if !p.store.activeLocked(p.page) {
		return ErrGatewayAuthentication
	}
	jar := map[string]http.Cookie{}
	for k, c := range p.page.jar {
		if c.Expires.After(now) {
			jar[k] = c
		}
	}
	seen := map[string]bool{}
	for _, line := range raw {
		c, err := http.ParseSetCookie(line)
		if err != nil || seen[c.Name] || len(line) > 512 || c.String() != line || c.Valid() != nil || c.Path != "/" || c.Domain != "" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || len(c.Unparsed) != 0 || c.Partitioned || c.Quoted {
			return ErrGatewayAuthentication
		}
		seen[c.Name] = true
		switch c.Name {
		case "issues_session", "issues_csrf", "issues_pre", "issues_flow":
		default:
			return ErrGatewayAuthentication
		}
		if c.MaxAge < 0 && c.Value != "" {
			return ErrGatewayAuthentication
		}
		if c.MaxAge < 0 || !c.Expires.IsZero() && !c.Expires.After(now) {
			delete(jar, c.Name)
			continue
		}
		if !validToken(c.Value) || c.MaxAge > 300 {
			return ErrGatewayAuthentication
		}
		expiry := p.page.binding.expires
		if c.MaxAge > 0 {
			expiry = minTime(expiry, now.Add(time.Duration(c.MaxAge)*time.Second))
		}
		if !c.Expires.IsZero() {
			expiry = minTime(expiry, c.Expires)
		}
		jar[c.Name] = http.Cookie{Name: c.Name, Value: c.Value, Expires: expiry}
	}
	size := 0
	for _, c := range jar {
		size += len(c.Name) + len(c.Value) + 2
	}
	if len(jar) > 8 || size > 8192 {
		return ErrCapacity
	}
	p.page.jar = jar
	if response.Request.URL.Path == "/logout" && response.StatusCode == http.StatusOK {
		retired = tokenHash("gateway", p.page.token)
		p.store.removeLocked(p.page)
		h.Add("Set-Cookie", expiredPageCookie(p.page.id).String())
	}
	return nil
}
