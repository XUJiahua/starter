package main

import (
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDemoOnlyForHTMLAtApprovedRoot(t *testing.T) {
	h := echo("a")
	for _, c := range []struct {
		host, method, path, accept string
		html                       bool
	}{
		{"onboarding", "GET", "/", "text/html,application/xhtml+xml", true},
		{"demo", "HEAD", "/", "text/html", true},
		{"stream-a", "GET", "/", "text/html", false},
		{"demo", "GET", "/", "text/html;q=0", false},
		{"demo", "GET", "/", "*/*", false},
		{"demo", "HEAD", "/", "", false},
		{"demo", "POST", "/", "text/html", false},
		{"demo", "GET", "/?check", "text/html", false},
		{"demo", "GET", "/echo", "text/html", false},
	} {
		r := httptest.NewRequest(c.method, "https://"+c.host+".tunnel.test:8443"+c.path, nil)
		r.Header.Set("Accept", c.accept)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 || strings.HasPrefix(w.Header().Get("Content-Type"), "text/html") != c.html || (!c.html && !strings.Contains(w.Body.String(), "transport-only")) || (c.html && c.method == "HEAD" && w.Body.Len() != 0) {
			t.Errorf("unexpected response for %+v", c)
		}
	}
}
