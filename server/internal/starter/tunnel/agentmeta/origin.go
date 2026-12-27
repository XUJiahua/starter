package agentmeta

import (
	"errors"
	"net"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
)

var ErrOrigin = errors.New("invalid origin")

// ConsoleOrigin canonicalizes the deployment setting once so the exact
// Host sent by a browser also matches the stored verification origin.
func ConsoleOrigin(raw string) (*url.URL, error) {
	u, err := ParseOrigin(strings.ToLower(raw))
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
		n, _ := strconv.Atoi(port) // validated by ParseOrigin
		if !(u.Scheme == "https" && n == 443 || u.Scheme == "http" && n == 80) {
			host += ":" + strconv.Itoa(n)
		}
	}
	u.Host = host
	return u, nil
}

func ParseOrigin(raw string) (*url.URL, error) {
	u, e := url.Parse(raw)
	if e != nil || strings.Contains(raw, "#") || u.Opaque != "" || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawFragment != "" || u.Path != "" || u.RawPath != "" || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") {
		return nil, ErrOrigin
	}
	host := u.Hostname()
	if host == "" || host != strings.ToLower(host) || strings.HasSuffix(host, ".") || strings.ContainsAny(host, "*%/\\ ") {
		return nil, ErrOrigin
	}
	if net.ParseIP(host) == nil {
		if len(host) > 253 {
			return nil, ErrOrigin
		}
		for _, label := range strings.Split(host, ".") {
			if len(label) == 0 || len(label) > 63 || label[0] == '-' || label[len(label)-1] == '-' {
				return nil, ErrOrigin
			}
			for _, c := range label {
				if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
					return nil, ErrOrigin
				}
			}
		}
	}
	if port := u.Port(); port != "" {
		n, e := strconv.Atoi(port)
		if e != nil || n < 1 || n > 65535 {
			return nil, ErrOrigin
		}
	} else if strings.HasSuffix(u.Host, ":") {
		return nil, ErrOrigin
	}
	return u, nil
}
