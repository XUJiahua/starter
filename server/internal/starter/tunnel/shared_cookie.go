package tunnel

import (
	"net/http"
	"strings"
	"time"
)

const pageCookiePrefix = "__Host-starter_page_"

// These cookies prove possession of an already server-owned page, never identity.
// Parse the reserved namespace strictly instead of silently ignoring malformed
// Cookie pairs, duplicates, or quoted values. Existing page capacity bounds it.
func pageProofCookies(r *http.Request) (map[string]string, error) {
	proofs := make(map[string]string)
	size := 0
	for _, line := range r.Header.Values("Cookie") {
		for _, part := range strings.Split(line, ";") {
			part = strings.TrimSpace(part)
			if !strings.HasPrefix(part, pageCookiePrefix) {
				continue
			}
			name, value, ok := strings.Cut(part, "=")
			id := strings.TrimPrefix(name, pageCookiePrefix)
			size += len(part)
			if !ok || !validToken(id) || !validToken(value) || proofs[id] != "" || len(proofs) >= 32 || size > 8192 {
				return nil, ErrGatewayAuthentication
			}
			proofs[id] = value
		}
	}
	return proofs, nil
}
func expiredPageCookie(id string) *http.Cookie {
	return &http.Cookie{Name: pageCookiePrefix + id, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode}
}
func (m *Module) setPageProof(w http.ResponseWriter, r *http.Request, p *pageContext) {
	proofs, _ := pageProofCookies(r) // Validated before the entry transaction.
	m.pages.mu.Lock()
	for id := range proofs {
		if m.pages.pages[id] == nil {
			http.SetCookie(w, expiredPageCookie(id))
		}
	}
	expiry := p.binding.expires
	m.pages.mu.Unlock()
	// Browser expiry cannot extend server lifetime; no implicit renewal.
	age := int(time.Until(expiry) / time.Second)
	if age < 1 {
		age = -1
	}
	http.SetCookie(w, &http.Cookie{Name: pageCookiePrefix + p.id, Value: p.browserProof, Path: "/", MaxAge: age, Expires: expiry, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}
