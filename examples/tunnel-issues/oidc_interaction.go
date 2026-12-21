package main

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"golang.org/x/oauth2"
)

// Claimed flows remain in the same bounded map. Pointer identity supplies the
// RP generation, so reinit invalidates network results without tombstones.
type nativeAttempt struct {
	key, state, nonce, verifier string
	page                        links
	expires                     time.Time
	claimed                     bool
	timer                       *time.Timer
	generation                  uint64
}

func (n *nativeOIDC) removeLocked(l links, f *nativeAttempt) {
	if n.flows[l] != f {
		return
	}
	f.timer.Stop()
	delete(n.flows, l)
}

func (n *nativeOIDC) cancel(r *http.Request, l links) {
	n.mu.Lock()
	defer n.mu.Unlock()
	f := n.flows[l]
	if f != nil && equal(f.key, value(r, "issues_flow")) {
		n.removeLocked(l, f)
	}
}

func (n *nativeOIDC) begin(a *app, w http.ResponseWriter, r *http.Request, l links) {
	generation, expires, err := nativeGatewayAttempt(r)
	if err != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	if len(r.PostForm) != 1 || len(r.PostForm["csrf"]) != 1 || !equal(value(r, "issues_pre"), r.PostForm.Get("csrf")) {
		a.rejectForm(w, l, http.StatusForbidden, "登录未开始，请重新打开本页后再试。")
		return
	}
	a.mu.Lock()
	_, signedIn := a.sessions[value(r, "issues_session")]
	a.mu.Unlock()
	if signedIn {
		a.rejectForm(w, l, http.StatusForbidden, "当前页面已登录，请先退出应用。")
		return
	}
	n.mu.Lock()
	if old := n.flows[l]; old != nil {
		if generation <= old.generation {
			n.mu.Unlock()
			w.WriteHeader(http.StatusConflict)
			return
		}
		n.removeLocked(l, old)
	}
	if len(n.flows) >= 8 {
		n.mu.Unlock()
		a.rejectForm(w, l, http.StatusTooManyRequests, "登录正在处理中，请稍后重新开始。")
		return
	}
	f := &nativeAttempt{key: token(), state: token(), nonce: token(), verifier: oauth2.GenerateVerifier(), page: l, expires: expires, generation: generation}
	f.timer = time.AfterFunc(time.Until(expires), func() {
		n.mu.Lock()
		defer n.mu.Unlock()
		if n.flows[l] == f {
			delete(n.flows, l)
		}
	})
	n.flows[l] = f
	n.mu.Unlock()
	cookie(w, "issues_pre", "")
	cookie(w, "issues_flow", f.key)
	redirect := n.oauth.AuthCodeURL(f.state, oauth2.SetAuthURLParam("nonce", f.nonce), oauth2.S256ChallengeOption(f.verifier))
	http.Redirect(w, r, redirect, http.StatusSeeOther)
}

func (n *nativeOIDC) callback(a *app, w http.ResponseWriter, r *http.Request, l links) {
	generation, expires, attemptErr := nativeGatewayAttempt(r)
	if attemptErr != nil {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	q := r.URL.Query()
	for key, values := range q {
		if len(values) != 1 {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		switch key {
		case "ctx", "deployment", "state", "code", "iss", "session_state", "error":
		default:
			w.WriteHeader(http.StatusBadRequest)
			return
		}
	}
	if len(r.URL.RawQuery) > 8192 || q.Get("state") == "" || (q.Get("code") == "") == (q.Get("error") == "") || q.Get("iss") != "" && q.Get("iss") != n.config.Issuer {
		w.WriteHeader(http.StatusBadRequest)
		return
	}
	n.mu.Lock()
	f := n.flows[l]
	now := time.Now()
	if f == nil || f.generation != generation || !f.expires.Equal(expires) || f.claimed || !now.Before(f.expires) || !equal(f.key, value(r, "issues_flow")) || !equal(f.state, q.Get("state")) {
		n.mu.Unlock()
		a.rejectForm(w, l, http.StatusForbidden, "登录已失效，请重新打开本页。")
		return
	}
	f.claimed = true
	n.mu.Unlock()
	ctx, cancel := context.WithDeadline(r.Context(), f.expires)
	defer cancel()
	var external externalSession
	var expiry time.Time
	var err error
	if q.Get("error") != "" {
		err = errNativeOIDC
	} else {
		external, expiry, err = n.exchange(ctx, f, q.Get("code"))
	}
	n.mu.Lock()
	if n.flows[l] != f || !time.Now().Before(f.expires) || ctx.Err() != nil {
		n.mu.Unlock()
		a.rejectForm(w, l, http.StatusForbidden, "登录已失效，请重新打开本页。")
		return
	}
	n.removeLocked(l, f)
	if err != nil {
		n.mu.Unlock()
		cookie(w, "issues_flow", "")
		status := http.StatusForbidden
		if errors.Is(err, errNativeUnavailable) {
			status = http.StatusServiceUnavailable
		}
		a.rejectForm(w, l, status, "登录未完成，请返回本页后重新开始。")
		return
	}
	a.mu.Lock()
	if len(a.sessions) >= 64 || !time.Now().Before(expiry) || ctx.Err() != nil {
		a.mu.Unlock()
		n.mu.Unlock()
		cookie(w, "issues_flow", "")
		a.rejectForm(w, l, http.StatusServiceUnavailable, "登录未完成，请稍后重新开始。")
		return
	}
	id := token()
	s := session{csrf: token(), writer: n.config.Subjects[external.subject], expires: expiry, external: &external}
	a.sessions[id] = s
	a.mu.Unlock()
	n.mu.Unlock()
	cookie(w, "issues_flow", "")
	cookie(w, "issues_session", id)
	cookie(w, "issues_csrf", s.csrf)
	http.Redirect(w, r, l.URL("/"), http.StatusSeeOther)
}

// This header is gateway-generated ordering metadata, never user identity or
// target authorization. The gateway strips caller copies before adding it.
func nativeGatewayAttempt(r *http.Request) (uint64, time.Time, error) {
	values := r.Header.Values("X-Starter-Issues-OIDC-Attempt")
	if len(values) != 1 || len(values[0]) > 64 {
		return 0, time.Time{}, errNativeOIDC
	}
	g, d, ok := strings.Cut(values[0], ";")
	generation, e := strconv.ParseUint(g, 10, 64)
	micros, f := strconv.ParseInt(d, 10, 64)
	if !ok || e != nil || f != nil || generation == 0 || strconv.FormatUint(generation, 10) != g || strconv.FormatInt(micros, 10) != d {
		return 0, time.Time{}, errNativeOIDC
	}
	expires := time.UnixMicro(micros).UTC()
	now := time.Now()
	if !now.Before(expires) || expires.After(now.Add(time.Minute)) {
		return 0, time.Time{}, errNativeOIDC
	}
	return generation, expires, nil
}

// The caller holds no app mutex during network work. An outage rejects this
// request without treating unavailability as definite evidence of user logout.
func (n *nativeOIDC) live(a *app, w http.ResponseWriter, r *http.Request) bool {
	id := value(r, "issues_session")
	a.mu.Lock()
	s, ok := a.sessions[id]
	a.mu.Unlock()
	if !ok || !equal(s.csrf, value(r, "issues_csrf")) {
		return true
	}
	if !time.Now().Before(s.expires) || s.external == nil {
		a.mu.Lock()
		delete(a.sessions, id)
		a.mu.Unlock()
		cookie(w, "issues_session", "")
		cookie(w, "issues_csrf", "")
		return true
	}
	_, err := n.check(r.Context(), *s.external)
	if errors.Is(err, errNativeUnavailable) {
		http.Error(w, "authentication unavailable", http.StatusServiceUnavailable)
		return false
	}
	if err != nil {
		a.mu.Lock()
		delete(a.sessions, id)
		a.mu.Unlock()
		cookie(w, "issues_session", "")
		cookie(w, "issues_csrf", "")
	}
	return true
}
