package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

func (a *app) submit(t *testing.T, path, body string, cookies []*http.Cookie, status int) *http.Response {
	t.Helper()
	method := http.MethodPost
	if body == "" {
		method = http.MethodGet
	}
	r := httptest.NewRequest(method, a.origin+path, strings.NewReader(body))
	r.Header.Set("Origin", a.origin)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	for _, c := range cookies {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != status {
		t.Fatalf("%s %s: got %d, want %d", method, r.URL.Path, w.Code, status)
	}
	return w.Result()
}

func TestNativeFormRejectsExtraAndRepeatedFields(t *testing.T) {
	for _, tc := range []struct{ path, body, extra string }{
		{"/relay", "csrf=c&password=valid", "title=x"},
		{"/issues", "csrf=c&title=new", "id=2"},
		{"/status", "csrf=c&id=1&version=1", "title=x"},
		{"/delete", "csrf=c&id=1&version=1", "unknown="},
		{"/logout", "csrf=c", "version=1"},
	} {
		t.Run(strings.TrimPrefix(tc.path, "/"), func(t *testing.T) {
			a := &app{origin: "https://issues.test", writer: "valid", pending: map[string]interaction{}, next: 1,
				issues: []issue{{ID: 1, Version: 1, Title: "original"}}, sessions: map[string]session{}}
			before := slices.Clone(a.issues)
			cookies := []*http.Cookie{{Name: "issues_pre", Value: "c"}}
			if tc.path != "/relay" {
				a.sessions["s"] = session{csrf: "c", writer: true, expires: time.Now().Add(time.Minute)}
				cookies = []*http.Cookie{{Name: "issues_session", Value: "s"}, {Name: "issues_csrf", Value: "c"}}
			}
			count := len(a.sessions)
			for _, extra := range append(strings.Split(tc.body, "&"), tc.extra, "c%73rf=other") {
				res := a.submit(t, links{"p", "d"}.URL(tc.path), tc.body+"&"+extra, cookies, 400)
				if len(res.Cookies()) != 0 || len(a.pending) != 0 || len(a.sessions) != count || a.next != 1 || !slices.Equal(a.issues, before) {
					t.Fatal("rejected submission changed state")
				}
			}
		})
	}
}

func TestNativeFormJourney(t *testing.T) {
	a := &app{origin: "https://issues.test", writer: "valid", pending: map[string]interaction{}, sessions: map[string]session{}}
	page := links{"p", "d"}
	pre := a.submit(t, page.URL("/"), "", nil, 200).Cookies()
	a.submit(t, page.URL("/relay"), "csrf=wrong&password=valid", pre, 403)
	relay := a.submit(t, page.URL("/relay"), "csrf="+pre[0].Value+"&password=valid", pre, 303)
	login := a.submit(t, relay.Header.Get("Location"), "", relay.Cookies(), 303)
	cookies := login.Cookies()
	var csrf string
	for _, c := range cookies {
		if c.Name == "issues_csrf" {
			csrf = c.Value
		}
	}
	a.submit(t, page.URL("/issues"), "csrf=wrong&title=no", cookies, 403)
	form := "csrf=" + url.QueryEscape(csrf)
	a.submit(t, page.URL("/issues"), form+"&title=new", cookies, 303)
	a.submit(t, page.URL("/status"), form+"&id=1&version=1", cookies, 303)
	a.submit(t, page.URL("/delete"), form+"&id=1&version=1", cookies, 409)
	if !slices.Equal(a.issues, []issue{{1, 2, "new", true}}) {
		t.Fatal("unexpected issue after stale delete")
	}
	list := a.submit(t, page.URL("/"), "", cookies, 200)
	body, err := io.ReadAll(list.Body)
	if err != nil || !strings.Contains(string(body), "#1 · 已完成") || !strings.Contains(string(body), "<span>new</span>") {
		t.Fatal("updated issue missing from list")
	}
	a.submit(t, page.URL("/delete"), form+"&id=1&version=2", cookies, 303)
	a.submit(t, page.URL("/logout"), form, cookies, 200)
	if len(a.issues) != 0 || len(a.sessions) != 0 {
		t.Fatal("delete or logout did not complete")
	}
}
