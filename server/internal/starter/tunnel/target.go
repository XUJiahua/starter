package tunnel

import (
	"errors"
	"net/netip"
	"net/url"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

var ErrTarget = errors.New("invalid tunnel application target")

// Target separates the trusted public authority from the private TCP/TLS
// destination. Its fields cannot be constructed from a request's forwarded headers.
type Target struct{ public, upstream url.URL }

func (t Target) PublicOrigin() string  { return t.public.Scheme + "://" + t.public.Host }
func (t Target) PublicHost() string    { return t.public.Host }
func (t Target) UpstreamURL() url.URL  { return t.upstream }
func (t Target) TLSServerName() string { return t.upstream.Hostname() }

// ValidateTarget validates a public host against its trusted origin set.
// Resource authorization is a separate mandatory service check. Root targets
// preserve the entire edge application's paths (including its OIDC callback).
func ValidateTarget(publicURL, upstreamURL, consoleURL string, allowedHosts []string) (Target, error) {
	p, e := originURL(publicURL)
	if e != nil || p.Scheme != "https" {
		return Target{}, ErrTarget
	}
	console, e := originURL(consoleURL)
	if e != nil || console.Scheme != "https" || strings.EqualFold(console.Hostname(), p.Hostname()) {
		return Target{}, ErrTarget
	}
	allowed := false
	seen := map[string]bool{}
	for _, host := range allowedHosts {
		u, e := originURL("https://" + host)
		if e != nil || u.Host != host || seen[u.Hostname()] || strings.EqualFold(u.Hostname(), console.Hostname()) {
			return Target{}, ErrTarget
		}
		seen[u.Hostname()] = true
		allowed = allowed || host == p.Host
	}
	if !allowed {
		return Target{}, ErrTarget
	}
	return checkedUpstream(p, upstreamURL)
}
func checkedUpstream(p *url.URL, upstreamURL string) (Target, error) {
	u, e := originURL(upstreamURL)
	if e != nil {
		return Target{}, ErrTarget
	}
	if ip, e := netip.ParseAddr(u.Hostname()); e == nil {
		ip = ip.Unmap()
		if ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip == netip.MustParseAddr("100.100.100.200") || ip == netip.MustParseAddr("fd00:ec2::254") || ip == netip.MustParseAddr("168.63.129.16") {
			return Target{}, ErrTarget
		}
	}
	return Target{*p, *u}, nil
}

// ConsoleOrigin canonicalizes the deployment setting once for the console and Agent.
func ConsoleOrigin(raw string) (*url.URL, error) {
	u, err := agentmeta.ConsoleOrigin(raw)
	if err != nil {
		return nil, ErrTarget
	}
	return u, nil
}

func originURL(raw string) (*url.URL, error) {
	u, err := agentmeta.ParseOrigin(raw)
	if err != nil {
		return nil, ErrTarget
	}
	return u, nil
}
