package tunnel

import (
	"net/http"
	"net/url"
	"time"
)

type sharedProxyKey struct{}
type sharedProxy struct {
	store *pageStore
	page  *pageContext
}

func (p sharedProxy) attach(r *http.Request) {
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	r.Header.Del("Referer")
	r.Trailer = nil
	for _, c := range p.page.jar {
		if time.Now().Before(c.Expires) {
			r.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
		}
	}
}
func (p sharedProxy) receive(response *http.Response) error {
	h := response.Header
	raw := h.Values("Set-Cookie")
	h.Del("Set-Cookie")
	h.Del("Clear-Site-Data")
	h.Del("Refresh")
	h.Del("Link")
	h.Del("Service-Worker-Allowed")
	h.Set("Referrer-Policy", "same-origin")
	h.Set("Cache-Control", "no-store")
	if len(response.Trailer) != 0 || len(raw) > 8 || len(h.Values("Location")) > 1 {
		return ErrGatewayAuthentication
	}
	if loc := h.Get("Location"); loc != "" {
		u, err := url.Parse(loc)
		if err != nil || u.Path != "/" || u.IsAbs() || u.Host != "" || u.RawPath != "" || u.Fragment != "" || u.Query().Get("ctx") != p.page.id || u.Query().Get("deployment") != p.page.binding.deployment {
			return ErrGatewayAuthentication
		}
	}
	p.store.mu.Lock()
	defer p.store.mu.Unlock()
	now := time.Now()
	if p.page.token == "" || !now.Before(p.page.binding.expires) {
		return ErrGatewayAuthentication
	}
	jar := map[string]http.Cookie{}
	for k, c := range p.page.jar {
		if c.Expires.After(now) {
			jar[k] = c
		}
	}
	for _, line := range raw {
		c, err := http.ParseSetCookie(line)
		if err != nil || c.Valid() != nil || c.Path != "/" || c.Domain != "" || !c.Secure || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || len(c.Unparsed) != 0 || c.Partitioned || c.Quoted {
			return ErrGatewayAuthentication
		}
		switch c.Name {
		case "issues_session", "issues_csrf", "issues_pre", "issues_flow":
		default:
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
		p.store.removeLocked(p.page)
	}
	return nil
}
