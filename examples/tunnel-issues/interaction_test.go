package main

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"
)

func TestPendingInteraction(t *testing.T) {
	for _, mode := range []string{"cancel", "expired", "context", "deployment", "state", "replay"} {
		t.Run(mode, func(t *testing.T) {
			a := &app{pending: map[string]interaction{}, sessions: map[string]session{}}
			page := links{token(), token()}
			w := httptest.NewRecorder()
			a.relay(w, httptest.NewRequest("POST", page.URL("/relay"), nil), page, true)
			u, err := url.Parse(w.Header().Get("Location"))
			if err != nil || u.Path != "/callback" || w.Code != 303 {
				t.Fatal("redirect")
			}
			r := httptest.NewRequest("GET", u.String(), nil)
			for _, c := range w.Result().Cookies() {
				if c.Name == "issues_flow" {
					r.AddCookie(c)
				}
			}
			key := value(r, "issues_flow")
			defer a.cancelInteraction(key)
			now := time.Now()
			switch mode {
			case "cancel":
				a.cancelInteraction(key)
			case "expired":
				now = a.pending[key].expires
			case "context":
				page.Context = token()
			case "deployment":
				page.Deployment = token()
			case "state":
				r.URL.RawQuery = "state=" + token()
			case "replay":
				first := httptest.NewRecorder()
				a.callback(first, r, page, now)
				if first.Code != http.StatusSeeOther || len(a.sessions) != 1 || len(a.pending) != 0 {
					t.Fatal("first callback failed")
				}
			}
			before := len(a.sessions)
			actual := httptest.NewRecorder()
			a.callback(actual, r, page, now)
			if actual.Code != 403 || len(a.sessions) != before || len(actual.Result().Cookies()) != 0 {
				t.Fatal("invalid callback minted a session")
			}
		})
	}
}
