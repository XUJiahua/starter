package tunneldomain

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"encoding/hex"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"sync"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/oidchttp"
)

const Path = "/.well-known/starter-tunnel-check"
const Passed = "passed"

// Checker is per process. Only the random hostname travels on the outbound
// request. A reflector cannot derive the independent response by echoing it.
type Checker struct {
	mu           sync.Mutex
	host, answer string
	deadline     time.Time
	// Test seams for an isolated TLS origin. No configuration can replace these.
	lookup    func(context.Context, string, string) ([]netip.Addr, error)
	dial      func(context.Context, string, string) (net.Conn, error)
	tlsConfig *tls.Config
}

var (
	globalV6        = netip.MustParsePrefix("2000::/3")
	documentationV6 = netip.MustParsePrefix("3fff::/20")
	relayV4         = netip.MustParsePrefix("192.88.99.0/24")
	fabricV4        = netip.MustParseAddr("168.63.129.16")
)

func publicTarget(ip netip.Addr) bool {
	if !oidchttp.PublicAddress(ip) {
		return false
	}
	ip = ip.Unmap()
	if ip.Is6() {
		return globalV6.Contains(ip) && !documentationV6.Contains(ip)
	}
	return ip != fabricV4 && !relayV4.Contains(ip)
}

func nonce() string {
	var b [16]byte
	rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

func (c *Checker) Respond(w http.ResponseWriter, r *http.Request) bool {
	if r.Method != "GET" || r.URL.RequestURI() != Path {
		return false
	}
	c.mu.Lock()
	if c.answer == "" || r.Host != c.host || !time.Now().Before(c.deadline) {
		c.mu.Unlock()
		return false
	}
	answer := c.answer
	c.answer = ""
	c.mu.Unlock()
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_, _ = io.WriteString(w, answer)
	return true
}

func (c *Checker) Check(ctx context.Context, suffix string) (string, error) {
	if err := Validate(suffix, ""); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	host, answer := "check-"+nonce()+"."+suffix, nonce()
	c.mu.Lock()
	if c.host != "" {
		c.mu.Unlock()
		return "", access.Because("domain_busy", access.ErrConflict)
	}
	c.host, c.answer = host, answer
	c.deadline, _ = ctx.Deadline()
	c.mu.Unlock()
	defer func() { c.mu.Lock(); c.host, c.answer = "", ""; c.mu.Unlock() }()
	lookup := c.lookup
	if lookup == nil {
		lookup = net.DefaultResolver.LookupNetIP
	}
	// Absolute query avoids search-domain expansion. Reject the whole answer
	// set if even one address is private; never re-resolve at connect time.
	ips, err := lookup(ctx, "ip", host+".")
	if err != nil || len(ips) == 0 {
		return "dns", nil
	}
	for _, ip := range ips {
		if !publicTarget(ip) {
			return "unsafe", nil
		}
	}
	dial := c.dial
	if dial == nil {
		dial = (&net.Dialer{Timeout: 2 * time.Second}).DialContext
	}
	var raw net.Conn
	for i, ip := range ips {
		if i == 3 {
			break
		}
		raw, err = dial(ctx, "tcp", netip.AddrPortFrom(ip.Unmap(), 443).String())
		if err == nil {
			break
		}
	}
	if err != nil {
		return "connect", nil
	}
	defer raw.Close()
	deadline, _ := ctx.Deadline()
	if raw.SetDeadline(deadline) != nil {
		return "connect", nil
	}
	cfg := &tls.Config{MinVersion: tls.VersionTLS12}
	if c.tlsConfig != nil {
		cfg = c.tlsConfig.Clone()
	}
	cfg.ServerName = host
	conn := tls.Client(raw, cfg)
	if err = conn.HandshakeContext(ctx); err != nil {
		return "tls", nil
	}
	// Use one verified socket, no proxy, cookies, redirects or retries.
	tr := &http.Transport{DisableKeepAlives: true, DisableCompression: true, MaxResponseHeaderBytes: 8192,
		DialTLSContext: func(context.Context, string, string) (net.Conn, error) { return conn, nil }}
	defer tr.CloseIdleConnections()
	req := (&http.Request{Method: "GET", URL: &url.URL{Scheme: "https", Host: host, Path: Path}, Host: host, Header: make(http.Header)}).WithContext(ctx)
	res, err := tr.RoundTrip(req)
	if err != nil {
		return "route", nil
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return "route", nil
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, int64(len(answer)+1)))
	c.mu.Lock()
	consumed := c.answer == ""
	c.mu.Unlock()
	if err != nil || string(body) != answer || !consumed {
		return "instance", nil
	}
	return Passed, nil
}
