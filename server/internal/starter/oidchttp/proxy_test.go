package oidchttp

import (
	"bufio"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestExplicitEgressProxyRejectsUnsafeEndpoints(t *testing.T) {
	for _, raw := range []string{"http://user:CANARY_SECRET@127.0.0.1:7890", "socks5://127.0.0.1:7890", "https://127.0.0.1:7890", "http://localhost:7890", "http://8.8.8.8:7890", "http://0.0.0.0:7890", "http://127.0.0.1:0", "http://127.0.0.1:7890/path", "http://127.0.0.1:7890?token=CANARY_SECRET", "http://127.0.0.1:07890", "http://127.1:7890", "http://[::1]:7890"} {
		t.Run(raw, func(t *testing.T) {
			var p Policy
			b, _ := json.Marshal(map[string]string{"egressProxy": raw})
			if err := json.Unmarshal(b, &p); err != nil {
				t.Fatal("policy decode failed")
			}
			if err := p.Validate(); err == nil {
				t.Fatal("unsafe explicit egress proxy accepted")
			}
		})
	}
}

func newCONNECTProxy(t *testing.T, reply string) (*httptest.Server, *atomic.Int32, <-chan string) {
	t.Helper()
	var calls atomic.Int32
	destinations := make(chan string, 16)
	var mu sync.Mutex
	var connections []net.Conn
	var workers sync.WaitGroup
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodConnect {
			w.WriteHeader(405)
			return
		}
		calls.Add(1)
		if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
			t.Error("target credentials reached CONNECT headers")
		}
		destinations <- r.Host
		conn, rw, err := w.(http.Hijacker).Hijack()
		if err != nil {
			return
		}
		mu.Lock()
		connections = append(connections, conn)
		mu.Unlock()
		workers.Add(1)
		defer workers.Done()
		defer conn.Close()
		if reply != "" {
			rw.WriteString(reply)
			rw.Flush()
			return
		}
		upstream, err := net.Dial("tcp", r.Host)
		if err != nil {
			return
		}
		defer upstream.Close()
		mu.Lock()
		connections = append(connections, upstream)
		mu.Unlock()
		rw.WriteString("HTTP/1.1 200 Connection Established\r\n\r\n")
		rw.Flush()
		joined := make(chan struct{})
		go func() { io.Copy(upstream, rw); upstream.Close(); conn.Close(); close(joined) }()
		io.Copy(conn, upstream)
		conn.Close()
		upstream.Close()
		<-joined
	}))
	t.Cleanup(func() {
		server.Close()
		mu.Lock()
		for _, c := range connections {
			c.Close()
		}
		mu.Unlock()
		workers.Wait()
	})
	return server, &calls, destinations
}

func localIssuerTLS(t *testing.T, dnsName string, handler http.Handler) (*httptest.Server, *x509.CertPool) {
	t.Helper()
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal("test key generation failed")
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{dnsName}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1")}, NotBefore: time.Now().Add(-time.Hour), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, err := x509.CreateCertificate(rand.Reader, template, template, pub, key)
	if err != nil {
		t.Fatal("test certificate failed")
	}
	certificate, _ := x509.ParseCertificate(der)
	roots := x509.NewCertPool()
	roots.AddCert(certificate)
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}, MinVersion: tls.VersionTLS12}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server, roots
}

func proxyFixtureClient(t *testing.T, targetServer *httptest.Server, roots *x509.CertPool, proxyURL string) (*http.Client, string) {
	t.Helper()
	port, _ := strconv.Atoi(strings.TrimPrefix(targetServer.URL, "https://127.0.0.1:"))
	p := Policy{AllowedPrivateTargets: []PrivateTarget{{Host: "localhost", Port: port, CIDRs: []string{"127.0.0.1/32", "::1/128"}}}, AllowedHTTPSPorts: []int{port}, EgressProxy: proxyURL}
	client, err := New(p)
	if err != nil {
		t.Fatal("valid fixture policy rejected")
	}
	internal := client.Transport.(*transport)
	internal.resolveIPs = func(context.Context, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("127.0.0.1")}, nil
	}
	target, err := p.target("https://localhost:" + strconv.Itoa(port))
	if err != nil {
		t.Fatal("fixture target rejected")
	}
	route, err := internal.routeTransport(target)
	if err != nil {
		t.Fatal("explicit proxy route rejected")
	}
	route.TLSClientConfig.RootCAs = roots
	internal.routes["https://localhost:"+strconv.Itoa(port)] = route
	t.Cleanup(route.CloseIdleConnections)
	if route.Proxy != nil || route.MaxConnsPerHost != 8 || route.TLSHandshakeTimeout != 3*time.Second || route.ResponseHeaderTimeout != 3*time.Second || client.Timeout != 5*time.Second {
		t.Fatal("transport limits or environment proxy behavior changed")
	}
	return client, "https://localhost:" + strconv.Itoa(port)
}

func TestExplicitProxyCONNECTKeepsTLSHostCredentialsAndPool(t *testing.T) {
	var requests atomic.Int32
	target, roots := localIssuerTLS(t, "localhost", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		if r.TLS.ServerName != "localhost" || !strings.HasPrefix(r.Host, "localhost:") || r.Header.Get("Authorization") != "Bearer SYNTHETIC_TARGET_CANARY" || r.Header.Get("Cookie") != "fixture=SYNTHETIC_TARGET_CANARY" {
			t.Error("TLS identity, Host or target headers changed")
		}
		w.Write([]byte("actual TLS target"))
	}))
	proxy, calls, destinations := newCONNECTProxy(t, "")
	client, origin := proxyFixtureClient(t, target, roots, proxy.URL)
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	for i := 0; i < 2; i++ {
		req, _ := http.NewRequest("GET", origin+"/endpoint", nil)
		req.Header.Set("Authorization", "Bearer SYNTHETIC_TARGET_CANARY")
		req.Header.Set("Cookie", "fixture=SYNTHETIC_TARGET_CANARY")
		original := req.URL.String()
		r, err := client.Do(req)
		if err != nil {
			t.Fatal("explicit CONNECT TLS request failed", err)
		}
		b, err := io.ReadAll(r.Body)
		r.Body.Close()
		if err != nil || string(b) != "actual TLS target" || req.URL.String() != original {
			t.Fatal("request or response contract changed")
		}
	}
	if calls.Load() != 1 || requests.Load() != 2 {
		t.Fatal("original-host connection reuse lost")
	}
	if destination := <-destinations; destination != strings.TrimPrefix(target.URL, "https://") {
		t.Fatal("CONNECT delegated target DNS or used wrong IP")
	}
}

func TestExplicitProxyRejectsRebindingBeforeProxyConnection(t *testing.T) {
	for _, addresses := range [][]string{{"127.0.0.1"}, {"8.8.8.8", "127.0.0.1"}, {"::ffff:127.0.0.1"}, {"169.254.169.254"}, {"192.168.1.5"}} {
		t.Run(strings.Join(addresses, ","), func(t *testing.T) {
			proxy, calls, _ := newCONNECTProxy(t, "")
			client, err := New(Policy{EgressProxy: proxy.URL})
			if err != nil {
				t.Fatal("proxy policy rejected")
			}
			client.Transport.(*transport).resolveIPs = func(context.Context, string) ([]netip.Addr, error) {
				out := []netip.Addr{}
				for _, s := range addresses {
					out = append(out, netip.MustParseAddr(s))
				}
				return out, nil
			}
			request, _ := http.NewRequest("GET", "https://8.8.8.8/private?token=SYNTHETIC_TARGET_CANARY", nil)
			_, err = client.Transport.RoundTrip(request)
			if err == nil || !errors.Is(err, ErrTarget) || calls.Load() != 0 || strings.Contains(err.Error(), "SYNTHETIC_TARGET_CANARY") {
				t.Fatal("rebound target reached proxy or leaked input")
			}
		})
	}
}

func TestExplicitProxyRejectsWrongTLSHostname(t *testing.T) {
	var requests atomic.Int32
	target, roots := localIssuerTLS(t, "wrong.example", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests.Add(1) }))
	proxy, _, _ := newCONNECTProxy(t, "")
	client, origin := proxyFixtureClient(t, target, roots, proxy.URL)
	if _, err := client.Get(origin); err == nil || !errors.Is(err, ErrTarget) || requests.Load() != 0 {
		t.Fatal("proxy disabled target TLS hostname verification")
	}
}

func TestExplicitProxyRefusalAndHeaderBoundFailClosed(t *testing.T) {
	for _, reply := range []string{"HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: 0\r\n\r\n", "HTTP/1.1 200 Connection Established\r\nContent-Length: 1\r\n\r\nx", "HTTP/1.1 200 Connection Established\r\nX-Fill: " + strings.Repeat("x", 33<<10) + "\r\n\r\n"} {
		t.Run(strconv.Itoa(len(reply)), func(t *testing.T) {
			proxy, _, _ := newCONNECTProxy(t, reply)
			client, err := New(Policy{EgressProxy: proxy.URL})
			if err != nil {
				t.Fatal("proxy policy rejected")
			}
			if _, err = client.Get("https://8.8.8.8/"); err == nil || !errors.Is(err, ErrTarget) {
				t.Fatal("invalid proxy response accepted")
			}
		})
	}
}

func TestExplicitProxyCancellationClosesAndJoinsPendingCONNECT(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal("proxy listener unavailable")
	}
	t.Cleanup(func() { listener.Close() })
	seen, closed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(closed)
		conn, e := listener.Accept()
		if e != nil {
			return
		}
		defer conn.Close()
		if _, e = http.ReadRequest(bufio.NewReader(conn)); e != nil {
			return
		}
		close(seen)
		io.Copy(io.Discard, conn)
	}()
	p := Policy{EgressProxy: "http://" + listener.Addr().String()}
	c, err := New(p)
	if err != nil {
		t.Fatal("proxy rejected")
	}
	tr := c.Transport.(*transport)
	target, err := p.target("https://8.8.8.8")
	if err != nil {
		t.Fatal("target rejected")
	}
	route, err := tr.routeTransport(target)
	if err != nil {
		t.Fatal("route rejected")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		conn, e := route.DialContext(ctx, "tcp", "8.8.8.8:443")
		if conn != nil {
			conn.Close()
		}
		result <- e
	}()
	select {
	case <-seen:
	case <-time.After(time.Second):
		t.Fatal("CONNECT not observed")
	}
	cancel()
	select {
	case e := <-result:
		if e == nil {
			t.Fatal("cancelled CONNECT succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled CONNECT did not join")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("proxy socket retained after cancellation")
	}
}

func TestEgressProxyDefaultPolicyHashCompatibility(t *testing.T) {
	legacy := []byte(`{"development":false,"allowedHttpsPorts":[8443],"allowedPrivateTargets":null}`)
	digest := sha256.Sum256(legacy)
	p := Policy{AllowedHTTPSPorts: []int{8443}}
	if p.Hash() != hex.EncodeToString(digest[:]) {
		t.Fatal("absent proxy changed existing policy receipts")
	}
	p.EgressProxy = "http://127.0.0.1:7890"
	if p.Hash() == hex.EncodeToString(digest[:]) {
		t.Fatal("explicit proxy missing from deployment policy binding")
	}
}
