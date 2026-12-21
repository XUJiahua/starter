package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/transportevent"
	"io"
	"log"
	"net"
	"net/http"
	"net/http/httputil"
	"strings"
	"sync"
	"time"
)

// upstreamLifecycle joins every per-request Transport dial with handler
// retirement. beginDial increments the active set under the same lock that
// close uses to close admission, so no Add/Wait race exists and a late-start
// dial never reaches the tunnel after the site/global slot is released.
type upstreamLifecycle struct {
	mu            sync.Mutex
	cond          *sync.Cond
	closing       bool
	next          uint64
	dials         map[uint64]context.CancelFunc
	conns         map[*requestConn]struct{}
	dialStarted   bool
	dialInFlight  int
	dialConnected bool
	dialFailed    bool
}

func newUpstreamLifecycle() *upstreamLifecycle {
	l := &upstreamLifecycle{dials: map[uint64]context.CancelFunc{}, conns: map[*requestConn]struct{}{}}
	l.cond = sync.NewCond(&l.mu)
	return l
}

func (l *upstreamLifecycle) beginDial(parent context.Context) (context.Context, func(), bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closing {
		return nil, nil, false
	}
	ctx, cancel := context.WithCancel(parent)
	l.next++
	id := l.next
	l.dials[id] = cancel
	l.dialStarted = true
	l.dialInFlight++
	return ctx, func() { l.finishDial(id) }, true
}

func (l *upstreamLifecycle) finishDial(id uint64) {
	l.mu.Lock()
	cancel := l.dials[id]
	delete(l.dials, id)
	if l.dialInFlight > 0 {
		l.dialInFlight--
	}
	if len(l.dials) == 0 {
		l.cond.Broadcast()
	}
	l.mu.Unlock()
	if cancel != nil {
		cancel()
	}
}

func (l *upstreamLifecycle) recordDialResult(connected bool) {
	l.mu.Lock()
	if connected {
		l.dialConnected = true
	} else {
		l.dialFailed = true
	}
	l.mu.Unlock()
}

func (l *upstreamLifecycle) diagnosticSnapshot() proxyUpstreamDiagnostic {
	l.mu.Lock()
	dialState := "not_started"
	switch {
	case l.dialConnected:
		dialState = "connected"
	case l.dialInFlight > 0:
		dialState = "in_flight"
	case l.dialFailed:
		dialState = "failed"
	case l.dialStarted:
		dialState = "unknown"
	}
	conns := make([]*requestConn, 0, len(l.conns))
	for conn := range l.conns {
		conns = append(conns, conn)
	}
	l.mu.Unlock()
	result := proxyUpstreamDiagnostic{DialState: dialState, FirstReadErrorClass: "none", FirstWriteErrorClass: "none", FirstIOOperation: "none", LocalCloseState: "unknown"}
	selectedIO := false
	for _, conn := range conns {
		if conn == nil {
			continue
		}
		item := conn.diagnosticSnapshot()
		result.FirstReadErrorClass = mergeDiagnosticClass(result.FirstReadErrorClass, item.FirstReadErrorClass)
		result.FirstWriteErrorClass = mergeDiagnosticClass(result.FirstWriteErrorClass, item.FirstWriteErrorClass)
		if item.FirstIOOperation != "none" {
			if !selectedIO {
				result.FirstIOOperation = item.FirstIOOperation
				result.LocalCloseState = item.LocalCloseState
				selectedIO = true
			} else {
				result.FirstIOOperation = "unknown"
				result.LocalCloseState = "unknown"
			}
		}
	}
	return result
}

func (l *upstreamLifecycle) track(conn *requestConn) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.closing {
		return false
	}
	l.conns[conn] = struct{}{}
	return true
}

func (l *upstreamLifecycle) close(closeTransportIdle func()) {
	l.mu.Lock()
	l.closing = true
	cancels := make([]context.CancelFunc, 0, len(l.dials))
	for _, cancel := range l.dials {
		cancels = append(cancels, cancel)
	}
	conns := make([]*requestConn, 0, len(l.conns))
	for conn := range l.conns {
		conns = append(conns, conn)
	}
	l.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if closeTransportIdle != nil {
		closeTransportIdle()
	}
	for _, conn := range conns {
		_ = conn.Close()
	}
	l.mu.Lock()
	for len(l.dials) > 0 {
		l.cond.Wait()
	}
	l.mu.Unlock()
}

// No runtime route is registered here. The trusted gateway adapter must resolve
// its session, authorize the app and bind a live Lease before invoking this handler.
func newApplicationProxy(target Target, dial func(context.Context, string, string) (net.Conn, error), roots *x509.CertPool, onFailure func(string, error, proxyUpstreamDiagnostic), observers ...func(*http.Response) error) (http.Handler, error) {
	if target.PublicHost() == "" || dial == nil {
		return nil, ErrTarget
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != target.PublicHost() {
			http.Error(w, "unknown application host", 421)
			return
		}
		unsafe := r.Method != "GET" && r.Method != "HEAD" && r.Method != "OPTIONS"
		if (unsafe || strings.EqualFold(r.Header.Get("Upgrade"), "websocket")) && r.Header.Get("Origin") != target.PublicOrigin() {
			http.Error(w, "invalid origin", 403)
			return
		}
		if r.ContentLength > 32<<20 {
			http.Error(w, "request too large", 413)
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32<<20)
		// One transport per request prevents cross-target/session pool contamination
		// and prevents a write on a reused connection from being automatically retried.
		lifecycle := newUpstreamLifecycle()
		transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, ForceAttemptHTTP2: false,
			TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: target.TLSServerName()},
			TLSHandshakeTimeout: 5 * time.Second, ResponseHeaderTimeout: 30 * time.Second, MaxResponseHeaderBytes: 64 << 10, DisableCompression: true,
			DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
				dialCtx, finish, admitted := lifecycle.beginDial(ctx)
				if !admitted {
					return nil, net.ErrClosed
				}
				defer finish()
				conn, e := dial(dialCtx, network, address)
				if e != nil {
					lifecycle.recordDialResult(false)
					return nil, e
				}
				lifecycle.recordDialResult(true)
				// Bind to the request/lease, not Transport's reusable dial context. This
				// explicitly tears down upgraded WS and blocked SSE reads on revocation.
				tracked := bindRequestConn(r.Context(), conn)
				if !lifecycle.track(tracked) {
					_ = tracked.Close()
					return nil, net.ErrClosed
				}
				return tracked, nil
			},
		}
		defer lifecycle.close(transport.CloseIdleConnections)
		upstream := target.UpstreamURL()
		proxy := &httputil.ReverseProxy{Transport: transport, FlushInterval: -1, ErrorLog: log.New(io.Discard, "", 0),
			Rewrite: func(pr *httputil.ProxyRequest) {
				pr.SetURL(&upstream)
				pr.Out.Host = target.PublicHost()
				for name := range pr.Out.Header {
					lower := strings.ToLower(name)
					if lower == "authorization" || lower == "x-token" || lower == "forwarded" || lower == "remote-user" || strings.HasPrefix(lower, "x-forwarded-") || strings.HasPrefix(lower, "x-starter-") || strings.HasPrefix(lower, "x-tunnel-") || strings.HasPrefix(lower, "x-tenant") || strings.HasPrefix(lower, "x-owner") || strings.HasPrefix(lower, "x-principal") || strings.HasPrefix(lower, "x-subject") || strings.HasPrefix(lower, "x-role") || strings.HasPrefix(lower, "x-scope") || strings.HasPrefix(lower, "x-user") || strings.HasPrefix(lower, "x-identity") || strings.HasPrefix(lower, "x-auth-") || lower == "x-remote-user" {
						pr.Out.Header.Del(name)
					}
				}
				// Origin/Referer remain public for the edge's own CSRF checks. They do not
				// choose the target, TLS SNI, public authority or authorization identity.
				pr.Out.Header.Del("Cookie")
				if shared, ok := pr.In.Context().Value(sharedProxyKey{}).(sharedProxy); ok {
					shared.attach(pr.Out)
					return
				}
				for _, cookie := range pr.In.Cookies() {
					if !reservedCookie(cookie.Name) {
						pr.Out.AddCookie(cookie)
					}
				}
			},
			ModifyResponse: func(response *http.Response) error {
				response.Header.Del("X-Starter-Tunnel-Error") // Reserved gateway diagnosis cannot be forged by an upstream.
				response.Header.Del("X-Starter-Tunnel-Stage")
				response.Header.Del("X-Starter-Tunnel-Request-ID")
				if shared, ok := r.Context().Value(sharedProxyKey{}).(sharedProxy); ok {
					return shared.receive(response)
				}
				cookies := response.Cookies()
				response.Header.Del("Set-Cookie")
				for _, cookie := range cookies {
					if !reservedCookie(cookie.Name) {
						cookie.Domain = ""
						cookie.Secure = true
						response.Header.Add("Set-Cookie", cookie.String())
					}
				}
				response.Header.Set("Referrer-Policy", "same-origin")
				for _, observe := range observers {
					if observe != nil {
						if e := observe(response); e != nil {
							return e
						}
					}
				}
				return nil
			},
			ErrorHandler: func(w http.ResponseWriter, _ *http.Request, err error) {
				code, _ := transportevent.Classify(err)
				if onFailure != nil {
					onFailure(code, err, lifecycle.diagnosticSnapshot())
				}
				w.Header().Set("X-Starter-Tunnel-Error", "proxy_"+code)
				var tooLarge *http.MaxBytesError
				if errors.As(err, &tooLarge) {
					http.Error(w, "request too large", 413)
					return
				}
				http.Error(w, "application unavailable", 503)
			},
		}
		if _, ok := r.Context().Value(sharedProxyKey{}).(sharedProxy); ok {
			proxy.Transport = issuesTransport{transport}
		}
		proxy.ServeHTTP(w, r)
	}), nil
}

type requestConn struct {
	net.Conn
	stop          func() bool
	callbackDone  chan struct{}
	once          sync.Once
	err           error
	diagMu        sync.Mutex
	localClose    bool
	firstReadErr  string
	firstWriteErr string
	firstIOOp     string
	firstIOClose  bool
}

func bindRequestConn(ctx context.Context, conn net.Conn) *requestConn {
	c := &requestConn{Conn: conn, callbackDone: make(chan struct{})}
	c.stop = context.AfterFunc(ctx, func() {
		c.markLocalCloseStarted()
		defer close(c.callbackDone)
		conn.Close()
	})
	return c
}

func (c *requestConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if err != nil {
		c.recordIOError("read", err)
	}
	return n, err
}

func (c *requestConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	if err != nil {
		c.recordIOError("write", err)
	}
	return n, err
}

func (c *requestConn) markLocalCloseStarted() {
	c.diagMu.Lock()
	c.localClose = true
	c.diagMu.Unlock()
}

// Diagnostic fields record the first error completion observed under diagMu
// and whether local close was already observed at that lock point. The I/O
// return and this recording are separate steps, so concurrent Read/Write
// goroutines do not establish a physical ordering or root cause.
func (c *requestConn) recordIOError(operation string, err error) {
	class := diagnosticIOErrorClass(err)
	c.diagMu.Lock()
	if operation == "read" && c.firstReadErr == "" {
		c.firstReadErr = class
	}
	if operation == "write" && c.firstWriteErr == "" {
		c.firstWriteErr = class
	}
	if c.firstIOOp == "" {
		c.firstIOOp = operation
		c.firstIOClose = c.localClose
	}
	c.diagMu.Unlock()
}

func (c *requestConn) diagnosticSnapshot() proxyUpstreamDiagnostic {
	c.diagMu.Lock()
	defer c.diagMu.Unlock()
	result := proxyUpstreamDiagnostic{FirstReadErrorClass: "none", FirstWriteErrorClass: "none", FirstIOOperation: "none", LocalCloseState: "unknown"}
	if c.firstReadErr != "" {
		result.FirstReadErrorClass = c.firstReadErr
	}
	if c.firstWriteErr != "" {
		result.FirstWriteErrorClass = c.firstWriteErr
	}
	if c.firstIOOp != "" {
		result.FirstIOOperation = c.firstIOOp
		if c.firstIOClose {
			result.LocalCloseState = "started"
		} else {
			result.LocalCloseState = "not_started"
		}
	}
	return result
}

func (c *requestConn) Close() error {
	c.markLocalCloseStarted()
	c.once.Do(func() {
		if c.stop() {
			close(c.callbackDone)
		}
		<-c.callbackDone
		c.err = c.Conn.Close()
	})
	return c.err
}
func reservedCookie(name string) bool {
	if strings.HasPrefix(name, pageCookiePrefix) {
		return true
	}
	switch name {
	case "__Host-starter_control_oidc", "starter_control_oidc", "__Host-starter_control_oidc_flow", "starter_control_oidc_flow", "__Host-starter_gateway", "starter_gateway", "x-token":
		return true
	}
	return false
}
