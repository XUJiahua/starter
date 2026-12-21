package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

var errNativeOIDC = errors.New("external authentication rejected")
var errNativeUnavailable = errors.New("external authentication unavailable")

// The example accepts only its operator-pinned Realm endpoints. DNS is checked
// as a complete answer set and the actual socket is connected by literal IP.
// This transport never follows navigation, environment proxies or redirects.
type nativeTransport struct {
	issuer string
	base   *http.Transport
}

func (t nativeTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	u := r.URL
	if u == nil || u.User != nil || u.Fragment != "" || u.RawQuery != "" || u.ForceQuery || u.RawPath != "" || u.Opaque != "" {
		return nil, errNativeOIDC
	}
	allowed := r.Method == "GET" && (u.String() == t.issuer+"/.well-known/openid-configuration" || u.String() == t.issuer+"/protocol/openid-connect/certs") ||
		r.Method == "POST" && (u.String() == t.issuer+"/protocol/openid-connect/token" || u.String() == t.issuer+"/protocol/openid-connect/token/introspect")
	if !allowed || r.ContentLength > 16384 {
		return nil, errNativeOIDC
	}
	res, err := t.base.RoundTrip(r)
	if err != nil {
		return nil, errNativeUnavailable
	}
	if res.ContentLength > 1<<20 {
		res.Body.Close()
		return nil, errNativeUnavailable
	}
	res.Body = &nativeBody{ReadCloser: res.Body, remaining: 1 << 20}
	return res, nil
}

type nativeBody struct {
	io.ReadCloser
	remaining int64
}

func (b *nativeBody) Read(p []byte) (int, error) {
	if b.remaining < 0 {
		return 0, errNativeUnavailable
	}
	if int64(len(p)) > b.remaining+1 {
		p = p[:b.remaining+1]
	}
	n, err := b.ReadCloser.Read(p)
	b.remaining -= int64(n)
	if b.remaining < 0 {
		return 0, errNativeUnavailable
	}
	return n, err
}

func nativeHTTP(config nativeOIDCConfig) (*http.Client, error) {
	u, err := url.Parse(config.Issuer)
	if err != nil || u.Scheme != "https" || u.User != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.RawPath != "" || u.Opaque != "" || u.ForceQuery || strings.Contains(config.Issuer, "#") {
		return nil, errNativeOIDC
	}
	realm := strings.TrimPrefix(u.Path, "/realms/")
	if u.Path != "/realms/"+realm || realm == "master" || !nativeName(realm) {
		return nil, errNativeOIDC
	}
	proxy, err := nativeProxy(config.EgressProxy)
	if err != nil {
		return nil, err
	}
	approved := map[netip.Addr]bool{}
	if len(config.AllowedIPs) < 1 || len(config.AllowedIPs) > 8 {
		return nil, errNativeOIDC
	}
	for _, raw := range config.AllowedIPs {
		ip, e := netip.ParseAddr(raw)
		if e != nil || ip.String() != raw || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip.Zone() != "" || approved[ip.Unmap()] {
			return nil, errNativeOIDC
		}
		approved[ip.Unmap()] = true
	}
	roots, err := x509.SystemCertPool()
	if err != nil {
		return nil, errNativeOIDC
	}
	if config.CAFile != "" {
		pem, e := os.ReadFile(config.CAFile)
		if e != nil || len(pem) > 65536 || !roots.AppendCertsFromPEM(pem) {
			return nil, errNativeOIDC
		}
	}
	port := u.Port()
	if port == "" {
		port = "443"
	}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != net.JoinHostPort(u.Hostname(), port) {
			return nil, errNativeOIDC
		}
		ips, e := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
		if e != nil || len(ips) == 0 {
			return nil, errNativeUnavailable
		}
		for _, ip := range ips {
			if !approved[ip.Unmap()] {
				return nil, errNativeOIDC
			}
		}
		d := net.Dialer{Timeout: 3 * time.Second, KeepAlive: 30 * time.Second}
		target := net.JoinHostPort(ips[0].Unmap().String(), port)
		if proxy != nil {
			return nativeConnectProxy(ctx, proxy, target)
		}
		return d.DialContext(ctx, network, target)
	}
	t := &http.Transport{Proxy: nil, DialContext: dial, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12, ServerName: u.Hostname()}, TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 3 * time.Second, MaxResponseHeaderBytes: 32768, MaxConnsPerHost: 8, MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second, ForceAttemptHTTP2: true}
	return &http.Client{Transport: nativeTransport{config.Issuer, t}, Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, nil
}

func nativeName(value string) bool {
	if len(value) < 1 || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._:-", c)) {
			return false
		}
	}
	return true
}
