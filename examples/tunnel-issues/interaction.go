package main

import (
	"net/http"
	"time"
)

// This local fixture exchanges a successful target password check for one
// short-lived redirect. It is not an OIDC provider or a source of identity
// for Starter. Only the private page jar has the second half of the binding.
type interaction struct {
	page    links
	state   string
	writer  bool
	expires time.Time
	timer   *time.Timer
}

// Called under a.mu. A new visit to the login page cancels a pending flow.
func (a *app) cancelInteraction(key string) {
	if f, ok := a.pending[key]; ok {
		f.timer.Stop()
		delete(a.pending, key)
	}
}
func (a *app) relay(w http.ResponseWriter, r *http.Request, l links, writer bool) {
	if len(a.pending) >= 8 || value(r, "issues_flow") != "" {
		w.WriteHeader(http.StatusTooManyRequests)
		return
	}
	key, state := token(), token()
	const lifetime = 60 * time.Second
	f := interaction{page: l, state: state, writer: writer, expires: time.Now().Add(lifetime)}
	f.timer = time.AfterFunc(lifetime, func() { a.mu.Lock(); defer a.mu.Unlock(); delete(a.pending, key) })
	a.pending[key] = f
	cookie(w, "issues_pre", "")
	cookie(w, "issues_flow", key)
	http.Redirect(w, r, l.URL("/callback")+"&state="+state, http.StatusSeeOther)
}
func (a *app) callback(w http.ResponseWriter, r *http.Request, l links, now time.Time) {
	key := value(r, "issues_flow")
	f, ok := a.pending[key]
	if !ok || f.page != l || !now.Before(f.expires) || !equal(f.state, r.URL.Query().Get("state")) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	a.cancelInteraction(key)
	cookie(w, "issues_flow", "")
	if len(a.sessions) >= 64 {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	id := token()
	s := session{csrf: token(), writer: f.writer, expires: now.Add(5 * time.Minute)}
	a.sessions[id] = s
	cookie(w, "issues_session", id)
	cookie(w, "issues_csrf", s.csrf)
	http.Redirect(w, r, l.URL("/"), http.StatusSeeOther)
}
