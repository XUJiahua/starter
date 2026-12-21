package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
)

func TestNativeFormCSPIncludesOnlyApprovedIdPOrigin(t *testing.T) {
	for _, native := range []bool{false, true} {
		a := &app{origin: "https://issues.test", tenant: "alpha", caption: "甲站", sessions: map[string]session{}, pending: map[string]interaction{}}
		if native {
			a.oidc = &nativeOIDC{config: nativeOIDCConfig{Issuer: "https://idp.example:8443/realms/business"}}
		}
		r := httptest.NewRequest("GET", "/?ctx=page&deployment=deployment", nil)
		r.Host = "issues.test"
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal("login page unavailable")
		}
		want := "form-action 'self';"
		if native {
			want = "form-action 'self' https://idp.example:8443;"
		}
		if !strings.Contains(w.Header().Get("Content-Security-Policy"), want) {
			t.Fatal("native POST redirect is blocked or form action is not pinned to the approved origin")
		}
	}
}

// Exercise Gorilla's real hijacked 101, independently of RP authentication.
// A recorder/ordinary HTTP header test cannot cover this response channel.
func TestSharedLocalAndNativeActualWebSocketModeHeaders(t *testing.T) {
	for _, native := range []bool{false, true} {
		t.Run(map[bool]string{false: "local", true: "native"}[native], func(t *testing.T) {
			s := session{csrf: "test", writer: true, expires: time.Now().Add(time.Minute)}
			a := &app{origin: "https://issues.test", tenant: "alpha", build: "exact-test-build", caption: "甲站", sessions: map[string]session{"s": s}}
			mode := "local"
			if native {
				a.oidc = &nativeOIDC{}
				mode = "native-oidc"
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("X-Issues-Authentication", mode)
				a.stream(w, r, "s", s)
			}))
			defer server.Close()
			connection, response, err := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http")+"/ws", http.Header{"Origin": {a.origin}})
			if err != nil {
				t.Fatal("owned websocket handshake failed")
			}
			defer connection.Close()
			if response.StatusCode != 101 || response.Header.Get("X-Issues-Authentication") != mode || response.Header.Get("X-Issues-Build") != a.build || response.Header.Get("X-Issues-Tenant") != a.tenant {
				t.Fatal("hijacked101 lost a required response identity header")
			}
		})
	}
}
