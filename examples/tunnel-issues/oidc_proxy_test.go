package main

import (
	"bufio"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func nativeCONNECTProxy(t *testing.T, reply string) (*httptest.Server, *atomic.Int32, <-chan string) {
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

func TestNativeProxyCodeFlowKeepsTLSAndLiteralTarget(t *testing.T) {
	proxy, calls, destinations := nativeCONNECTProxy(t, "")
	h := nativeTestHarnessConfig(t, func(c *nativeOIDCConfig) { c.EgressProxy = proxy.URL })
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("https_proxy", "http://127.0.0.1:1")
	l := links{"page", "deployment"}
	_, flow := nativeStart(t, h, l)
	w := httptest.NewRecorder()
	h.app.ServeHTTP(w, nativeCompleteRequest(h, l, flow))
	if w.Code != 303 || len(h.app.sessions) != 1 {
		t.Fatalf("proxied code flow failed: status=%d sessions=%d", w.Code, len(h.app.sessions))
	}
	if calls.Load() < 1 {
		t.Fatal("explicit proxy not used")
	}
	issuer, _ := url.Parse(h.client.config.Issuer)
	select {
	case destination := <-destinations:
		if destination != issuer.Host {
			t.Fatal("CONNECT target was not the approved literal IP")
		}
	default:
		t.Fatal("CONNECT not observed")
	}
	tr := h.client.http.Transport.(nativeTransport).base
	if tr.Proxy != nil || tr.MaxConnsPerHost != 8 || tr.ResponseHeaderTimeout != 3*time.Second || tr.TLSHandshakeTimeout != 3*time.Second || h.client.http.Timeout != 5*time.Second || tr.TLSClientConfig.InsecureSkipVerify {
		t.Fatal("original budgets or TLS policy changed")
	}
	tr.CloseIdleConnections()
}

func TestNativeProxyRejectsUnsafeEndpointAndDNSBeforeDial(t *testing.T) {
	for _, raw := range []string{"http://user:SECRET@127.0.0.1:7890", "http://localhost:7890", "http://8.8.8.8:7890", "http://0.0.0.0:7890", "http://127.0.0.1:07890", "http://127.0.0.1:7890/", "http://127.0.0.1:7890?secret=SECRET", "https://127.0.0.1:7890", "socks5://127.0.0.1:7890", "http://[::1]:7890"} {
		if _, err := nativeProxy(raw); err == nil || strings.Contains(err.Error(), "SECRET") {
			t.Fatal("unsafe proxy or credential leak")
		}
	}
	proxy, calls, _ := nativeCONNECTProxy(t, "")
	client, err := nativeHTTP(nativeOIDCConfig{Issuer: "https://127.0.0.1/realms/business", AllowedIPs: []string{"8.8.8.8"}, EgressProxy: proxy.URL})
	if err != nil {
		t.Fatal(err)
	}
	_, err = client.Get("https://127.0.0.1/realms/business/.well-known/openid-configuration")
	if !errors.Is(err, errNativeUnavailable) || calls.Load() != 0 {
		t.Fatal("unapproved DNS reached proxy")
	}
}

func TestNativeProxyTLSAndReplyBoundsFailClosed(t *testing.T) {
	proxy, _, _ := nativeCONNECTProxy(t, "")
	target := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("untrusted target reached") }))
	defer target.Close()
	client, err := nativeHTTP(nativeOIDCConfig{Issuer: target.URL + "/realms/business", AllowedIPs: []string{"127.0.0.1"}, EgressProxy: proxy.URL})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = client.Get(target.URL + "/realms/business/.well-known/openid-configuration"); !errors.Is(err, errNativeUnavailable) {
		t.Fatal("proxy bypassed system CA validation")
	}
	for _, reply := range []string{"HTTP/1.1 407 Proxy Authentication Required\r\nContent-Length: 0\r\n\r\n", "HTTP/1.1 200 OK\r\nContent-Length: 1\r\n\r\nx", "HTTP/1.1 200 OK\r\nX-Fill: " + strings.Repeat("x", 33<<10) + "\r\n\r\n"} {
		p, _, _ := nativeCONNECTProxy(t, reply)
		u, _ := nativeProxy(p.URL)
		if c, err := nativeConnectProxy(t.Context(), u, "127.0.0.1:443"); err == nil {
			c.Close()
			t.Fatal("unsafe CONNECT response accepted")
		}
	}
}

func TestNativeProxyCancellationClosesAndJoins(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	seen, closed := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(closed)
		c, e := listener.Accept()
		if e != nil {
			return
		}
		defer c.Close()
		if _, e = http.ReadRequest(bufio.NewReader(c)); e != nil {
			return
		}
		close(seen)
		io.Copy(io.Discard, c)
	}()
	u, _ := nativeProxy("http://" + listener.Addr().String())
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		c, e := nativeConnectProxy(ctx, u, "127.0.0.1:443")
		if c != nil {
			c.Close()
		}
		result <- e
	}()
	select {
	case <-seen:
	case <-time.After(time.Second):
		t.Fatal("CONNECT not started")
	}
	cancel()
	select {
	case e := <-result:
		if e == nil {
			t.Fatal("cancelled CONNECT succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("CONNECT did not join")
	}
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("cancelled socket retained")
	}
}
