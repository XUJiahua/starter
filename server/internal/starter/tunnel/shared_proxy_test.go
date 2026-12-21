package tunnel

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

func TestSharedCookieBoundaryAndClosedPage(t *testing.T) {
	var store pageStore
	p, err := store.reserve(pageSource{host: "business.example"})
	if err != nil {
		t.Fatal(err)
	}
	defer store.discard(p)
	binding := pageBinding{tenant: "alpha", deployment: uuid.NewString(), expires: time.Now().Add(time.Minute)}
	if err = store.publish(t.Context(), p, "private", binding); err != nil {
		t.Fatal(err)
	}
	proxy := sharedProxy{page: p, store: &store, build: strings.Repeat("a", 64)}
	secret, err := randomToken()
	if err != nil {
		t.Fatal(err)
	}
	cookie := (&http.Cookie{Name: "issues_session", Value: secret, MaxAge: 300, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode}).String()
	response := func(lines ...string) *http.Response {
		h := http.Header{"Set-Cookie": lines, "X-Issues-Build": {proxy.build}, "X-Issues-Tenant": {"alpha"}, "X-Issues-Authentication": {"local"}, "Clear-Site-Data": {"*"}, "X-User": {"forged"}}
		return &http.Response{StatusCode: 200, Header: h, Request: &http.Request{URL: &url.URL{Path: "/callback"}}}
	}
	for _, lines := range [][]string{
		{cookie, cookie}, {cookie + "; Path=/other"}, {cookie + "; Domain=business.example"},
		{cookie + "; Secure"}, {cookie + "; Partitioned"}, {strings.Replace(cookie, "Strict", "None", 1)},
		{strings.Replace(cookie, "issues_session", "__Host-starter_gateway", 1)},
		{strings.Replace(cookie, "Max-Age=300", "Max-Age=301", 1)}, {strings.Replace(cookie, "; Secure", "", 1)},
		{strings.Replace(cookie, "; HttpOnly", "", 1)}, {cookie, "invalid"},
	} {
		if proxy.receive(response(lines...)) == nil || len(p.jar) != 0 {
			t.Fatal("noncanonical cookie batch accepted")
		}
	}
	res := response(cookie)
	if err = proxy.receive(res); err != nil {
		t.Fatal(err)
	}
	if len(p.jar) != 1 || !p.jar["issues_session"].Expires.Equal(binding.expires) || len(res.Header.Values("Set-Cookie")) != 0 || res.Header.Get("Clear-Site-Data") != "" || res.Header.Get("X-User") != "" {
		t.Fatal("private response leaked or expiry extended")
	}
	req := &http.Request{Header: http.Header{"Cookie": {"source=secret"}, "X-Identity": {"forged"}, "Authorization": {"forged"}, "Referer": {"private"}}}
	proxy.attach(req)
	if len(req.Cookies()) != 1 || req.Cookies()[0].Value != secret || req.Header.Get("Authorization") != "" || req.Header.Get("X-Identity") != "" || req.Header.Get("Referer") != "" {
		t.Fatal("unexpected headers to target")
	}
	for _, loc := range []string{"https://other.example/", "//other.example/", "/?ctx=" + p.id + "&deployment=" + binding.deployment + "&ctx=" + p.id, "/?ctx=" + p.id + "&deployment=" + binding.deployment + "#private", "/download?ctx=" + p.id + "&deployment=" + binding.deployment} {
		bad := response()
		bad.StatusCode = 303
		bad.Header.Set("Location", loc)
		if proxy.receive(bad) == nil {
			t.Fatal("unreviewed redirect accepted")
		}
	}
	store.discard(p)
	if proxy.receive(response(cookie)) == nil || len(p.jar) != 0 {
		t.Fatal("late response revived page")
	}
}

func TestSharedGlobalCapacityAndSourceSeparation(t *testing.T) {
	var s pageStore
	defer s.drain()
	for n := 0; n < 8; n++ {
		src := pageSource{host: "business.example", subject: "same-person", reference: uuid.NewString()}
		var cookie string
		for k := 0; k < 4; k++ {
			p, err := s.reserve(src)
			if err != nil {
				t.Fatal(err)
			}
			if k > 0 && p.sourceCookie != cookie {
				t.Fatal("sibling cookie overwritten")
			}
			for _, other := range s.pages {
				if other.source != src && other.sourceCookie == p.sourceCookie {
					t.Fatal("different source reused proof")
				}
			}
			cookie = p.sourceCookie
		}
	}
	if _, err := s.reserve(pageSource{}); err != ErrCapacity {
		t.Fatal("global 32 reservations exceeded")
	}
}
