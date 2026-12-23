package main

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
)

// A bounded SDK transport stub, not an OP or a browser/SSO acceptance claim.
// Actual code/S256/Realm journeys are exercised by the real Keycloak suite.
type nativeHarness struct {
	app          *app
	client       *nativeOIDC
	mu           sync.Mutex
	claims       map[string]any
	nonce        string
	inactive     atomic.Bool
	posts        atomic.Int32
	generation   atomic.Uint64
	tokenEntered chan struct{}
	tokenRelease chan struct{}
	block        atomic.Bool
}

func nativeTestHarness(t *testing.T) *nativeHarness {
	t.Helper()
	return nativeTestHarnessConfig(t, nil)
}

func nativeTestHarnessConfig(t *testing.T, configure func(*nativeOIDCConfig)) *nativeHarness {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, (&jose.SignerOptions{}).WithHeader("kid", "native-test"))
	if err != nil {
		t.Fatal(err)
	}
	h := &nativeHarness{claims: map[string]any{}, tokenEntered: make(chan struct{}), tokenRelease: make(chan struct{})}
	var issuer string
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/realms/business/.well-known/openid-configuration":
			json.NewEncoder(w).Encode(map[string]any{"issuer": issuer, "authorization_endpoint": issuer + "/protocol/openid-connect/auth", "token_endpoint": issuer + "/protocol/openid-connect/token", "jwks_uri": issuer + "/protocol/openid-connect/certs", "introspection_endpoint": issuer + "/protocol/openid-connect/token/introspect", "id_token_signing_alg_values_supported": []string{"RS256"}})
		case "/realms/business/protocol/openid-connect/certs":
			json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "native-test", Algorithm: "RS256", Use: "sig"}}})
		case "/realms/business/protocol/openid-connect/token":
			h.posts.Add(1)
			h.mu.Lock()
			nonce := h.nonce
			h.mu.Unlock()
			if h.block.CompareAndSwap(true, false) {
				close(h.tokenEntered)
				select {
				case <-h.tokenRelease:
				case <-r.Context().Done():
					return
				}
			}
			if r.ParseForm() != nil || r.PostForm.Get("code_verifier") == "" || r.PostForm.Get("grant_type") != "authorization_code" {
				w.WriteHeader(400)
				return
			}
			h.mu.Lock()
			claims := map[string]any{"iss": issuer, "sub": "person", "aud": "issues-a", "azp": "issues-a", "iat": time.Now().Unix(), "exp": time.Now().Add(time.Minute).Unix(), "nonce": nonce}
			for k, v := range h.claims {
				claims[k] = v
			}
			h.mu.Unlock()
			raw, e := jwt.Signed(signer).Claims(claims).Serialize()
			if e != nil {
				w.WriteHeader(500)
				return
			}
			json.NewEncoder(w).Encode(map[string]any{"access_token": "opaque-access-token", "token_type": "Bearer", "expires_in": 60, "id_token": raw})
		case "/realms/business/protocol/openid-connect/token/introspect":
			json.NewEncoder(w).Encode(map[string]any{"active": !h.inactive.Load(), "iss": issuer, "sub": "person", "client_id": "issues-a", "aud": []string{"issues-a"}, "exp": time.Now().Add(time.Minute).Unix()})
		default:
			w.WriteHeader(404)
		}
	}))
	// The stub IdP presents the certificate that TestMain placed in the
	// process trust store; the client configuration carries no CA.
	server.TLS = &tls.Config{Certificates: []tls.Certificate{processTrust.certificate}}
	server.StartTLS()
	t.Cleanup(server.Close)
	issuer = server.URL + "/realms/business"
	dir := t.TempDir()
	callback := "https://issues.test/_starter/oidc/callback/11111111-1111-4111-8111-111111111111"
	config := nativeOIDCConfig{Issuer: issuer, ClientID: "issues-a", ClientSecret: strings.Repeat("private", 5), CallbackURL: callback, AllowedIPs: []string{"127.0.0.1"}, Subjects: map[string]bool{"person": true}}
	if configure != nil {
		configure(&config)
	}
	data, _ := json.Marshal(config)
	path := filepath.Join(dir, "oidc.json")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	h.client, err = newNativeOIDC(t.Context(), path, "https://issues.test")
	if err != nil {
		t.Fatal("native client preparation failed", err)
	}
	h.app = &app{tenant: "alpha", caption: "甲站", origin: "https://issues.test", oidc: h.client, pending: map[string]interaction{}, sessions: map[string]session{}}
	t.Cleanup(func() {
		h.client.mu.Lock()
		defer h.client.mu.Unlock()
		for l, f := range h.client.flows {
			h.client.removeLocked(l, f)
		}
	})
	return h
}

func nativeStart(t *testing.T, h *nativeHarness, l links) (*http.Response, *nativeAttempt) {
	t.Helper()
	pre := token()
	form := url.Values{"csrf": {pre}}
	r := httptest.NewRequest("POST", l.URL("/relay"), strings.NewReader(form.Encode()))
	r.Host = "issues.test"
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.Header.Set("Origin", h.app.origin)
	r.Header.Set("X-Starter-Issues-OIDC-Attempt", strconv.FormatUint(h.generation.Add(1), 10)+";"+strconv.FormatInt(time.Now().Add(time.Minute).UnixMicro(), 10))
	r.AddCookie(&http.Cookie{Name: "issues_pre", Value: pre})
	w := httptest.NewRecorder()
	h.app.ServeHTTP(w, r)
	if w.Code != 303 {
		t.Fatalf("native begin status %d", w.Code)
	}
	h.client.mu.Lock()
	f := h.client.flows[l]
	h.client.mu.Unlock()
	if f == nil {
		t.Fatal("missing native flow")
	}
	h.mu.Lock()
	h.nonce = f.nonce
	h.mu.Unlock()
	return w.Result(), f
}

func nativeCompleteRequest(h *nativeHarness, l links, f *nativeAttempt) *http.Request {
	u, _ := url.Parse(l.URL("/oidc/callback"))
	q := u.Query()
	q.Set("state", f.state)
	q.Set("code", "single-code")
	q.Set("iss", h.client.config.Issuer)
	u.RawQuery = q.Encode()
	r := httptest.NewRequest("GET", u.String(), nil)
	r.Host = "issues.test"
	r.AddCookie(&http.Cookie{Name: "issues_flow", Value: f.key})
	r.Header.Set("X-Starter-Issues-OIDC-Attempt", strconv.FormatUint(f.generation, 10)+";"+strconv.FormatInt(f.expires.UnixMicro(), 10))
	return r
}

func TestNativeOIDCFlowAndSessionCapacityFailClosed(t *testing.T) {
	t.Run("pending", func(t *testing.T) {
		h := nativeTestHarness(t)
		for i := range 8 {
			nativeStart(t, h, links{"page-" + strconv.Itoa(i), "deployment"})
		}
		// Reinitializing an existing page replaces one slot; a ninth distinct
		// page must not allocate a flow or publish a redirect/flow cookie.
		nativeStart(t, h, links{"page-0", "deployment"})
		pre := token()
		r := httptest.NewRequest("POST", links{"overflow", "deployment"}.URL("/relay"), strings.NewReader(url.Values{"csrf": {pre}}.Encode()))
		r.Host = "issues.test"
		r.Header.Set("Origin", h.app.origin)
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set("X-Starter-Issues-OIDC-Attempt", "100;"+strconv.FormatInt(time.Now().Add(time.Minute).UnixMicro(), 10))
		r.AddCookie(&http.Cookie{Name: "issues_pre", Value: pre})
		w := httptest.NewRecorder()
		h.app.ServeHTTP(w, r)
		if w.Code != 429 || len(h.client.flows) != 8 || w.Header().Get("Location") != "" || len(w.Result().Cookies()) != 0 {
			t.Fatal("flow capacity overflow published an authentication capability")
		}
	})
	t.Run("sessions", func(t *testing.T) {
		h := nativeTestHarness(t)
		l := links{"page", "deployment"}
		_, flow := nativeStart(t, h, l)
		for i := range 64 {
			h.app.sessions[strconv.Itoa(i)] = session{expires: time.Now().Add(time.Minute)}
		}
		w := httptest.NewRecorder()
		h.app.ServeHTTP(w, nativeCompleteRequest(h, l, flow))
		if w.Code != 503 || len(h.app.sessions) != 64 || len(h.client.flows) != 0 {
			t.Fatal("successful SDK response exceeded the local session limit")
		}
		for _, cookie := range w.Result().Cookies() {
			if cookie.Name == "issues_session" {
				t.Fatal("overflow published a session cookie")
			}
		}
	})
}

func TestNativeOIDCCodeFlowAndInactiveSession(t *testing.T) {
	h := nativeTestHarness(t)
	l := links{"page", "deployment"}
	begin, f := nativeStart(t, h, l)
	u, _ := url.Parse(begin.Header.Get("Location"))
	q := u.Query()
	if q.Get("prompt") != "" || q.Get("redirect_uri") != h.client.config.CallbackURL || q.Get("code_challenge_method") != "S256" || q.Get("client_id") != "issues-a" || q.Get("nonce") != f.nonce {
		t.Fatal("native authorization binding changed")
	}
	w := httptest.NewRecorder()
	h.app.ServeHTTP(w, nativeCompleteRequest(h, l, f))
	if w.Code != 303 || len(h.app.sessions) != 1 {
		t.Fatal("native callback did not establish exact RP session", w.Code)
	}
	request := httptest.NewRequest("GET", l.URL("/api/issues"), nil)
	request.Host = "issues.test"
	for _, c := range w.Result().Cookies() {
		if c.MaxAge >= 0 {
			request.AddCookie(c)
		}
	}
	read := httptest.NewRecorder()
	h.app.ServeHTTP(read, request)
	if read.Code != 200 {
		t.Fatal("protected native request rejected")
	}
	h.inactive.Store(true)
	denied := httptest.NewRecorder()
	h.app.ServeHTTP(denied, request.Clone(t.Context()))
	if denied.Code != 404 || len(h.app.sessions) != 0 {
		t.Fatal("inactive token retained target session", denied.Code)
	}
	replay := httptest.NewRecorder()
	h.app.ServeHTTP(replay, nativeCompleteRequest(h, l, f))
	if replay.Code != 403 || h.posts.Load() != 1 {
		t.Fatal("callback replay exchanged again")
	}
}

func TestNativeOIDCRejectsCrossClientClaims(t *testing.T) {
	for _, tc := range []struct {
		name   string
		claims map[string]any
	}{
		{"issuer", map[string]any{"iss": "https://other.test/realms/business"}},
		{"audience", map[string]any{"aud": "issues-b"}},
		{"authorized-party", map[string]any{"azp": "issues-b"}},
		{"nonce", map[string]any{"nonce": "wrong"}},
		{"expired", map[string]any{"exp": time.Now().Add(-time.Minute).Unix()}},
		{"unmapped-subject", map[string]any{"sub": "other-person"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := nativeTestHarness(t)
			h.claims = tc.claims
			l := links{"page", "deployment"}
			_, f := nativeStart(t, h, l)
			w := httptest.NewRecorder()
			h.app.ServeHTTP(w, nativeCompleteRequest(h, l, f))
			if w.Code != 403 || len(h.app.sessions) != 0 {
				t.Fatal("invalid RP proof accepted")
			}
		})
	}
}

func TestNativeOIDCReinitWhileExchangeInFlightRejectsLateSession(t *testing.T) {
	h := nativeTestHarness(t)
	l := links{"page", "deployment"}
	_, first := nativeStart(t, h, l)
	h.block.Store(true)
	old := httptest.NewRecorder()
	done := make(chan struct{})
	go func() { defer close(done); h.app.ServeHTTP(old, nativeCompleteRequest(h, l, first)) }()
	select {
	case <-h.tokenEntered:
	case <-time.After(5 * time.Second):
		t.Fatal("old exchange did not reach owned endpoint")
	}
	_, second := nativeStart(t, h, l)
	close(h.tokenRelease)
	<-done
	if old.Code != 403 || len(h.app.sessions) != 0 || h.client.flows[l] != second || len(old.Result().Cookies()) != 0 {
		t.Fatal("old callback overwrote new native flow")
	}
}

func TestNativeOIDCTransportAndConfigFailClosed(t *testing.T) {
	h := nativeTestHarness(t)
	transport := h.client.http.Transport.(nativeTransport)
	for _, target := range []string{h.client.config.Issuer + "/admin", h.client.config.Issuer + "/protocol/openid-connect/auth", h.client.config.Issuer + "/protocol/openid-connect/certs?extra=1", "https://other.test/realms/business/protocol/openid-connect/certs"} {
		r, _ := http.NewRequestWithContext(t.Context(), "GET", target, nil)
		if res, err := transport.RoundTrip(r); err == nil {
			res.Body.Close()
			t.Fatal("unapproved backchannel request accepted")
		}
	}
	var cfg map[string]any
	raw, _ := json.Marshal(h.client.config)
	json.Unmarshal(raw, &cfg)
	for _, name := range []string{"duplicate", "unknown", "null", "callback", "mode"} {
		t.Run(name, func(t *testing.T) {
			data := string(raw)
			switch name {
			case "duplicate":
				data = strings.TrimSuffix(data, "}") + `,"clientId":"another"}`
			case "unknown":
				data = strings.TrimSuffix(data, "}") + `,"unexpected":true}`
			case "null":
				data = strings.Replace(data, `"subjects":{"person":true}`, `"subjects":null`, 1)
			case "callback":
				data = strings.Replace(data, "/_starter/oidc/callback/11111111-1111-4111-8111-111111111111", "/arbitrary", 1)
			}
			p := filepath.Join(t.TempDir(), "config.json")
			mode := os.FileMode(0600)
			if name == "mode" {
				mode = 0644
			}
			os.WriteFile(p, []byte(data), mode)
			if _, err := newNativeOIDC(t.Context(), p, h.app.origin); err == nil {
				t.Fatal("invalid native configuration accepted")
			}
		})
	}
	b := &nativeBody{ReadCloser: io.NopCloser(strings.NewReader("too-long")), remaining: 3}
	if _, err := io.ReadAll(b); err == nil {
		t.Fatal("oversized response accepted")
	}
	b.Close()
}
