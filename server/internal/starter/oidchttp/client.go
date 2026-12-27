// Package oidchttp adapts safeurl to every OIDC SDK HTTP path. Policies are
// deployment-owned; provider records cannot expand ports, destinations or trust.
package oidchttp

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/doyensec/safeurl"
)

var ErrTarget = errors.New("identity provider target is not permitted")
var ErrResponse = errors.New("identity provider response exceeds limit")

const maxResponse int64 = 1 << 20

type PrivateTarget struct {
	Host  string   `json:"host" yaml:"host" mapstructure:"host"`
	Port  int      `json:"port" yaml:"port" mapstructure:"port"`
	CIDRs []string `json:"cidrs" yaml:"cidrs" mapstructure:"cidrs"`
}
type Policy struct {
	Development           bool            `json:"development" yaml:"-" mapstructure:"-"`
	AllowedHTTPSPorts     []int           `json:"allowedHttpsPorts" yaml:"allowed-https-ports" mapstructure:"allowed-https-ports"`
	AllowedPrivateTargets []PrivateTarget `json:"allowedPrivateTargets" yaml:"allowed-private-targets" mapstructure:"allowed-private-targets"`
	EgressProxy           string          `json:"egressProxy,omitempty" yaml:"egress-proxy" mapstructure:"egress-proxy"`
}

func (p Policy) Hash() string {
	b, _ := json.Marshal(p)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// Explicit IANA special-use space, including IPv4-mapped addresses (Unmap is
// applied to resolver results). safeurl enforces the same blocklist at connect.
var blockedCIDRs = []string{
	"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.0.0.0/24", "192.0.2.0/24", "192.168.0.0/16", "198.18.0.0/15", "198.51.100.0/24", "203.0.113.0/24", "224.0.0.0/4", "240.0.0.0/4",
	"::/128", "::1/128", "::ffff:0:0/96", "64:ff9b::/96", "64:ff9b:1::/48", "100::/64", "2001::/23", "2001:db8::/32", "2002::/16", "fc00::/7", "fe80::/10", "ff00::/8",
}

var blockedPrefixes = func() []netip.Prefix {
	out := make([]netip.Prefix, len(blockedCIDRs))
	for i, s := range blockedCIDRs {
		out[i] = netip.MustParsePrefix(s)
	}
	return out
}()

// PublicAddress applies the same special-use exclusions to a single pinned
// destination without granting any deployment-specific private exceptions.
func PublicAddress(ip netip.Addr) bool { return ip.Zone() == "" && !blocked(ip.Unmap()) }

func blocked(ip netip.Addr) bool {
	if !ip.IsValid() || !ip.IsGlobalUnicast() || ip.IsPrivate() || ip.IsLoopback() || ip.IsLinkLocalUnicast() {
		return true
	}
	for _, p := range blockedPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}

type target struct {
	host   string
	port   int
	cidrs  []string
	scheme string
}

func (p Policy) target(raw string) (target, error) {
	var t target
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || u.User != nil || u.Fragment != "" || u.Opaque != "" || strings.HasSuffix(u.Hostname(), ".") || strings.Contains(u.Hostname(), "%") {
		return t, ErrTarget
	}
	t = target{host: strings.ToLower(u.Hostname()), scheme: u.Scheme, port: 443}
	if u.Scheme == "http" {
		t.port = 80
	}
	if u.Port() != "" {
		t.port, err = strconv.Atoi(u.Port())
		if err != nil || t.port < 1 || t.port > 65535 {
			return t, ErrTarget
		}
	}
	loopback := t.host == "localhost"
	if ip, e := netip.ParseAddr(t.host); e == nil {
		loopback = ip.Unmap().IsLoopback()
	}
	if p.Development && loopback && (u.Scheme == "http" || u.Scheme == "https") {
		t.cidrs = []string{"127.0.0.0/8", "::1/128"}
		return t, nil
	}
	if u.Scheme != "https" {
		return t, ErrTarget
	}
	allowed := t.port == 443
	for _, port := range p.AllowedHTTPSPorts {
		allowed = allowed || port == t.port
	}
	if !allowed {
		return t, ErrTarget
	}
	for _, rule := range p.AllowedPrivateTargets {
		if rule.Host == t.host && rule.Port == t.port {
			t.cidrs = append(t.cidrs, rule.CIDRs...)
		}
	}
	return t, nil
}
func (p Policy) Validate() error {
	if _, err := p.egressProxyURL(); err != nil {
		return err
	}
	for _, port := range p.AllowedHTTPSPorts {
		if port < 1 || port > 65535 {
			return ErrTarget
		}
	}
	for _, rule := range p.AllowedPrivateTargets {
		if rule.Host == "" || rule.Host != strings.ToLower(rule.Host) || strings.ContainsAny(rule.Host, "/@?#%") || strings.HasSuffix(rule.Host, ".") || rule.Port < 1 || rule.Port > 65535 || len(rule.CIDRs) == 0 {
			return ErrTarget
		}
		for _, raw := range rule.CIDRs {
			prefix, err := netip.ParsePrefix(raw)
			if err != nil || prefix != prefix.Masked() || prefix.Bits() == 0 {
				return ErrTarget
			}
		}
	}
	return nil
}
func (t target) allows(ip netip.Addr) bool {
	ip = ip.Unmap()
	if len(t.cidrs) == 0 {
		return !blocked(ip)
	}
	for _, raw := range t.cidrs {
		p, err := netip.ParsePrefix(raw)
		if err == nil && p.Contains(ip) {
			return true
		}
	}
	return false
}

// CheckURL performs URL and ALL resolved-IP checks before discovery save and
// each request. safeurl separately checks the actual socket address, preventing
// rebinding between this resolution and connection establishment.
func (p Policy) CheckURL(ctx context.Context, raw string) error {
	t, err := p.target(raw)
	if err != nil {
		return err
	}
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", t.host)
	if err != nil || len(ips) == 0 {
		return ErrTarget
	}
	for _, ip := range ips {
		if !t.allows(ip) {
			return ErrTarget
		}
	}
	return nil
}

type transport struct {
	policy     Policy
	mu         sync.Mutex
	routes     map[string]*http.Transport
	resolveIPs func(context.Context, string) ([]netip.Addr, error)
}

func New(p Policy) (*http.Client, error) {
	if err := p.Validate(); err != nil {
		return nil, err
	}
	return &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Transport: &transport{policy: p, routes: map[string]*http.Transport{}}}, nil
}
func (t *transport) RoundTrip(r *http.Request) (*http.Response, error) {
	if err := t.policy.CheckURL(r.Context(), r.URL.String()); err != nil {
		return nil, ErrTarget
	}
	target, err := t.policy.target(r.URL.String())
	if err != nil {
		return nil, err
	}
	key := target.scheme + "://" + net.JoinHostPort(target.host, strconv.Itoa(target.port))
	t.mu.Lock()
	tr := t.routes[key]
	if tr == nil {
		tr, err = t.routeTransport(target)
		if err != nil {
			t.mu.Unlock()
			return nil, ErrTarget
		}
		if len(t.routes) >= 64 {
			for k, v := range t.routes {
				v.CloseIdleConnections()
				delete(t.routes, k)
				break
			}
		}
		t.routes[key] = tr
	}
	t.mu.Unlock()
	response, err := tr.RoundTrip(r)
	if err != nil {
		return nil, ErrTarget
	}
	if response.ContentLength > maxResponse {
		_ = response.Body.Close()
		return nil, ErrResponse
	}
	response.Body = &boundedBody{ReadCloser: response.Body, remaining: maxResponse}
	return response, nil
}

// protectedTransport delegates socket-level IP enforcement to safeurl.
func protectedTransport(target target) *http.Transport {
	return safeurl.Client(protectedTransportConfig(target)).Client.Transport.(*http.Transport)
}

func protectedTransportConfig(target target) *safeurl.Config {
	cfg := safeurl.GetConfigBuilder().SetAllowedSchemes(target.scheme).SetAllowedHosts(target.host).SetAllowedPorts(target.port).EnableIPv6(true).
		SetTimeout(5 * time.Second).SetCheckRedirect(func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }).
		SetTransport(&http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12}, TLSHandshakeTimeout: 3 * time.Second, ResponseHeaderTimeout: 3 * time.Second, MaxResponseHeaderBytes: 32 << 10, MaxConnsPerHost: 8, MaxIdleConns: 16, IdleConnTimeout: 30 * time.Second})
	if len(target.cidrs) > 0 {
		cfg.SetAllowedIPsCIDR(target.cidrs...)
	} else {
		// net.IPNet turns the IPv4-mapped marker into IPv4 0.0.0.0/0.
		// Socket addresses are canonical IPv4, so retain their actual IPv4
		// exclusions rather than denying every public IPv4 socket. Mapped
		// private addresses remain covered by those exclusions; the outer
		// netip policy also Unmaps before checking its complete blocklist.
		cidrs := make([]string, 0, len(blockedCIDRs)-1)
		for _, cidr := range blockedCIDRs {
			if cidr != "::ffff:0:0/96" {
				cidrs = append(cidrs, cidr)
			}
		}
		cfg.SetBlockedIPsCIDR(cidrs...)
	}
	// SDKs call http.Client.Do directly, so wrapping WrappedClient.Do is not
	// sufficient. Its actual protected transport is the shared integration seam.
	return cfg.Build()
}
func (t *transport) CloseIdleConnections() {
	t.mu.Lock()
	defer t.mu.Unlock()
	for _, tr := range t.routes {
		tr.CloseIdleConnections()
	}
}

type boundedBody struct {
	io.ReadCloser
	remaining int64
}

func (b *boundedBody) Read(p []byte) (int, error) {
	if b.remaining < 0 {
		return 0, ErrResponse
	}
	if int64(len(p)) > b.remaining+1 {
		p = p[:b.remaining+1]
	}
	n, err := b.ReadCloser.Read(p)
	b.remaining -= int64(n)
	if b.remaining < 0 {
		return 0, ErrResponse
	}
	return n, err
}
