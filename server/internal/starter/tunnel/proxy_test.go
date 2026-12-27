package tunnel

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"errors"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func proxyTLSFixture(t *testing.T, handler http.Handler) (*httptest.Server, *x509.CertPool) {
	t.Helper()
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: pkix.Name{CommonName: "private.test"}, DNSNames: []string{"private.test"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, BasicConstraintsValid: true}
	der, e := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	cert, e := x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	roots := x509.NewCertPool()
	roots.AddCert(cert)
	server := httptest.NewUnstartedServer(handler)
	server.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
	server.StartTLS()
	t.Cleanup(server.Close)
	return server, roots
}
func TestProxyPreservesPublicAuthorityWhileVerifyingPrivateSNI(t *testing.T) {
	upstream, roots := proxyTLSFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != "edge.example" || r.Header.Get("Origin") != "https://edge.example" || r.TLS.ServerName != "private.test" {
			http.Error(w, "authority mismatch", 400)
			return
		}
		if r.Header.Get("Forwarded") != "" || r.Header.Get("X-Forwarded-Host") != "" || r.Header.Get("X-Token") != "" || r.Header.Get("Authorization") != "" || r.Header.Get("X-Identity-Subject") != "" {
			http.Error(w, "identity header leaked", 400)
			return
		}
		for _, c := range r.Cookies() {
			if reservedCookie(c.Name) {
				http.Error(w, "reserved cookie leaked", 400)
				return
			}
		}
		session, e := r.Cookie("__Host-starter_oidc")
		if e != nil || session.Value != "edge-session" {
			http.Error(w, "edge session lost", 400)
			return
		}
		flow, e := r.Cookie("__Host-starter_oidc_flow")
		if e != nil || flow.Value != "edge-flow" {
			http.Error(w, "edge flow lost", 400)
			return
		}
		// The edge applies the condition to its own session. It must reach
		// the edge unchanged without forwarding any control credentials.
		if r.Method == "PATCH" {
			if r.Header.Get("If-Account-Match") != "oidc:gva:expected" {
				http.Error(w, "account precondition lost", 400)
				return
			}
			w.WriteHeader(http.StatusPreconditionFailed)
			io.WriteString(w, `{"code":412,"error":{"key":"account_changed"}}`)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "__Host-starter_oidc", Value: "new-edge", Domain: "example", Path: "/", HttpOnly: true})
		for _, name := range []string{"__Host-starter_gateway"} {
			http.SetCookie(w, &http.Cookie{Name: name, Value: "overwrite", Path: "/"})
		}
		w.Header().Set("X-App", "preserved")
		w.Header().Set("X-Starter-Tunnel-Error", "spoofed_upstream")
		w.Header().Set("X-Starter-Tunnel-Stage", "spoofed_stage")
		w.Header().Set("X-Starter-Tunnel-Request-ID", "spoofed_correlation")
		w.WriteHeader(201)
		io.Copy(w, r.Body)
	}))
	_, port, _ := net.SplitHostPort(upstream.Listener.Addr().String())
	target, e := ValidateTarget("https://edge.example", "https://private.test:"+port, "https://console.example", []string{"edge.example"})
	if e != nil {
		t.Fatal(e)
	}
	proxy, e := newApplicationProxy(target, func(ctx context.Context, n, addr string) (net.Conn, error) {
		if addr != "private.test:"+port {
			return nil, errors.New("destination changed")
		}
		return (&net.Dialer{}).DialContext(ctx, n, upstream.Listener.Addr().String())
	}, roots, nil)
	if e != nil {
		t.Fatal(e)
	}
	request := httptest.NewRequest("POST", "https://edge.example/api/resource?q=1", strings.NewReader("preserved body"))
	request.Header.Set("Origin", "https://edge.example")
	request.Header.Set("Forwarded", "host=evil")
	request.Header.Set("X-Forwarded-Host", "evil")
	request.Header.Set("X-Token", "control-token")
	request.Header.Set("Authorization", "Bearer control-token")
	request.Header.Set("X-Identity-Subject", "forged")
	for _, name := range []string{"__Host-starter_gateway"} {
		request.AddCookie(&http.Cookie{Name: name, Value: "must-not-leak"})
	}
	request.AddCookie(&http.Cookie{Name: "__Host-starter_oidc", Value: "edge-session"})
	request.AddCookie(&http.Cookie{Name: "__Host-starter_oidc_flow", Value: "edge-flow"})
	recorder := httptest.NewRecorder()
	proxy.ServeHTTP(recorder, request)
	if recorder.Code != 201 || recorder.Body.String() != "preserved body" || recorder.Header().Get("X-App") != "preserved" || recorder.Header().Get("X-Starter-Tunnel-Error") != "" {
		t.Fatalf("proxy result status %d", recorder.Code)
	}
	if recorder.Header().Get("X-Starter-Tunnel-Stage") != "" || recorder.Header().Get("X-Starter-Tunnel-Request-ID") != "" {
		t.Fatal("upstream forged reserved gateway evidence")
	}
	cookies := recorder.Result().Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-starter_oidc" || cookies[0].Domain != "" || !cookies[0].Secure {
		t.Fatal("response cookie boundary failed")
	}
	patch := httptest.NewRequest("PATCH", "https://edge.example/api/resource", nil)
	patch.Header = request.Header.Clone()
	patch.Header.Set("If-Account-Match", "oidc:gva:expected")
	refusal := httptest.NewRecorder()
	proxy.ServeHTTP(refusal, patch)
	if refusal.Code != 412 || refusal.Body.String() != `{"code":412,"error":{"key":"account_changed"}}` {
		t.Fatalf("edge refusal changed, status %d", refusal.Code)
	}
}
func TestProxyRejectsWrongUpstreamCertificateAndUntrustedHost(t *testing.T) {
	upstream, roots := proxyTLSFixture(t, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { t.Error("wrong SNI reached application") }))
	target, e := ValidateTarget("https://edge.example", "https://wrong.test", "https://console.example", []string{"edge.example"})
	if e != nil {
		t.Fatal(e)
	}
	proxy, e := newApplicationProxy(target, func(ctx context.Context, n, addr string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, n, upstream.Listener.Addr().String())
	}, roots, nil)
	if e != nil {
		t.Fatal(e)
	}
	for _, v := range []struct {
		method, host, origin string
		status               int
	}{{"GET", "edge.example", "", 503}, {"GET", "evil.example", "", 421}, {"POST", "edge.example", "https://evil.example", 403}, {"POST", "edge.example", "", 403}} {
		request := httptest.NewRequest(v.method, "https://"+v.host+"/", nil)
		if v.origin != "" {
			request.Header.Set("Origin", v.origin)
		}
		recorder := httptest.NewRecorder()
		proxy.ServeHTTP(recorder, request)
		if recorder.Code != v.status {
			t.Fatalf("unexpected status %d", recorder.Code)
		}
	}
}

func TestProxyRejectsDeclaredOversizeBeforeDialAndPreservesGzip(t *testing.T) {
	var dials atomic.Int32
	target, e := ValidateTarget("https://edge.example", "http://private.example", "https://console.example", []string{"edge.example"})
	if e != nil {
		t.Fatal(e)
	}
	proxy, e := newApplicationProxy(target, func(context.Context, string, string) (net.Conn, error) { dials.Add(1); return nil, io.ErrClosedPipe }, nil, nil)
	if e != nil {
		t.Fatal(e)
	}
	request := httptest.NewRequest("POST", "https://edge.example/upload", strings.NewReader("small actual body"))
	request.Header.Set("Origin", "https://edge.example")
	request.ContentLength = 32<<20 + 1
	w := httptest.NewRecorder()
	proxy.ServeHTTP(w, request)
	if w.Code != 413 || dials.Load() != 0 {
		t.Fatal("declared oversized write reached the target")
	}
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Encoding", "gzip")
		w.Write([]byte("encoded-as-received"))
	}))
	defer upstream.Close()
	target, e = ValidateTarget("https://edge.example", upstream.URL, "https://console.example", []string{"edge.example"})
	if e != nil {
		t.Fatal(e)
	}
	proxy, e = newApplicationProxy(target, (&net.Dialer{}).DialContext, nil, nil)
	if e != nil {
		t.Fatal(e)
	}
	w = httptest.NewRecorder()
	proxy.ServeHTTP(w, httptest.NewRequest("GET", "https://edge.example/", nil))
	if w.Code != 200 || w.Header().Get("Content-Encoding") != "gzip" || w.Body.String() != "encoded-as-received" {
		t.Fatal("proxy changed upstream encoding/body")
	}
}
