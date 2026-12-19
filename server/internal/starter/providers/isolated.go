//go:build oidcisolation

package providers

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
)

// Only the owned acceptance process knows this RP. No deployment config or
// HTTP endpoint selects a remote authority or supplies an endpoint checker.
const (
	isolatedIssuer   = "https://idp.example.test:8443/realms/business"
	isolatedClient   = "isolation-control"
	isolatedProvider = "ab912d33-5c4a-4e49-a481-aea57085820b"
	isolatedCallback = "https://control.example.test/api/starter/auth/oidc/" + isolatedProvider + "/callback"
	protocol         = isolatedIssuer + "/protocol/openid-connect/"
)

type isolatedRealm struct {
	secret     [32]byte
	generation string
	transport  *http.Transport
	lifetime   context.Context
	cancel     context.CancelFunc
	mu         sync.Mutex
	busy       bool
	pending    sync.WaitGroup
	configured atomic.Pointer[[32]byte]
}

// NewIsolatedRealm is linked only into the isolation fixture. One approved
// SDK leaf and one database version per lifetime. No cross-generation cache.
func NewIsolatedRealm(admin *identityadmin.Service, vault *identitystore.Vault, policy oidchttp.Policy, approval oidchttp.SDKApproval, sdk tls.Certificate, roots *x509.CertPool, connect func(context.Context) (net.Conn, error)) (*Service, func(), error) {
	binding := oidchttp.SDKBinding{Caller: "control-sdk", Deployment: "isolated", ClientID: isolatedClient}
	if !approval.Enabled || approval.Issuer != isolatedIssuer || approval.Binding != binding ||
		approval.Callback != isolatedCallback || approval.Mode != "introspection" ||
		approval.SecretHash == ([32]byte{}) || approval.SecretHash == sha256.Sum256(nil) ||
		connect == nil || len(sdk.Certificate) != 1 || sdk.PrivateKey == nil || roots == nil {
		return nil, nil, oidchttp.ErrTarget
	}
	wire := &http.Transport{
		TLSClientConfig:   &tls.Config{RootCAs: roots.Clone(), MinVersion: tls.VersionTLS12, ServerName: "connector.example.test", Certificates: []tls.Certificate{sdk}},
		DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 32 << 10, MaxConnsPerHost: 1, TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 3 * time.Second,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			if network != "tcp" || address != "idp.example.test:8443" {
				return nil, oidchttp.ErrTarget
			}
			return connect(ctx)
		},
	}
	// Validate the deployment pin with the same policy as the Agent. There
	// is no RP-side DNS selection. Only the Agent opens the checked socket.
	if _, err := policy.RealmTransport(approval.Issuer, approval.Address, approval.CA); err != nil {
		return nil, nil, err
	}
	s, err := New(admin, vault, policy)
	if err != nil {
		return nil, nil, err
	}
	lifetime, cancel := context.WithCancel(context.Background())
	generation := sha256.Sum256([]byte(policy.Hash() + jsonString(approval) + rand.Text()))
	a := &isolatedRealm{secret: approval.SecretHash, generation: hex.EncodeToString(generation[:]), transport: wire, lifetime: lifetime, cancel: cancel}
	s.fixed = a
	s.client.Transport = a
	return s, a.close, nil
}

func (a *isolatedRealm) providerID() string { return isolatedProvider }

func (a *isolatedRealm) receiptPolicy() string {
	if a.lifetime.Err() != nil {
		return ""
	}
	return a.generation
}

func (a *isolatedRealm) close() {
	a.mu.Lock()
	a.cancel()
	a.mu.Unlock()
	a.pending.Wait()
	a.transport.CloseIdleConnections()
}

func (a *isolatedRealm) permits(id string, c oidcclient.Connection) bool {
	expected := oidcclient.Connection{Issuer: isolatedIssuer, ClientID: isolatedClient, ClientSecret: c.ClientSecret}
	expected.Defaults()
	return a.lifetime.Err() == nil && id == isolatedProvider && sha256.Sum256([]byte(c.ClientSecret)) == a.secret && jsonString(c) == jsonString(expected)
}

func validIsolatedMetadata(m oidcclient.Metadata) bool {
	return m.Issuer == isolatedIssuer && m.AuthorizationEndpoint == protocol+"auth" && m.JWKSURI == protocol+"certs" && m.TokenEndpoint == protocol+"token" && m.IntrospectionEndpoint == protocol+"token/introspect" && (m.EndSessionEndpoint == "" || m.EndSessionEndpoint == protocol+"logout")
}

func (a *isolatedRealm) client() *http.Client {
	return &http.Client{Transport: a, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

func (a *isolatedRealm) discover(ctx context.Context, id string, c oidcclient.Connection) (oidcclient.Metadata, string, error) {
	if !a.permits(id, c) {
		return oidcclient.Metadata{}, "", oidcclient.ErrConnection
	}
	m, keys, err := oidcclient.Discover(ctx, c, a.client(), func(ctx context.Context, raw string) error {
		// Discovery validates browser-navigation metadata (authorization and
		// RP-initiated logout) only for the fixed isolated realm. Actual
		// backchannel RoundTrip admission below remains limited to discovery,
		// JWKS and the fixed introspection operation: metadata validation does
		// not grant the Agent a logout or other new operation.
		switch raw {
		case isolatedIssuer, protocol + "auth", protocol + "certs", protocol + "token", protocol + "token/introspect", protocol + "logout":
			return ctx.Err()
		}
		return oidchttp.ErrTarget
	})
	if err != nil {
		return oidcclient.Metadata{}, "", err
	}
	if !validIsolatedMetadata(m) || a.lifetime.Err() != nil {
		return oidcclient.Metadata{}, "", oidcclient.ErrEndpointPolicy
	}
	return m, keys, nil
}

// A saved receipt is local to this approval. A new instance cannot acquire
// the previous generation's provider merely by pointing at the same DB.
func (a *isolatedRealm) saved(p identitystore.Provider) {
	if p.ID != isolatedProvider {
		return
	}
	if p.Version != 1 || p.AuthRevision != 1 || !p.Enabled {
		a.close()
		return
	}
	digest := sha256.Sum256([]byte(p.DiscoveryJSON))
	a.configured.Store(&digest)
}

func (a *isolatedRealm) runtime(ctx context.Context, p identitystore.Provider, c oidcclient.Connection, callback string) (*oidcclient.Client, error) {
	if p.ID == isolatedProvider && (p.Version != 1 || p.AuthRevision != 1) {
		a.close()
	}
	var m oidcclient.Metadata
	known := a.configured.Load()
	if known == nil || *known != sha256.Sum256([]byte(p.DiscoveryJSON)) ||
		!a.permits(p.ID, c) || callback != isolatedCallback || p.SessionCheckMode != "introspection" ||
		p.IntrospectionEndpoint == nil || *p.IntrospectionEndpoint != protocol+"token/introspect" ||
		json.Unmarshal([]byte(p.DiscoveryJSON), &m) != nil || !validIsolatedMetadata(m) {
		return nil, oidchttp.ErrTarget
	}
	return oidcclient.New(ctx, c, m, a.client(), callback)
}

// Hold the single slot through response consumption. Close cancels the wire,
// joins in-flight work and permanently retires previously returned SDK clients.
func (a *isolatedRealm) RoundTrip(r *http.Request) (*http.Response, error) {
	raw := r.URL.String()
	get := r.Method == "GET" && r.Body == nil && len(r.Header) == 0 && (raw == isolatedIssuer+"/.well-known/openid-configuration" || raw == protocol+"certs")
	post := r.Method == "POST" && a.configured.Load() != nil && r.ContentLength > 0 && r.ContentLength <= 16<<10 && raw == protocol+"token/introspect"
	a.mu.Lock()
	if (!get && !post) || r.Host != r.URL.Host || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 ||
		a.busy || a.lifetime.Err() != nil || r.Context().Err() != nil {
		a.mu.Unlock()
		if r.Body != nil {
			r.Body.Close()
		}
		return nil, oidchttp.ErrTarget
	}
	a.busy = true
	a.pending.Add(1)
	a.mu.Unlock()
	defer func() {
		a.mu.Lock()
		a.busy = false
		a.mu.Unlock()
		a.pending.Done()
	}()
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	stop := context.AfterFunc(a.lifetime, cancel)
	defer stop()
	res, err := a.transport.RoundTrip(r.WithContext(ctx))
	if err != nil {
		return nil, oidchttp.ErrTarget
	}
	defer res.Body.Close()
	if res.StatusCode != 200 || res.Header.Get("Content-Type") != "application/json" || res.Header.Get("Content-Encoding") != "" {
		return nil, oidchttp.ErrResponse
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, (1<<20)+1))
	if err != nil || len(body) > 1<<20 || ctx.Err() != nil || a.lifetime.Err() != nil {
		return nil, oidchttp.ErrResponse
	}
	return &http.Response{StatusCode: 200, Status: "200 OK", Body: io.NopCloser(bytes.NewReader(body)), ContentLength: int64(len(body)), Header: http.Header{"Content-Type": {"application/json"}}}, nil
}
