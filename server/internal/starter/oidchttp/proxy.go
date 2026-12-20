package oidchttp

import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// Only a deployment-owned local/private endpoint may provide CONNECT. Provider
// records and inherited environment variables cannot choose or replace it.
func (p Policy) egressProxyURL() (*url.URL, error) {
	if p.EgressProxy == "" {
		return nil, nil
	}
	u, err := url.Parse(p.EgressProxy)
	if err != nil || len(p.EgressProxy) > 128 || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrTarget
	}
	ip, err := netip.ParseAddr(u.Hostname())
	port, portErr := strconv.Atoi(u.Port())
	if err != nil || !ip.Is4() || (!ip.IsPrivate() && !ip.IsLoopback()) || portErr != nil || port < 1 || port > 65535 || p.EgressProxy != "http://"+net.JoinHostPort(ip.String(), strconv.Itoa(port)) {
		return nil, ErrTarget
	}
	return u, nil
}

func (t *transport) routeTransport(target target) (*http.Transport, error) {
	tr := protectedTransport(target)
	proxy, err := t.policy.egressProxyURL()
	if err != nil {
		return nil, err
	}
	if proxy == nil {
		return tr, nil
	}
	if target.scheme != "https" {
		return nil, ErrTarget
	}
	proxyIP := netip.MustParseAddr(proxy.Hostname())
	proxyPort, _ := strconv.Atoi(proxy.Port())
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		host, port, err := net.SplitHostPort(address)
		if err != nil || !strings.EqualFold(host, target.host) || port != strconv.Itoa(target.port) || (network != "tcp" && network != "tcp4" && network != "tcp6") {
			return nil, ErrTarget
		}
		ip, err := t.proxyTargetIP(ctx, target)
		if err != nil {
			return nil, err
		}
		return connectProxy(ctx, proxy, proxyIP, proxyPort, net.JoinHostPort(ip.String(), port))
	}
	return tr, nil
}

// Resolve and validate again immediately before proxy use. CONNECT receives a
// checked literal IP, never an authority whose DNS the proxy could re-resolve.
// The original Host and TLS ServerName retain the IdP's public identity.
func (t *transport) proxyTargetIP(ctx context.Context, target target) (netip.Addr, error) {
	var ips []netip.Addr
	var err error
	if t.resolveIPs != nil {
		ips, err = t.resolveIPs(ctx, target.host)
	} else {
		ips, err = net.DefaultResolver.LookupNetIP(ctx, "ip", target.host)
	}
	if err != nil || len(ips) == 0 || target.scheme != "https" {
		return netip.Addr{}, ErrTarget
	}
	for _, ip := range ips {
		if !target.allows(ip) {
			return netip.Addr{}, ErrTarget
		}
	}
	return ips[0].Unmap(), nil
}

// CONNECT changes only how the TCP connection is established. The HTTP request,
// original-host pool limits and net/http's normal TLS/SNI validation stay intact.
func connectProxy(ctx context.Context, proxy *url.URL, proxyIP netip.Addr, proxyPort int, targetAddress string) (net.Conn, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	conn, err := dialer.DialContext(ctx, "tcp4", proxy.Host)
	if err != nil {
		return nil, err
	}
	accepted := false
	defer func() {
		if !accepted {
			conn.Close()
		}
	}()
	peer, ok := conn.RemoteAddr().(*net.TCPAddr)
	if !ok || peer.Port != proxyPort || peer.AddrPort().Addr().Unmap() != proxyIP {
		return nil, ErrTarget
	}
	deadline, _ := ctx.Deadline()
	if err := conn.SetDeadline(deadline); err != nil {
		return nil, err
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); conn.Close() })
	defer func() {
		if stop() {
			close(done)
		}
		<-done
	}()
	request := &http.Request{Method: http.MethodConnect, URL: &url.URL{Opaque: targetAddress}, Host: targetAddress, Header: make(http.Header)}
	if err := request.Write(conn); err != nil {
		return nil, err
	}
	limited := &proxyReplyReader{reader: conn, remaining: 32 << 10}
	reader := bufio.NewReader(limited)
	response, err := http.ReadResponse(reader, request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK || response.ContentLength > 0 || len(response.TransferEncoding) != 0 {
		return nil, ErrTarget
	}
	limited.remaining = -1
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	accepted = true
	return &proxyConnection{Conn: conn, reader: reader}, nil
}

type proxyReplyReader struct {
	reader    io.Reader
	remaining int
}

func (r *proxyReplyReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.remaining == 0 {
		return 0, ErrResponse
	}
	if r.remaining > 0 && len(p) > r.remaining {
		p = p[:r.remaining]
	}
	n, err := r.reader.Read(p)
	if r.remaining > 0 {
		r.remaining -= n
	}
	return n, err
}

type proxyConnection struct {
	net.Conn
	reader *bufio.Reader
}

func (c *proxyConnection) Read(p []byte) (int, error) { return c.reader.Read(p) }
