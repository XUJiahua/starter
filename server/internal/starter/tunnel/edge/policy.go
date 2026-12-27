package edge

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"strings"
	"time"

	"github.com/rancher/remotedialer"
)

var ErrDenied = errors.New("edge target denied")

type Rule struct {
	CIDR  string `json:"cidr"`
	Host  string `json:"host"`
	Ports []int  `json:"ports"`
}
type rule struct {
	prefix netip.Prefix
	host   string
	ports  map[string]bool
}

// Policy pins the validated DNS result to the socket destination. Remote policy
// can only restrict the locally configured upper bound.
type Policy struct {
	rules   []rule
	remote  *Policy
	resolve func(context.Context, string, string) ([]netip.Addr, error)
}

func NewPolicy(rules []Rule, remote *Policy) (*Policy, error) {
	if len(rules) == 0 || len(rules) > 64 {
		return nil, ErrDenied
	}
	p := &Policy{remote: remote, resolve: net.DefaultResolver.LookupNetIP}
	for _, r := range rules {
		prefix, e := netip.ParsePrefix(r.CIDR)
		if e != nil || len(r.Ports) == 0 || len(r.Ports) > 64 {
			return nil, ErrDenied
		}
		host := strings.ToLower(r.Host)
		if ip, e := netip.ParseAddr(host); e == nil && ip.Zone() == "" {
			host = ip.Unmap().String()
		} else if strings.ContainsAny(host, "/:@?#% \\*") {
			return nil, ErrDenied
		}
		ports := map[string]bool{}
		for _, port := range r.Ports {
			if port < 1 || port > 65535 {
				return nil, ErrDenied
			}
			ports[strconv.Itoa(port)] = true
		}
		p.rules = append(p.rules, rule{prefix.Masked(), host, ports})
	}
	return p, nil
}
func (p *Policy) allowed(host, port string, ip netip.Addr) bool {
	ip = ip.Unmap()
	if literal, err := netip.ParseAddr(host); err == nil {
		host = literal.Unmap().String()
	}
	if !ip.IsValid() || ip.IsUnspecified() || ip.IsMulticast() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() || ip == netip.MustParseAddr("100.100.100.200") || ip == netip.MustParseAddr("fd00:ec2::254") || ip == netip.MustParseAddr("168.63.129.16") {
		return false
	}
	allowed := false
	for _, r := range p.rules {
		if r.prefix.Contains(ip) && r.ports[port] && (r.host == "" || r.host == strings.ToLower(host)) {
			allowed = true
			break
		}
	}
	return allowed && (p.remote == nil || p.remote.allowed(host, port, ip))
}
func (p *Policy) DialContext(ctx context.Context, network, address string) (net.Conn, error) {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return nil, ErrDenied
	}
	host, port, e := net.SplitHostPort(address)
	if e != nil {
		return nil, ErrDenied
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	ips, code := p.approvedAddresses(ctx, host, port)
	if code != "" {
		return nil, ErrDenied
	}
	for _, ip := range ips {
		c, e := (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext(ctx, network, net.JoinHostPort(ip.Unmap().String(), port))
		if e == nil {
			if err := remotedialer.BoundSocket(c); err != nil {
				c.Close()
				return nil, ErrDenied
			}
			return c, nil
		}
	}
	return nil, errors.New("edge target unavailable")
}

// Both forwarding and local preflight approve the entire same DNS result before
// dialing any pinned address. A diagnostic classification never changes policy.
func (p *Policy) approvedAddresses(ctx context.Context, host, port string) ([]netip.Addr, string) {
	ips, err := p.resolve(ctx, "ip", host)
	if err != nil || len(ips) == 0 {
		return nil, "dns_failed"
	}
	for _, ip := range ips {
		if !p.allowed(host, port, ip) {
			return ips, "acl_denied"
		}
	}
	return ips, ""
}
