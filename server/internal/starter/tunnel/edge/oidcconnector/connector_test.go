package oidcconnector

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httptrace"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	jose "github.com/go-jose/go-jose/v4"
)

type fixture struct {
	cfg          Config
	policy       oidchttp.Policy
	key          [32]byte
	metadata     oidcclient.Metadata
	jwks         jose.JSONWebKeySet
	reads, certs atomic.Int32
}

func certificates(t *testing.T) ([]byte, tls.Certificate) {
	t.Helper()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, ca, ca, pub, priv)
	if err != nil {
		t.Fatal(err)
	}
	leaf, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	server := &x509.Certificate{SerialNumber: big.NewInt(2), DNSNames: []string{"idp.example.test"}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter}
	cert, err := x509.CreateCertificate(rand.Reader, server, ca, leaf, priv)
	if err != nil {
		t.Fatal(err)
	}
	return der, tls.Certificate{Certificate: [][]byte{cert}, PrivateKey: key}
}

func newFixture(t *testing.T, override func(http.ResponseWriter, *http.Request) bool) *fixture {
	t.Helper()
	f := &fixture{}
	rand.Read(f.key[:])
	ca, cert := certificates(t)
	signing, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	f.jwks.Keys = []jose.JSONWebKey{{Key: &signing.PublicKey, Use: "sig", Algorithm: "RS256"}}
	s := httptest.NewUnstartedServer(nil)
	t.Cleanup(s.Close)
	addr := s.Listener.Addr().(*net.TCPAddr).AddrPort()
	host := "idp.example.test"
	authority := net.JoinHostPort(host, strconv.Itoa(int(addr.Port())))
	issuer := "https://" + authority + "/realms/business"
	base := issuer + "/protocol/openid-connect/"
	f.cfg = Config{true, Binding{"app", "deploy-a", "client-a"}, sha256.Sum256(f.key[:]), issuer, addr.Addr(), ca}
	f.policy = oidchttp.Policy{AllowedHTTPSPorts: []int{int(addr.Port())}, AllowedPrivateTargets: []oidchttp.PrivateTarget{{Host: host, Port: int(addr.Port()), CIDRs: []string{netip.PrefixFrom(addr.Addr(), addr.Addr().BitLen()).String()}}}}
	f.metadata = oidcclient.Metadata{Issuer: issuer, AuthorizationEndpoint: base + "auth", TokenEndpoint: base + "token", IntrospectionEndpoint: base + "token/introspect", JWKSURI: base + "certs", SigningAlgs: []string{"RS256"}}
	s.Config.ErrorLog = log.New(io.Discard, "", 0)
	s.TLS = &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12}
	s.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.reads.Add(1)
		if r.TLS == nil || r.TLS.ServerName != host || r.Host != authority || r.Method != "GET" || r.ContentLength != 0 || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("unexpected transport or credentials")
		}
		if override != nil && override(w, r) {
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.RequestURI {
		case "/realms/business/.well-known/openid-configuration":
			w.Header().Set("Set-Cookie", "synthetic=unused")
			json.NewEncoder(w).Encode(f.metadata)
		case "/realms/business/protocol/openid-connect/certs":
			f.certs.Add(1)
			json.NewEncoder(w).Encode(f.jwks)
		default:
			t.Error("unexpected action")
			w.WriteHeader(404)
		}
	})
	s.StartTLS()
	return f
}

func (f *fixture) open(t *testing.T) *Connector {
	t.Helper()
	c, err := New(f.cfg, f.policy)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(c.Close)
	return c
}

func TestApprovedRealm(t *testing.T) {
	f := newFixture(t, nil)
	c := f.open(t)
	// Changing the config after construction must not retarget a running check.
	clear(f.cfg.CA)
	f.policy.AllowedPrivateTargets[0].CIDRs[0] = "invalid"
	ctx := httptrace.WithClientTrace(t.Context(), &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { t.Error("caller obtained connection") }})
	if err := c.Check(ctx, f.cfg.Binding, f.key); err != nil || f.reads.Load() != 2 || f.certs.Load() != 1 {
		t.Fatalf("check %v, requests %d certs %d", err, f.reads.Load(), f.certs.Load())
	}
}

func TestBindingBeforeNetwork(t *testing.T) {
	f := newFixture(t, nil)
	c := f.open(t)
	for _, b := range []Binding{{"other", "deploy-a", "client-a"}, {"app", "deploy-b", "client-a"}, {"app", "deploy-a", "client-b"}} {
		if c.Check(t.Context(), b, f.key) != ErrDenied {
			t.Fatal("wrong binding")
		}
	}
	if c.Check(t.Context(), f.cfg.Binding, [32]byte{}) != ErrDenied {
		t.Fatal("wrong key")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if c.Check(ctx, f.cfg.Binding, f.key) != ErrUnavailable {
		t.Fatal("already canceled")
	}
	for _, mutate := range []func(*Config){
		func(c *Config) { c.Enabled = false },
		func(c *Config) { c.Binding.Caller = "*" },
		func(c *Config) { c.Binding.Deployment = "" },
		func(c *Config) { c.Binding.ClientID = "" },
		func(c *Config) { c.KeyHash = [32]byte{} },
		func(c *Config) { c.KeyHash = sha256.Sum256(make([]byte, 32)) },
		func(c *Config) { c.CA = nil },
		func(c *Config) { c.Address = netip.Addr{} },
		func(c *Config) { c.Address = c.Address.Next() },
	} {
		cfg := f.cfg
		mutate(&cfg)
		if _, err := New(cfg, f.policy); err != ErrDenied {
			t.Fatal("invalid configuration")
		}
	}
	for _, issuer := range []string{
		strings.Replace(f.cfg.Issuer, "https:", "http:", 1), strings.Replace(f.cfg.Issuer, "business", "Master", 1),
		strings.Replace(f.cfg.Issuer, "idp.", "user@idp.", 1), strings.Replace(f.cfg.Issuer, "business", "%62usiness", 1),
		f.cfg.Issuer + "/../admin", f.cfg.Issuer + "?", f.cfg.Issuer + "#fragment", f.cfg.Issuer + "/",
	} {
		cfg := f.cfg
		cfg.Issuer = issuer
		if _, err := New(cfg, f.policy); err != ErrDenied {
			t.Fatal("unexpected issuer accepted")
		}
	}
	for _, p := range []oidchttp.Policy{{AllowedHTTPSPorts: f.policy.AllowedHTTPSPorts}, {AllowedPrivateTargets: f.policy.AllowedPrivateTargets}, {Development: true, AllowedHTTPSPorts: f.policy.AllowedHTTPSPorts, AllowedPrivateTargets: f.policy.AllowedPrivateTargets}} {
		if _, err := New(f.cfg, p); err != ErrDenied {
			t.Fatal("invalid policy accepted")
		}
	}
	if f.reads.Load() != 0 {
		t.Fatal("unexpected request")
	}
}

func TestWrongTrust(t *testing.T) {
	for _, name := range []string{"ca", "hostname"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, nil)
			if name == "ca" {
				f.cfg.CA, _ = certificates(t)
			} else {
				f.cfg.Issuer = strings.Replace(f.cfg.Issuer, "idp.", "other.", 1)
				f.policy.AllowedPrivateTargets[0].Host = "other.example.test"
			}
			if f.open(t).Check(t.Context(), f.cfg.Binding, f.key) != ErrUnavailable || f.reads.Load() != 0 {
				t.Fatal("untrusted TLS reached HTTP")
			}
		})
	}
}

func TestFixedWireActions(t *testing.T) {
	f := newFixture(t, nil)
	c := f.open(t)
	for _, mutate := range []func(*http.Request){
		func(r *http.Request) { r.Method = http.MethodConnect }, func(r *http.Request) { r.Method = http.MethodPost },
		func(r *http.Request) { r.URL.Path = "/admin" }, func(r *http.Request) { r.URL.RawQuery = "other=1" },
		func(r *http.Request) { r.Header.Set("Authorization", "synthetic") }, func(r *http.Request) { r.Host = "other.example.test" },
		func(r *http.Request) { r.Body = io.NopCloser(strings.NewReader("synthetic")) },
	} {
		req, err := http.NewRequestWithContext(t.Context(), "GET", f.metadata.JWKSURI, nil)
		if err != nil {
			t.Fatal(err)
		}
		mutate(req)
		if _, err := c.client.Transport.RoundTrip(req); err != oidchttp.ErrTarget {
			t.Fatal("unexpected wire action")
		}
	}
	if f.reads.Load() != 0 {
		t.Fatal("unexpected request")
	}
}

func TestMetadataBinding(t *testing.T) {
	for name, mutate := range map[string]func(*oidcclient.Metadata){
		"issuer": func(m *oidcclient.Metadata) { m.Issuer += "-other" },
		"swap": func(m *oidcclient.Metadata) {
			m.TokenEndpoint, m.AuthorizationEndpoint = m.AuthorizationEndpoint, m.TokenEndpoint
		},
		"realm":         func(m *oidcclient.Metadata) { m.JWKSURI = strings.Replace(m.JWKSURI, "business", "other", 1) },
		"introspection": func(m *oidcclient.Metadata) { m.IntrospectionEndpoint = "" },
		"algorithm":     func(m *oidcclient.Metadata) { m.SigningAlgs = []string{"none"} },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, nil)
			mutate(&f.metadata)
			if f.open(t).Check(t.Context(), f.cfg.Binding, f.key) != ErrUnavailable || f.reads.Load() != 1 {
				t.Fatal("metadata not rejected before certs")
			}
		})
	}
}

func TestBoundedFailureAndExplicitRecovery(t *testing.T) {
	for name, fail := range map[string]func(http.ResponseWriter){
		"redirect": func(w http.ResponseWriter) {
			w.Header().Set("Location", "/realms/business/protocol/openid-connect/certs")
			w.WriteHeader(302)
		},
		"unavailable": func(w http.ResponseWriter) { http.Error(w, "synthetic private error", 503) },
		"headers": func(w http.ResponseWriter) {
			w.Header().Set("X-Too-Big", strings.Repeat("x", 64<<10))
		},
		"chunked": func(w http.ResponseWriter) { w.(http.Flusher).Flush(); io.WriteString(w, strings.Repeat(" ", 1<<20)) },
		"length":  func(w http.ResponseWriter) { w.Header().Set("Content-Length", "1048577"); w.WriteHeader(200) },
	} {
		t.Run(name, func(t *testing.T) {
			var failed atomic.Bool
			f := newFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
				if failed.Swap(true) {
					return false
				}
				fail(w)
				return name != "chunked" && name != "headers"
			})
			c := f.open(t)
			if c.Check(t.Context(), f.cfg.Binding, f.key) != ErrUnavailable || f.reads.Load() != 1 {
				t.Fatal("failure was not closed or was replayed")
			}
			if c.Check(t.Context(), f.cfg.Binding, f.key) != nil || f.reads.Load() != 3 {
				t.Fatal("recovery failed")
			}
		})
	}
}

func TestRejectPrivateOrUnusableKeys(t *testing.T) {
	for _, name := range []string{"private", "encryption", "empty"} {
		t.Run(name, func(t *testing.T) {
			f := newFixture(t, nil)
			switch name {
			case "private":
				_, priv, err := ed25519.GenerateKey(rand.Reader)
				if err != nil {
					t.Fatal(err)
				}
				f.jwks.Keys = append(f.jwks.Keys, jose.JSONWebKey{Key: priv})
			case "encryption":
				f.jwks.Keys[0].Use = "enc"
			case "empty":
				f.jwks.Keys = nil
			}
			if f.open(t).Check(t.Context(), f.cfg.Binding, f.key) != ErrUnavailable || f.certs.Load() != 1 {
				t.Fatal("invalid key set accepted")
			}
		})
	}
}

func TestLifecycle(t *testing.T) {
	for _, stop := range []string{"cancel", "close", "deadline"} {
		t.Run(stop, func(t *testing.T) {
			entered, exited := make(chan struct{}), make(chan struct{})
			var blocked atomic.Bool
			f := newFixture(t, func(w http.ResponseWriter, r *http.Request) bool {
				if !strings.HasSuffix(r.URL.Path, "/certs") || blocked.Swap(true) {
					return false
				}
				w.(http.Flusher).Flush()
				close(entered)
				select {
				case <-r.Context().Done():
				case <-time.After(9 * time.Second):
					t.Error("upstream was not canceled")
				}
				close(exited)
				return true
			})
			c := f.open(t)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			result := make(chan error, 1)
			go func() { result <- c.Check(ctx, f.cfg.Binding, f.key) }()
			select {
			case <-entered:
			case <-time.After(3 * time.Second):
				t.Fatal("certs request not observed")
			}
			if c.Check(t.Context(), f.cfg.Binding, f.key) != ErrUnavailable || f.reads.Load() != 2 {
				t.Fatal("busy check not rejected")
			}
			switch stop {
			case "close":
				c.Close()
				c.Close()
			case "cancel":
				cancel()
			}
			select {
			case err := <-result:
				if err != ErrUnavailable {
					t.Fatal("late success")
				}
			case <-time.After(7 * time.Second):
				t.Fatal("operation still active")
			}
			select {
			case <-exited:
			case <-time.After(2 * time.Second):
				t.Fatal("upstream still active")
			}
			if stop == "close" {
				if c.Check(t.Context(), f.cfg.Binding, f.key) != ErrUnavailable || f.reads.Load() != 2 {
					t.Fatal("closed connector reused")
				}
			} else if c.Check(t.Context(), f.cfg.Binding, f.key) != nil || f.reads.Load() != 4 {
				t.Fatal("explicit recovery failed")
			}
		})
	}
}
