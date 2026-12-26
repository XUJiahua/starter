package tunnel

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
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

// ConsoleOrigin canonicalizes the deployment setting once so the exact
// Host sent by a browser also matches the stored verification origin.
func ConsoleOrigin(raw string) (*url.URL, error) {
	u, err := originURL(strings.ToLower(raw))
	if err != nil {
		return nil, err
	}
	host := u.Hostname()
	if ip, err := netip.ParseAddr(host); err == nil {
		host = ip.String()
		if ip.Is6() {
			host = "[" + host + "]"
		}
	}
	if port := u.Port(); port != "" {
		n, _ := strconv.Atoi(port) // validated by originURL
		if !(u.Scheme == "https" && n == 443 || u.Scheme == "http" && n == 80) {
			host += ":" + strconv.Itoa(n)
		}
	}
	u.Host = host
	return u, nil
}

func originURL(raw string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || strings.Contains(raw, "#") || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || u.Path != "" || u.RawPath != "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ErrTarget
	}
	host := u.Hostname()
	if host == "" || host != strings.ToLower(host) || strings.HasSuffix(host, ".") || strings.ContainsAny(host, "*%/\\ ") {
		return nil, ErrTarget
	}
	if net.ParseIP(host) == nil {
		if len(host) > 253 {
			return nil, ErrTarget
		}
		for _, label := range strings.Split(host, ".") {
			if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return nil, ErrTarget
			}
			for _, c := range label {
				if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
					return nil, ErrTarget
				}
			}
		}
	}
	if port := u.Port(); port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return nil, ErrTarget
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return nil, ErrTarget
	}
	return u, nil
}
