package oidchttp

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"testing"

	"github.com/doyensec/safeurl"
)

func TestProtectedTransportPublicSocketCIDRs(t *testing.T) {
	cfg := protectedTransportConfig(target{host: "idp.example.com", port: 8443, scheme: "https"})
	if cfg.AllowedIPs != nil || cfg.AllowedIPsCIDR != nil {
		t.Fatal("public targets must not bypass the socket blocklist through an IP allowlist")
	}
	for _, raw := range []string{"8.8.8.8", "104.21.50.251", "172.67.215.118", "::ffff:8.8.8.8", "2606:4700:3035::ac43:d776"} {
		t.Run(raw, func(t *testing.T) {
			ip := net.ParseIP(raw)
			if blocked(netip.MustParseAddr(raw).Unmap()) {
				t.Fatal("public test address rejected by the canonical policy")
			}
			// Exercise the Config actually passed to safeurl.Client, whose socket
			// guard evaluates these net.IPNet values with Contains. No network or
			// private-target exception can hide an IPv4-mapped /0 conversion here.
			for _, prefix := range cfg.BlockedIPsCIDR {
				if prefix.Contains(ip) {
					t.Fatalf("public address rejected by converted socket CIDR %s", prefix.String())
				}
			}
		})
	}
}

func TestProtectedTransportNonPublicSocketCIDRs(t *testing.T) {
	cfg := protectedTransportConfig(target{host: "idp.example.com", port: 8443, scheme: "https"})
	for _, raw := range []string{"0.1.2.3", "10.1.2.3", "100.64.1.1", "127.0.0.1", "169.254.169.254", "172.16.0.1", "192.168.1.1", "192.0.2.1", "198.18.0.1", "224.0.0.1", "240.0.0.1", "::1", "fc00::1", "fe80::1", "ff02::1", "2001:db8::1", "::ffff:127.0.0.1", "::ffff:169.254.169.254", "::ffff:10.1.2.3"} {
		t.Run(raw, func(t *testing.T) {
			if !blocked(netip.MustParseAddr(raw).Unmap()) {
				t.Fatal("nonpublic address accepted by the canonical policy")
			}
			denied := false
			for _, prefix := range cfg.BlockedIPsCIDR {
				denied = denied || prefix.Contains(net.ParseIP(raw))
			}
			if !denied {
				t.Fatal("nonpublic address lost its socket blocklist entry")
			}
		})
	}
}

func TestProtectedMappedLoopbackSocketStillDenied(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	tr := protectedTransport(target{host: "idp.example.com", port: port, scheme: "https"})
	defer tr.CloseIdleConnections()
	for _, host := range []string{"127.0.0.1", "::ffff:127.0.0.1"} {
		conn, err := tr.DialContext(context.Background(), "tcp", net.JoinHostPort(host, strconv.Itoa(port)))
		if conn != nil {
			conn.Close()
		}
		var denied *safeurl.AllowedIPError
		if !errors.As(err, &denied) {
			t.Fatalf("actual socket guard did not reject loopback %s: %T", host, err)
		}
	}
}
