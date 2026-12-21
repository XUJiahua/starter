package main

// This independent example module keeps its own bounded CONNECT adapter. It
// follows the Starter transport contract, without importing server/internal or
// handing target DNS, credentials or TLS verification to an environment proxy.
import (
	"bufio"
	"context"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"time"
)

func nativeProxy(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 128 || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, errNativeOIDC
	}
	ip, err := netip.ParseAddr(u.Hostname())
	port, pe := strconv.Atoi(u.Port())
	if err != nil || !ip.Is4() || (!ip.IsPrivate() && !ip.IsLoopback()) || pe != nil || port < 1 || port > 65535 || raw != "http://"+net.JoinHostPort(ip.String(), strconv.Itoa(port)) {
		return nil, errNativeOIDC
	}
	return u, nil
}

func nativeConnectProxy(ctx context.Context, proxy *url.URL, targetAddress string) (net.Conn, error) {
	proxyIP := netip.MustParseAddr(proxy.Hostname())
	proxyPort, _ := strconv.Atoi(proxy.Port())
	ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	dialer := &net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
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
		return nil, errNativeUnavailable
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
	limited := &nativeProxyReplyReader{reader: conn, remaining: 32 << 10}
	reader := bufio.NewReader(limited)
	response, err := http.ReadResponse(reader, request)
	if err != nil {
		return nil, err
	}
	if response.StatusCode != http.StatusOK || response.ContentLength > 0 || len(response.TransferEncoding) != 0 {
		return nil, errNativeUnavailable
	}
	limited.remaining = -1
	if err := conn.SetDeadline(time.Time{}); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	accepted = true
	return &nativeProxyConnection{Conn: conn, reader: reader}, nil
}

type nativeProxyReplyReader struct {
	reader    io.Reader
	remaining int
}

func (r *nativeProxyReplyReader) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if r.remaining == 0 {
		return 0, errNativeUnavailable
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

type nativeProxyConnection struct {
	net.Conn
	reader *bufio.Reader
}

func (c *nativeProxyConnection) Read(p []byte) (int, error) { return c.reader.Read(p) }
