package oidcconnector

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/json"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcauth"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/passwordauth"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/providers"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

const realmPath = "/realms/business"
const protocol = realmPath + "/protocol/openid-connect/"
const appBase = "https://app.example.test/api"

type appFixture struct {
	approval              oidchttp.SDKApproval
	policy                oidchttp.Policy
	key                   [32]byte
	secret, providerID    string
	channel               *oidchttp.Backchannel
	auth                  *oidcauth.Service
	db                    *gorm.DB
	op                    *oidcfixture.Provider
	hits, keys, exchanges atomic.Int32
	loseRefresh           atomic.Bool
}

func requireOK(t *testing.T, stage string, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(stage)
	}
}

// Use the existing ZITADEL OP and a synthetic pre-provisioned provider. Only
// the three fixed backchannel paths listen on the ephemeral loopback socket.
func newApp(t *testing.T, mode string) *appFixture {
	t.Helper()
	return appWithFault(t, mode, nil)
}

func appWithFault(t *testing.T, mode string, fault func(http.ResponseWriter, *http.Request) bool) *appFixture {
	t.Helper()
	f := &appFixture{providerID: uuid.NewString(), secret: rand.Text()}
	rand.Read(f.key[:])
	s := httptest.NewUnstartedServer(nil)
	t.Cleanup(s.Close)
	addr := s.Listener.Addr().(*net.TCPAddr).AddrPort()
	host := "idp.example.test"
	authority := net.JoinHostPort(host, strconv.Itoa(int(addr.Port())))
	issuer := "https://" + authority + realmPath
	callback := appBase + "/starter/auth/oidc/" + f.providerID + "/callback"
	ca, cert := certificates(t)
	clientID := "app-" + rand.Text()
	f.policy = oidchttp.Policy{
		AllowedHTTPSPorts: []int{int(addr.Port())},
		AllowedPrivateTargets: []oidchttp.PrivateTarget{{
			Host: host, Port: int(addr.Port()),
			CIDRs: []string{netip.PrefixFrom(addr.Addr(), addr.Addr().BitLen()).String()},
		}},
	}
	f.approval = oidchttp.SDKApproval{
		Enabled: true, Binding: oidchttp.SDKBinding{Caller: "app", Deployment: "deployment", ClientID: clientID},
		KeyHash: sha256.Sum256(f.key[:]), SecretHash: sha256.Sum256([]byte(f.secret)),
		Issuer: issuer, Address: addr.Addr(), CA: ca, Callback: callback, Mode: mode,
	}
	users := oidcfixture.NewUsers(oidcfixture.User{ID: "synthetic-sub", Username: "synthetic", Password: rand.Text(), FirstName: "Test", LastName: "User"})
	var err error
	f.op, err = oidcfixture.New(issuer, clientID, f.secret, callback, users, mode == "refresh")
	requireOK(t, "OP", err)
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		if r.TLS == nil || r.TLS.ServerName != host || r.Host != authority || r.Header.Get("Cookie") != "" || r.URL.RawQuery != "" {
			t.Error("unexpected authority or headers")
			w.WriteHeader(400)
			return
		}
		if fault != nil && fault(w, r) {
			return
		}
		switch r.URL.Path {
		case protocol + "certs":
			f.keys.Add(1)
			r.URL.Path = "/keys"
		case protocol + "token":
			f.exchanges.Add(1)
			r.URL.Path = "/oauth/token"
			if f.loseRefresh.Swap(false) {
				reply := httptest.NewRecorder()
				f.op.Handler.ServeHTTP(reply, r)
				if reply.Code != 200 {
					t.Error("refresh did not commit at OP")
				}
				panic(http.ErrAbortHandler)
			}
		case protocol + "token/introspect":
			r.URL.Path = "/oauth/introspect"
		default:
			t.Error("unexpected endpoint")
			w.WriteHeader(404)
			return
		}
		f.op.Handler.ServeHTTP(w, r)
	})
	s.StartTLS()
	f.channel, err = f.policy.OpenBackchannel(f.approval, f.approval.Binding, f.key)
	requireOK(t, "admission", err)
	t.Cleanup(f.channel.Close)
	f.db = testutil.Open(t)
	requireOK(t, "migrations", migrate.Install(t.Context(), f.db))
	admin := identityadmin.New(f.db, access.CoreCatalog(), "mixed", true)
	vaultKey := make([]byte, identitystore.EncryptionKeyBytes)
	rand.Read(vaultKey)
	vault, err := identitystore.NewVault(vaultKey)
	requireOK(t, "vault", err)
	pv, err := providers.New(admin, vault, f.policy)
	requireOK(t, "providers", err)
	pv.HTTPClient().Transport = f.channel
	f.auth, err = oidcauth.New(oidcauth.Options{Admin: admin, Providers: pv, Vault: vault, Mode: "mixed", PublicBaseURL: appBase})
	requireOK(t, "auth", err)
	sealed, err := vault.Seal("provider-secret", f.providerID+"\n"+issuer, []byte(f.secret))
	requireOK(t, "seal secret", err)
	base := issuer + "/protocol/openid-connect/"
	meta := oidcclient.Metadata{Issuer: issuer, AuthorizationEndpoint: base + "auth", TokenEndpoint: base + "token", JWKSURI: base + "certs", SigningAlgs: []string{"RS256"}}
	now := identitystore.Now()
	row := identitystore.Provider{
		ID: f.providerID, Name: "Synthetic", Issuer: issuer, ClientID: clientID, Enabled: true, AllowJIT: true,
		ClientSecretCipher: sealed, SecretKeyID: vault.KeyID(), SessionCheckMode: mode,
		ScopesJSON: `["openid","profile","offline_access"]`, SigningAlgsJSON: `["RS256"]`, AuthParamsJSON: "{}",
		TokenAuthMethod: "client_secret_basic", JWKSJSON: `{"keys":[]}`, CreatedBy: uuid.NewString(),
		CreatedAt: now, UpdatedAt: now, LastCheckedAt: now, Version: 1, AuthRevision: 1, RenewalStatus: "unverified",
	}
	if mode == "introspection" {
		meta.IntrospectionEndpoint = base + "token/introspect"
		row.IntrospectionEndpoint = &meta.IntrospectionEndpoint
		row.ScopesJSON = `["openid","profile"]`
	}
	data, err := json.Marshal(meta)
	requireOK(t, "metadata", err)
	row.DiscoveryJSON = string(data)
	requireOK(t, "provider row", f.db.Create(&row).Error)
	return f
}

// Exercise the application's real state, nonce, verifier, signed ID token,
// callback and local session. No front channel is published.
func (f *appFixture) login(t *testing.T) string {
	t.Helper()
	start, err := f.auth.Start(t.Context(), f.providerID, "login", "")
	requireOK(t, "start", err)
	u, err := url.Parse(start.AuthorizationURL)
	requireOK(t, "authorization URL", err)
	if u.Path != protocol+"auth" || u.Query().Get("code_challenge_method") != "S256" ||
		u.Query().Get("client_id") != f.approval.Binding.ClientID || u.Query().Get("redirect_uri") != f.approval.Callback {
		t.Fatal("authorization binding")
	}
	front := func(path string) *url.URL {
		w := httptest.NewRecorder()
		f.op.Handler.ServeHTTP(w, httptest.NewRequest("GET", path, nil))
		if w.Code != 302 {
			t.Fatalf("OP front channel status %d", w.Code)
		}
		next, err := url.Parse(w.Header().Get("Location"))
		requireOK(t, "location", err)
		return next
	}
	login := front("/authorize?" + u.RawQuery)
	id := login.Query().Get("authRequestID")
	if id == "" {
		t.Fatal("authorization request")
	}
	user := f.op.Users.GetUserByID("synthetic-sub")
	requireOK(t, "synthetic user", f.op.Store.CheckUsernamePassword(user.Username, user.Password, id))
	callback := front("/authorize/callback?id=" + url.QueryEscape(id))
	code := callback.Query().Get("code")
	if code == "" || callback.Query().Get("state") != start.State || callback.Scheme+"://"+callback.Host+callback.Path != f.approval.Callback {
		t.Fatal("OP callback")
	}
	result, err := f.auth.Callback(t.Context(), f.providerID, start.State, start.State, code)
	if err != nil {
		t.Fatalf("callback failed after %d exchanges, %d key reads, %d introspections", f.exchanges.Load(), f.keys.Load(), f.op.IntrospectionCalls.Load())
	}
	before := f.hits.Load()
	if _, err := f.auth.Callback(t.Context(), f.providerID, start.State, start.State, code); err == nil || f.hits.Load() != before {
		t.Fatal("callback replay")
	}
	return result.Token
}

func (f *appFixture) expire(t *testing.T, token string) {
	old := identitystore.Now().Add(-time.Minute)
	res := f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(token)).Updates(map[string]any{"created_at": old.Add(-time.Hour), "expires_at": old})
	if res.Error != nil || res.RowsAffected != 1 {
		t.Fatal("expire")
	}
}

func TestSDKSession(t *testing.T) {
	f := newApp(t, "introspection")
	token := f.login(t)
	for range 2 {
		_, _, err := f.auth.Authenticate(t.Context(), token)
		requireOK(t, "session introspection", err)
	}
	if f.exchanges.Load() != 1 || f.keys.Load() != 1 || f.op.IntrospectionCalls.Load() != 3 {
		t.Fatal("SDK request counts")
	}
	f.op.Unavailable.Store(true)
	if _, _, err := f.auth.Authenticate(t.Context(), token); err == nil {
		t.Fatal("introspection outage accepted")
	}
	f.op.Unavailable.Store(false)
	_, _, err := f.auth.Authenticate(t.Context(), token)
	requireOK(t, "introspection recovery", err)
	if f.op.IntrospectionCalls.Load() != 4 || f.hits.Load() != 7 {
		t.Fatal("introspection was skipped or replayed")
	}
}

func TestSDKRefreshLostReply(t *testing.T) {
	f := newApp(t, "refresh")
	token := f.login(t)
	f.expire(t, token)
	_, first, err := f.auth.Authenticate(t.Context(), token)
	requireOK(t, "first refresh", err)
	if f.op.RefreshCalls.Load() != 1 || f.exchanges.Load() != 2 || first.RefreshOwner != nil || first.RefreshCipher == nil {
		t.Fatal("rotation not committed")
	}
	f.expire(t, token)
	f.loseRefresh.Store(true)
	if _, _, err := f.auth.Authenticate(t.Context(), token); err == nil {
		t.Fatal("lost reply accepted")
	}
	if f.op.RefreshCalls.Load() != 2 || f.exchanges.Load() != 3 || f.loseRefresh.Load() {
		t.Fatal("refresh count")
	}
	var remaining int64
	requireOK(t, "session lookup", f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(token)).Count(&remaining).Error)
	if remaining != 0 {
		t.Fatal("uncertain session retained")
	}
	if _, _, err := f.auth.Authenticate(t.Context(), token); err == nil || f.exchanges.Load() != 3 {
		t.Fatal("old session replayed")
	}
	next := f.login(t)
	_, second, err := f.auth.Authenticate(t.Context(), next)
	requireOK(t, "explicit login", err)
	if first.AccountID != second.AccountID || token == next || f.exchanges.Load() != 4 || f.op.RefreshCalls.Load() != 2 || f.op.IntrospectionCalls.Load() != 0 {
		t.Fatal("recovery binding")
	}
}

func TestSDKApproval(t *testing.T) {
	f := newApp(t, "introspection")
	a := f.approval
	for _, edit := range []func(*oidchttp.SDKApproval){
		func(a *oidchttp.SDKApproval) { a.Enabled = false },
		func(a *oidchttp.SDKApproval) { a.Binding.Caller = "other" },
		func(a *oidchttp.SDKApproval) { a.Binding.Deployment = "other" },
		func(a *oidchttp.SDKApproval) { a.Binding.ClientID = "other" },
		func(a *oidchttp.SDKApproval) { a.KeyHash = [32]byte{} },
		func(a *oidchttp.SDKApproval) { a.SecretHash = a.KeyHash },
		func(a *oidchttp.SDKApproval) { a.SecretHash = sha256.Sum256(nil) },
		func(a *oidchttp.SDKApproval) { a.Mode = "auto" },
		func(a *oidchttp.SDKApproval) { a.Callback += "?next=other" },
		func(a *oidchttp.SDKApproval) { a.Callback = strings.Replace(a.Callback, "https:", "http:", 1) },
		func(a *oidchttp.SDKApproval) { a.Callback = strings.Replace(a.Callback, "app.", "*.", 1) },
		func(a *oidchttp.SDKApproval) { a.Address = a.Address.Next() },
		func(a *oidchttp.SDKApproval) { a.Issuer = strings.Replace(a.Issuer, "business", "master", 1) },
	} {
		bad := a
		edit(&bad)
		if _, err := f.policy.OpenBackchannel(bad, a.Binding, f.key); err != oidchttp.ErrTarget {
			t.Fatal("unapproved deployment")
		}
	}
	if _, err := f.policy.OpenBackchannel(a, a.Binding, [32]byte{1}); err != oidchttp.ErrTarget {
		t.Fatal("wrong capability")
	}
	for _, wrong := range []string{"ca", "hostname"} {
		bad := a
		policy := f.policy
		if wrong == "ca" {
			bad.CA, _ = certificates(t)
		} else {
			bad.Issuer = strings.Replace(a.Issuer, "idp.", "other.", 1)
			rule := policy.AllowedPrivateTargets[0]
			rule.Host = "other.example.test"
			policy.AllowedPrivateTargets = []oidchttp.PrivateTarget{rule}
		}
		channel, err := policy.OpenBackchannel(bad, bad.Binding, f.key)
		requireOK(t, "TLS fixture", err)
		t.Cleanup(channel.Close)
		req := f.post(t, "token/introspect", "token=synthetic")
		target, err := url.Parse(bad.Issuer)
		requireOK(t, "issuer", err)
		req.URL.Host = target.Host
		req.Host = req.URL.Host
		if _, err := channel.RoundTrip(req); err != oidchttp.ErrTarget {
			t.Fatal("untrusted TLS")
		}
	}
	if f.hits.Load() != 0 {
		t.Fatal("unexpected HTTP")
	}
}

func (f *appFixture) post(t *testing.T, action, body string) *http.Request {
	t.Helper()
	r, err := http.NewRequestWithContext(t.Context(), "POST", f.approval.Issuer+"/protocol/openid-connect/"+action, strings.NewReader(body))
	requireOK(t, "request", err)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	r.SetBasicAuth(url.QueryEscape(f.approval.Binding.ClientID), url.QueryEscape(f.secret))
	return r
}

func TestSDKRejectBeforeDial(t *testing.T) {
	a, b := newApp(t, "introspection"), newApp(t, "refresh")
	code := url.Values{"grant_type": {"authorization_code"}, "code": {"synthetic"}, "code_verifier": {strings.Repeat("a", 43)}, "redirect_uri": {a.approval.Callback}}
	for _, edit := range []func(*http.Request){
		func(r *http.Request) { r.Method = "CONNECT" },
		func(r *http.Request) { r.URL.Path = "/admin" },
		func(r *http.Request) { r.URL.Path = realmPath + "/.well-known/openid-configuration" },
		func(r *http.Request) { r.URL.Path = strings.Replace(r.URL.Path, "business", "other", 1) },
		func(r *http.Request) { r.URL.RawQuery = "next=1" },
		func(r *http.Request) { r.Host = "other.example.test" },
		func(r *http.Request) { r.Header.Set("Cookie", "synthetic=1") },
		func(r *http.Request) { r.Header.Add("Authorization", "extra") },
		func(r *http.Request) { r.Header.Set("Content-Type", "application/json") },
		func(r *http.Request) { r.SetBasicAuth(b.approval.Binding.ClientID, a.secret) },
		func(r *http.Request) { r.SetBasicAuth(a.approval.Binding.ClientID, b.secret) },
		func(r *http.Request) { r.ContentLength-- },
	} {
		req := a.post(t, "token", code.Encode())
		edit(req)
		if _, err := a.channel.RoundTrip(req); err != oidchttp.ErrTarget {
			t.Fatal("wire action allowed")
		}
	}
	for _, body := range []string{
		strings.Replace(code.Encode(), url.QueryEscape(a.approval.Callback), url.QueryEscape(b.approval.Callback), 1),
		strings.Replace(code.Encode(), strings.Repeat("a", 43), "short", 1),
		"code=other&" + code.Encode(), code.Encode() + "&scope=extra",
		"grant_type=refresh_token&refresh_token=synthetic", "grant_type=client_credentials",
		"grant_type=authorization_code",
	} {
		if _, err := a.channel.RoundTrip(a.post(t, "token", body)); err != oidchttp.ErrTarget {
			t.Fatal("unexpected token form")
		}
	}
	for _, body := range []string{"token=a&token=b", "client_id=b&token=a", "token=", "token=%00", "token=bad%XX"} {
		if _, err := a.channel.RoundTrip(a.post(t, "token/introspect", body)); err != oidchttp.ErrTarget {
			t.Fatal("unexpected introspection form")
		}
	}
	if _, err := b.channel.RoundTrip(b.post(t, "token/introspect", "token=test")); err != oidchttp.ErrTarget {
		t.Fatal("wrong mode")
	}
	ro, err := a.policy.RealmTransport(a.approval.Issuer, a.approval.Address, a.approval.CA)
	requireOK(t, "preflight", err)
	if _, err := ro.RoundTrip(a.post(t, "token", code.Encode())); err != oidchttp.ErrTarget {
		t.Fatal("preflight granted POST")
	}
	if a.hits.Load()+b.hits.Load() != 0 {
		t.Fatal("unexpected HTTP")
	}
}

func TestSDKCancelOrClose(t *testing.T) {
	for _, action := range []string{"cancel", "close", "timeout"} {
		t.Run(action, func(t *testing.T) {
			entered, exited := make(chan struct{}), make(chan struct{})
			var once atomic.Bool
			f := appWithFault(t, "introspection", func(w http.ResponseWriter, r *http.Request) bool {
				if once.Swap(true) {
					return false
				}
				// HTTP/1 only starts monitoring peer disconnects after the
				// POST body reaches EOF. Stall the response, not the upload.
				if _, err := io.Copy(io.Discard, r.Body); err != nil {
					t.Error("request not received")
					return true
				}
				w.Header().Set("Content-Type", "application/json")
				w.(http.Flusher).Flush()
				close(entered)
				select {
				case <-r.Context().Done():
				case <-time.After(9 * time.Second):
					t.Error("upstream cancellation missing")
				}
				close(exited)
				return true
			})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			req := f.post(t, "token/introspect", "token=test").WithContext(ctx)
			result := make(chan error, 1)
			go func() { _, err := f.channel.RoundTrip(req); result <- err }()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("missing upstream request")
			}
			if _, err := f.channel.RoundTrip(f.post(t, "token/introspect", "token=test")); err != oidchttp.ErrTarget || f.hits.Load() != 1 {
				t.Fatal("saturation")
			}
			switch action {
			case "cancel":
				cancel()
			case "close":
				f.channel.Close()
				f.channel.Close()
			}
			select {
			case err := <-result:
				if err != oidchttp.ErrTarget {
					t.Fatal("late success")
				}
			case <-time.After(7 * time.Second):
				t.Fatal("still active")
			}
			select {
			case <-exited:
			case <-time.After(2 * time.Second):
				t.Fatal("upstream still active")
			}
			if action == "close" {
				if _, err := f.channel.RoundTrip(f.post(t, "token/introspect", "token=test")); err != oidchttp.ErrTarget || f.hits.Load() != 1 {
					t.Fatal("closed transport reused")
				}
			} else {
				f.login(t)
			}
		})
	}
}

func TestSDKResponseBoundary(t *testing.T) {
	var action atomic.Int32
	f := appWithFault(t, "introspection", func(w http.ResponseWriter, r *http.Request) bool {
		w.Header().Set("Content-Type", "application/json")
		switch action.Load() {
		case 0:
			w.Header().Set("Location", protocol+"token/introspect")
			w.WriteHeader(http.StatusTemporaryRedirect)
		case 1:
			w.Header().Set("X-Too-Large", strings.Repeat("x", 64<<10))
		case 2:
			w.(http.Flusher).Flush()
			io.WriteString(w, strings.Repeat(" ", 1<<20))
		case 3:
			w.Header().Set("Content-Type", "text/html")
		case 4:
			w.Header().Set("Content-Encoding", "gzip")
		case 5:
			w.Header().Set("Set-Cookie", "synthetic=private")
			w.Header().Set("X-Extension", "private")
		}
		io.WriteString(w, `{"active":false}`)
		return true
	})
	client := &http.Client{Transport: f.channel}
	for i := range int32(6) {
		action.Store(i)
		req := f.post(t, "token/introspect", "token=synthetic")
		resp, err := client.Do(req)
		if resp != nil {
			resp.Body.Close()
		}
		if f.hits.Load() != i+1 {
			t.Fatal("unexpected additional request")
		}
		if i == 5 {
			if err != nil || resp == nil || len(resp.Header) != 1 || resp.Header.Get("Content-Type") != "application/json" {
				t.Fatal("upstream headers exposed")
			}
		} else if resp != nil || err == nil {
			t.Fatalf("response %d not rejected", i)
		}
	}
}

func TestSDKIntrospectionBinding(t *testing.T) {
	var mismatch atomic.Bool
	f := appWithFault(t, "introspection", func(w http.ResponseWriter, r *http.Request) bool {
		if !mismatch.Load() || r.URL.Path != protocol+"token/introspect" {
			return false
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"active":true,"sub":"synthetic-sub","client_id":"other"}`)
		return true
	})
	token := f.login(t)
	mismatch.Store(true)
	if _, _, err := f.auth.Authenticate(t.Context(), token); err == nil {
		t.Fatal("other client accepted")
	}
	before := f.hits.Load()
	mismatch.Store(false)
	if _, _, err := f.auth.Authenticate(t.Context(), token); err == nil || f.hits.Load() != before {
		t.Fatal("revoked session restored")
	}
}

type stalledForm struct {
	started chan struct{}
	*io.PipeReader
}

func (s *stalledForm) Read(p []byte) (int, error) {
	close(s.started)
	return s.PipeReader.Read(p)
}

func TestSDKFormLimitAndClose(t *testing.T) {
	f := appWithFault(t, "introspection", func(w http.ResponseWriter, r *http.Request) bool {
		data, err := io.ReadAll(r.Body)
		if err != nil || len(data) != 16<<10 {
			t.Error("unexpected wire size")
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"active":false}`)
		return true
	})
	body := "token=" + strings.Repeat("a", (16<<10)-len("token="))
	accepted, err := f.channel.RoundTrip(f.post(t, "token/introspect", body))
	requireOK(t, "exact limit", err)
	accepted.Body.Close()
	for _, size := range []int64{16 << 10, (16 << 10) + 1} {
		req := f.post(t, "token/introspect", body+"x")
		req.ContentLength = size
		if _, err := f.channel.RoundTrip(req); err != oidchttp.ErrTarget {
			t.Fatal("oversized form accepted")
		}
	}
	req := f.post(t, "token/introspect", "token=synthetic")
	reader, writer := io.Pipe()
	defer writer.Close()
	stalled := &stalledForm{make(chan struct{}), reader}
	req.Body = stalled
	result := make(chan error, 1)
	go func() { _, err := f.channel.RoundTrip(req); result <- err }()
	select {
	case <-stalled.started:
	case <-time.After(2 * time.Second):
		t.Fatal("no form read")
	}
	done := make(chan struct{})
	go func() { f.channel.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("Close did not unblock body")
	}
	if err := <-result; err != oidchttp.ErrTarget || f.hits.Load() != 1 {
		t.Fatal("incomplete form reached OP")
	}
}
