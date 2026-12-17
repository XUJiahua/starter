//go:build oidcisolation

// Test-only processes for scripts/verify-oidc-isolation.mjs. No production route.
package edge

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
)

const opName = "idp.example.test"
const issuer = "https://idp.example.test:8443/realms/business"
const action = "/realms/business/protocol/openid-connect/token/introspect"
const clientID = "isolation-control"
const callback = "https://control.example.test/api/starter/auth/oidc/ab912d33-5c4a-4e49-a481-aea57085820b/callback"

type leaf struct {
	Cert, Key []byte
}

func (l leaf) pair() tls.Certificate {
	return tls.Certificate{Certificate: [][]byte{l.Cert}, PrivateKey: ed25519.PrivateKey(l.Key)}
}

type locations struct {
	OP, Control, Agent netip.Addr
}
type compartment struct {
	locations
	Root, RealmRoot                    []byte
	Server, SDK, Unapproved            leaf
	Device, Secret, Token              string
	SecretHash, CallerHash, DeviceHash [32]byte
}

func check(t *testing.T, stage string, ok bool) {
	t.Helper()
	if !ok {
		t.Fatal(stage)
	}
}

func input(t *testing.T) compartment {
	var c compartment
	check(t, "material", json.NewDecoder(io.LimitReader(os.Stdin, 16384)).Decode(&c) == nil)
	for _, ip := range []netip.Addr{c.OP, c.Control, c.Agent} {
		check(t, "address", netip.MustParsePrefix("10.203.0.0/16").Contains(ip))
	}
	return c
}

func (c compartment) roots(t *testing.T) *x509.CertPool {
	ca, err := x509.ParseCertificate(c.Root)
	check(t, "root", err == nil && ca.IsCA)
	pool := x509.NewCertPool()
	pool.AddCert(ca)
	return pool
}

// The operator runs this once in an empty private directory outside every
// mount. No CA key is serialized. Role inputs go only to their own stdin.
func TestIsolationIssue(t *testing.T) {
	loc := input(t).locations
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	check(t, "ca", err == nil)
	ca := &x509.Certificate{SerialNumber: big.NewInt(1), IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(10 * time.Minute)}
	root, err := x509.CreateCertificate(rand.Reader, ca, ca, pub, key)
	check(t, "root", err == nil)
	issue := func(id int64, name string) leaf {
		public, private, err := ed25519.GenerateKey(rand.Reader)
		check(t, "key", err == nil)
		cert := &x509.Certificate{SerialNumber: big.NewInt(id), DNSNames: []string{name}, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter}
		if name == "control-sdk.example.test" || name == "unapproved.example.test" {
			cert.ExtKeyUsage = []x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}
		}
		der, err := x509.CreateCertificate(rand.Reader, cert, ca, public, key)
		check(t, "cert", err == nil)
		return leaf{der, private}
	}
	sdk := issue(2, "control-sdk.example.test")
	device, secret, token := rand.Text(), rand.Text(), rand.Text()
	for role, c := range map[string]compartment{
		"idp":     {Server: issue(3, opName), Secret: secret, Token: token},
		"agent":   {Server: issue(4, "connector.example.test"), Device: device, SecretHash: sha256.Sum256([]byte(secret)), CallerHash: sha256.Sum256(sdk.Cert)},
		"control": {Server: issue(5, "control.example.test"), SDK: sdk, Unapproved: issue(6, "unapproved.example.test"), Secret: secret, Token: token, DeviceHash: sha256.Sum256([]byte(device))},
	} {
		c.locations = loc
		c.Root = root
		f, err := os.OpenFile(role, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		check(t, "create", err == nil)
		err = json.NewEncoder(f).Encode(c)
		check(t, "write", f.Close() == nil && err == nil)
	}
}

func listen(t *testing.T, addr string, cfg *tls.Config, h http.Handler) {
	l, err := tls.Listen("tcp4", addr, cfg)
	check(t, "listen", err == nil)
	s := &http.Server{Handler: h, ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second, MaxHeaderBytes: 32 << 10, ErrorLog: log.New(io.Discard, "", 0)}
	s.SetKeepAlivesEnabled(false)
	done := make(chan error, 1)
	go func() { done <- s.Serve(l) }()
	t.Cleanup(func() { s.Close(); check(t, "server close", errors.Is(<-done, http.ErrServerClosed)) })
}

func ready(t *testing.T) {
	check(t, "ready", os.WriteFile("/tmp/ready", nil, 0600) == nil)
}

func waitFor(t *testing.T, condition func() bool) {
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for !condition() {
		select {
		case <-ctx.Done():
			t.Fatal("readiness")
		case <-ticker.C:
		}
	}
}

func stopped() bool { _, err := os.Stat("/tmp/done"); return err == nil }

func TestIsolationOP(t *testing.T) {
	c := input(t)
	var hits, valid atomic.Int32
	listen(t, c.OP.String()+":8443", &tls.Config{Certificates: []tls.Certificate{c.Server.pair()}, MinVersion: tls.VersionTLS12}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		user, pass, ok := r.BasicAuth()
		remote, _, _ := net.SplitHostPort(r.RemoteAddr)
		body, err := io.ReadAll(io.LimitReader(r.Body, 16385))
		if !ok || user != clientID || pass != c.Secret || remote != c.Agent.String() || r.Host != opName+":8443" || r.TLS.ServerName != opName || r.Method != "POST" || r.RequestURI != action || err != nil || string(body) != "token="+c.Token {
			w.WriteHeader(403)
			return
		}
		valid.Add(1)
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"active": true, "iss": issuer, "sub": "synthetic-sub", "client_id": clientID, "exp": time.Now().Add(time.Minute).Unix()})
	}))
	ready(t)
	waitFor(t, stopped)
	check(t, "OP count", hits.Load() == 1 && valid.Load() == 1)
}

func TestIsolationDenied(t *testing.T) {
	c := input(t)
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp4", c.OP.String()+":8443")
	if conn != nil {
		conn.Close()
		t.Fatal("unexpected direct route")
	}
	switch {
	case errors.Is(err, syscall.ENETUNREACH):
		t.Log("direct=network-unreachable")
	case errors.Is(err, syscall.EHOSTUNREACH):
		t.Log("direct=host-unreachable")
	case errors.Is(err, context.DeadlineExceeded):
		t.Log("direct=timeout")
	default:
		t.Fatal("unexpected direct socket failure")
	}
}

func TestIsolationReachable(t *testing.T) {
	c := input(t)
	d := tls.Dialer{Config: &tls.Config{ServerName: opName, RootCAs: c.roots(t), MinVersion: tls.VersionTLS12}}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	conn, err := d.DialContext(ctx, "tcp4", c.OP.String()+":8443")
	check(t, "agent TLS", err == nil)
	conn.Close()
}

const connectorAddr = "127.0.0.1:9443"
const deviceID = "isolated-agent-generation-1"
const pathWSS = "/api/starter/tunnel/agent/connect"

func TestIsolationAgent(t *testing.T) {
	c := input(t)
	binding := oidchttp.SDKBinding{Caller: "control-sdk", Deployment: "isolated", ClientID: clientID}
	policy := oidchttp.Policy{AllowedHTTPSPorts: []int{8443}, AllowedPrivateTargets: []oidchttp.PrivateTarget{{Host: opName, Port: 8443, CIDRs: []string{c.OP.String() + "/32"}}}}
	// Local capability stays inside this agent. The peer must separately prove
	// possession of this deployment's exact SDK certificate over the WSS stream.
	var key [32]byte
	rand.Read(key[:])
	var metadata http.RoundTripper
	var metadataHits atomic.Int32
	ca := c.Root
	if c.RealmRoot != nil {
		ca = c.RealmRoot
		var err error
		metadata, err = policy.RealmTransport(issuer, c.OP, ca)
		check(t, "metadata policy", err == nil)
	}
	channel, err := policy.OpenBackchannel(oidchttp.SDKApproval{Enabled: true, Binding: binding, Issuer: issuer, Callback: callback, Address: c.OP, CA: ca, Mode: "introspection", KeyHash: sha256.Sum256(key[:]), SecretHash: c.SecretHash}, binding, key)
	check(t, "approval", err == nil)
	defer channel.Close()
	var mismatched atomic.Int32
	cfg := &tls.Config{Certificates: []tls.Certificate{c.Server.pair()}, MinVersion: tls.VersionTLS12, ClientAuth: tls.RequireAndVerifyClientCert, ClientCAs: c.roots(t), VerifyConnection: func(s tls.ConnectionState) error {
		if s.ServerName != "connector.example.test" || len(s.PeerCertificates) != 1 {
			return ErrDenied
		}
		if sha256.Sum256(s.PeerCertificates[0].Raw) != c.CallerHash {
			mismatched.Add(1)
			return ErrDenied
		}
		return nil
	}}
	var accepted, denied atomic.Int32
	var busy atomic.Bool
	listen(t, connectorAddr, cfg, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		read := metadata != nil && r.Method == "GET" && (r.RequestURI == "/realms/business/.well-known/openid-configuration" || r.RequestURI == "/realms/business/protocol/openid-connect/certs") && r.ContentLength == 0
		post := r.Method == "POST" && r.RequestURI == action && r.ContentLength > 0 && r.ContentLength <= 16<<10
		if r.Host != opName+":8443" || (!read && !post) || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 {
			w.WriteHeader(400)
			return
		}
		// Hold admission across RoundTrip and Close, including the response handoff.
		if !busy.CompareAndSwap(false, true) {
			w.WriteHeader(429)
			return
		}
		defer busy.Store(false)
		if read {
			if !serveMetadata(w, r, metadata) {
				t.Error("metadata request rejected")
			}
			metadataHits.Add(1)
			return
		}
		// Remove only the fixed net/http framing. OpenBackchannel checks the rest.
		req, err := http.NewRequestWithContext(r.Context(), "POST", "https://"+opName+":8443"+action, r.Body)
		if err != nil {
			w.WriteHeader(400)
			return
		}
		req.ContentLength = r.ContentLength
		req.Header = r.Header.Clone()
		req.Header.Del("Content-Length")
		if req.Header.Get("Connection") == "close" && len(req.Header.Values("Connection")) == 1 {
			req.Header.Del("Connection")
		}
		if req.Header.Get("User-Agent") == "Go-http-client/1.1" && len(req.Header.Values("User-Agent")) == 1 {
			req.Header.Del("User-Agent")
		}
		resp, err := channel.RoundTrip(req)
		if err != nil {
			denied.Add(1)
			w.WriteHeader(403)
			return
		}
		defer resp.Body.Close()
		// A single grant. Revoke before returning the verified bounded response.
		channel.Close()
		accepted.Add(1)
		w.Header().Set("Content-Type", "application/json")
		io.Copy(w, resp.Body)
	}))
	local, err := NewPolicy([]Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{9443}}}, nil)
	check(t, "local policy", err == nil)
	dialer := &websocket.Dialer{Proxy: nil, TLSClientConfig: &tls.Config{RootCAs: c.roots(t), ServerName: "control.example.test", MinVersion: tls.VersionTLS12}, HandshakeTimeout: 5 * time.Second}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	target := "wss://" + c.Control.String() + ":8443" + pathWSS
	var handshake *handshakeFailure
	err = connectTunnel(ctx, target, http.Header{"Authorization": {"Bearer " + rand.Text()}}, dialer, local.DialContext, cancel)
	check(t, "device refusal", errors.As(err, &handshake) && handshake.status == http.StatusUnauthorized)
	done := make(chan error, 1)
	go func() {
		done <- connectTunnel(ctx, target, http.Header{"Authorization": {"Bearer " + c.Device}}, dialer, local.DialContext, func() {
			if os.WriteFile("/tmp/ready", nil, 0600) != nil {
				cancel()
			}
		})
	}()
	waitFor(t, stopped)
	cancel()
	check(t, "WSS shutdown", <-done == nil)
	if metadata != nil {
		check(t, "KC request counts", metadataHits.Load() == 2 && accepted.Load() == 1 && denied.Load() == 1 && mismatched.Load() == 1)
	} else {
		check(t, "agent counts", accepted.Load() == 1 && denied.Load() == 2 && mismatched.Load() == 1)
	}
}

func TestIsolationControl(t *testing.T) {
	c := input(t)
	var admitted atomic.Bool
	broker := remotedialer.New(func(r *http.Request) (string, bool, error) {
		bearer, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		return deviceID, ok && r.RequestURI == pathWSS && len(r.Header.Values("Authorization")) == 1 && sha256.Sum256([]byte(bearer)) == c.DeviceHash && admitted.CompareAndSwap(false, true), nil
	}, func(w http.ResponseWriter, _ *http.Request, code int, _ error) { w.WriteHeader(code) })
	listen(t, c.Control.String()+":8443", &tls.Config{Certificates: []tls.Certificate{c.Server.pair()}, MinVersion: tls.VersionTLS12}, broker)
	ready(t)
	waitFor(t, func() bool { return broker.HasSession(deviceID) })
	dial := broker.Dialer(deviceID)
	invoke := func(identity leaf, secret string) error {
		cfg := &tls.Config{RootCAs: c.roots(t), MinVersion: tls.VersionTLS12, ServerName: "connector.example.test"}
		if identity.Key != nil {
			cfg.Certificates = []tls.Certificate{identity.pair()}
		}
		tr := &http.Transport{TLSClientConfig: cfg, DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 32 << 10, MaxConnsPerHost: 1, TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 3 * time.Second,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				if network != "tcp" || address != opName+":8443" {
					return nil, ErrDenied
				}
				return dial(ctx, "tcp", connectorAddr)
			}}
		defer tr.CloseIdleConnections()
		client := &http.Client{Transport: tr, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
		conn := oidcclient.Connection{Issuer: issuer, ClientID: clientID, ClientSecret: secret}
		conn.Defaults()
		sdk, err := oidcclient.New(t.Context(), conn, oidcclient.Metadata{Issuer: issuer, IntrospectionEndpoint: "https://" + opName + ":8443" + action}, client, callback)
		check(t, "sdk", err == nil)
		_, err = sdk.Introspect(t.Context(), c.Token, "synthetic-sub")
		return err
	}
	check(t, "device alone", invoke(leaf{}, c.Secret) != nil)
	check(t, "unapproved SDK", invoke(c.Unapproved, c.Secret) != nil)
	check(t, "wrong secret", invoke(c.SDK, rand.Text()) != nil)
	if c.RealmRoot != nil {
		proveRealm(t, c, func(ctx context.Context) (net.Conn, error) { return dial(ctx, "tcp", connectorAddr) })
	} else {
		check(t, "approved SDK", invoke(c.SDK, c.Secret) == nil)
		check(t, "after close", invoke(c.SDK, c.Secret) != nil)
	}
	check(t, "completed", os.WriteFile("/tmp/complete", nil, 0600) == nil)
	waitFor(t, func() bool { return !broker.HasSession(deviceID) })
}
