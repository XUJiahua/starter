// Package egressproxy validates an explicit deployment-owned CONNECT endpoint.
// Callers retain their independent destination, authentication and TLS policies.
package egressproxy

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
)

var ErrEndpoint = errors.New("invalid explicit egress proxy")

func Parse(raw string) (*url.URL, error) {
	if raw == "" {
		return nil, nil
	}
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 128 || u.Scheme != "http" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" {
		return nil, ErrEndpoint
	}
	ip, err := netip.ParseAddr(u.Hostname())
	port, portErr := strconv.Atoi(u.Port())
	if err != nil || !ip.Is4() || (!ip.IsPrivate() && !ip.IsLoopback()) || portErr != nil || port < 1 || port > 65535 || raw != "http://"+net.JoinHostPort(ip.String(), strconv.Itoa(port)) {
		return nil, ErrEndpoint
	}
	return u, nil
}
