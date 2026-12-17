package oidchttp

import (
	"context"
	"crypto/x509"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

var (
	dnsLabel  = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)
	realmPath = regexp.MustCompile(`^/realms/[A-Za-z0-9][A-Za-z0-9_-]{0,63}$`)
)

type realmTransport struct {
	transport        *http.Transport
	discovery, certs string
}

// RealmTransport is restricted to public metadata reads. The deployment pins
// the sole address instead of using DNS. Policy and safeurl still check that IP.
func (p Policy) RealmTransport(issuer string, ip netip.Addr, caDER []byte) (http.RoundTripper, error) {
	tr, err := p.pinnedRealm(issuer, ip, caDER)
	if err != nil {
		return nil, err
	}
	return &realmTransport{tr, issuer + "/.well-known/openid-configuration", issuer + "/protocol/openid-connect/certs"}, nil
}

func (p Policy) pinnedRealm(issuer string, ip netip.Addr, caDER []byte) (*http.Transport, error) {
	if p.Development || p.Validate() != nil || len(issuer) > 512 || !ip.IsValid() || ip.Zone() != "" || ip.Is4In6() || (!ip.IsGlobalUnicast() && !ip.IsLoopback()) {
		return nil, ErrTarget
	}
	t, err := p.target(issuer)
	if err != nil || !t.allows(ip) || len(t.host) > 253 || !strings.Contains(t.host, ".") {
		return nil, ErrTarget
	}
	if _, err := netip.ParseAddr(t.host); err == nil {
		return nil, ErrTarget
	}
	for _, label := range strings.Split(t.host, ".") {
		if !dnsLabel.MatchString(label) {
			return nil, ErrTarget
		}
	}
	port := strconv.Itoa(t.port)
	authority := net.JoinHostPort(t.host, port)
	u, _ := url.Parse(issuer) // already parsed by Policy.target
	if u.Port() == "" {
		authority = t.host
	}
	if !realmPath.MatchString(u.Path) || strings.EqualFold(u.Path, "/realms/master") || issuer != "https://"+authority+u.Path {
		return nil, ErrTarget
	}
	if len(caDER) > 64<<10 {
		return nil, ErrTarget
	}
	ca, err := x509.ParseCertificate(append([]byte(nil), caDER...))
	if err != nil || !ca.IsCA || !ca.BasicConstraintsValid {
		return nil, ErrTarget
	}
	roots := x509.NewCertPool()
	roots.AddCert(ca)
	t.cidrs = []string{netip.PrefixFrom(ip, ip.BitLen()).String()}
	tr := protectedTransport(t)
	tr.TLSClientConfig.RootCAs = roots
	tr.TLSClientConfig.ServerName = t.host
	tr.DisableCompression = true
	tr.DisableKeepAlives = true
	tr.MaxConnsPerHost = 1
	dial := tr.DialContext
	tr.DialContext = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != net.JoinHostPort(t.host, port) {
			return nil, ErrTarget
		}
		return dial(ctx, network, net.JoinHostPort(ip.String(), port))
	}
	return tr, nil
}

func (t *realmTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.Body != nil {
		_ = r.Body.Close()
		return nil, ErrTarget
	}
	raw := r.URL.String()
	if r.Method != http.MethodGet || (raw != t.discovery && raw != t.certs) || r.Host != r.URL.Host || len(r.Header) != 0 {
		return nil, ErrTarget
	}
	// Rebuild the request. No caller-supplied fields reach the wire.
	req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, raw, nil)
	if err != nil {
		return nil, ErrTarget
	}
	return boundedRoundTrip(t.transport, req)
}

func boundedRoundTrip(tr *http.Transport, req *http.Request) (*http.Response, error) {
	resp, err := tr.RoundTrip(req)
	if err != nil {
		// net/http detaches dials from request cancellation for possible reuse.
		// This transport never reuses a connection. Retire any abandoned dial.
		tr.CloseIdleConnections()
		return nil, ErrTarget
	}
	if resp.ContentLength > maxResponse || resp.Header.Get("Content-Encoding") != "" {
		_ = resp.Body.Close()
		return nil, ErrResponse
	}
	resp.Body = &boundedBody{ReadCloser: resp.Body, remaining: maxResponse}
	return resp, nil
}
