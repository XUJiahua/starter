package tunneldomain

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"log"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
)

func TestSuffixAndHostBoundary(t *testing.T) {
	const console = "https://console.example.co.uk"
	for _, suffix := range []string{"", "example", "co.uk", "localhost", "127.0.0.1", "::1", "example.123", "*.example.net", ".example.net", "apps..test", "apps.example.net.", "https://apps.example.net", "apps.example.net:443", "Admin.example.net", "-edge.example.net", strings.Repeat("z", 64) + ".com", strings.Repeat("a.", 94) + "net"} {
		if err := Validate(suffix, console); access.ReasonCode(err) != "domain_invalid" {
			t.Errorf("bad suffix %q: %v", suffix, err)
		}
	}
	for _, suffix := range []string{"example.co.uk", "console.example.co.uk", "apps.example.co.uk", "child.console.example.co.uk"} {
		if err := Validate(suffix, console); access.ReasonCode(err) != "domain_console" {
			t.Errorf("console boundary: %s: %v", suffix, err)
		}
	}
	for _, url := range []string{console, "http://127.0.0.1:8000", ""} {
		if err := Validate("apps.example.net", url); err != nil {
			t.Error(err)
		}
	}
	const suffix = "apps.example.net"
	label := "sales-dev-0123456789abcdef"
	for _, name := range []string{"a", strings.Repeat("a", MaxSlug), "sales-dev"} {
		if Slug(name+"-0123456789abcdef."+suffix, suffix) != name {
			t.Errorf("valid slug %q rejected", name)
		}
	}
	for _, host := range []string{suffix, "api-0123456789abcdef." + suffix, "sales." + suffix, label + "." + suffix + ":443", label + "." + suffix + ".", "x." + label + "." + suffix, label + "." + suffix + ".attacker", label + ".apps.example.org", strings.ToUpper(label) + "." + suffix, "xn--test-0123456789abcdef." + suffix} {
		if Slug(host, suffix) != "" {
			t.Errorf("accepted %q", host)
		}
	}
}

func TestProbeRejectsWholeAnswerBeforeDial(t *testing.T) {
	for _, ip := range []string{"127.0.0.1", "::ffff:10.0.0.1", "169.254.169.254", "100.64.1.2", "168.63.129.16", "172.19.1.1", "192.88.99.2", "0.0.0.0", "192.168.0.9", "192.0.2.8", "224.1.1.1", "::1", "::2", "fd00::1", "64:ff9b::a00:1", "2002::1", "2001:db8::1", "3fff::1", "fe80::1234%en0"} {
		c := Checker{lookup: func(context.Context, string, string) ([]netip.Addr, error) {
			return []netip.Addr{netip.MustParseAddr("8.8.8.8"), netip.MustParseAddr(ip)}, nil
		},
			dial: func(context.Context, string, string) (net.Conn, error) {
				t.Fatal("dial for mixed private DNS answer")
				return nil, nil
			}}
		if got, e := c.Check(t.Context(), "apps.example.net"); got != "unsafe" || e != nil {
			t.Errorf("blocked %s: %s %v", ip, got, e)
		}
	}
	c := Checker{lookup: func(context.Context, string, string) ([]netip.Addr, error) { return nil, errors.New("no DNS") }}
	if got, e := c.Check(t.Context(), "apps.example.net"); got != "dns" || e != nil {
		t.Fatalf("DNS: %s %v", got, e)
	}
	calls := 0
	c.lookup = func(context.Context, string, string) ([]netip.Addr, error) {
		return []netip.Addr{netip.MustParseAddr("2606:4700::1111")}, nil
	}
	c.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
		calls++
		if network != "tcp" || address != "[2606:4700::1111]:443" {
			t.Errorf("not pinned: %s %s", network, address)
		}
		return nil, errors.New("offline")
	}
	if got, e := c.Check(t.Context(), "apps.example.net"); got != "connect" || e != nil || calls != 1 {
		t.Fatalf("connect: %s %v", got, e)
	}
}

// The only dial is loopback. Verify the real TLS handshake and Host through
// an ephemeral trust pool scoped to this test, with no system trust changes.
func TestProbeTLSRouteAndOneTimeInstance(t *testing.T) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	cert := &x509.Certificate{SerialNumber: big.NewInt(1), DNSNames: []string{"*.apps.example.net"}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}, KeyUsage: x509.KeyUsageDigitalSignature}
	der, err := x509.CreateCertificate(rand.Reader, cert, cert, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	leaf, err := x509.ParseCertificate(der)
	if err != nil {
		t.Fatal(err)
	}
	roots := x509.NewCertPool()
	roots.AddCert(leaf)
	for _, want := range []string{"tls", "route", "instance", "oversize", Passed} {
		t.Run(want, func(t *testing.T) {
			c := Checker{tlsConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}}
			suffix := "apps.example.net"
			if want == "tls" {
				suffix = "other.example.net"
			}
			var calls atomic.Int32
			var host string
			c.lookup = func(ctx context.Context, network, target string) ([]netip.Addr, error) {
				if network != "ip" || !strings.HasPrefix(target, "check-") || !strings.HasSuffix(target, "."+suffix+".") {
					t.Fatalf("non-absolute DNS target %q", target)
				}
				host = strings.TrimSuffix(target, ".")
				if _, e := c.Check(ctx, suffix); access.ReasonCode(e) != "domain_busy" {
					t.Error("second check admitted")
				}
				return []netip.Addr{netip.MustParseAddr("8.8.4.4")}, nil
			}
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Host != r.TLS.ServerName || r.URL.RequestURI() != Path || r.Header.Get("Cookie") != "" || r.Header.Get("Authorization") != "" {
					t.Error("unexpected outbound request")
				}
				switch want {
				case "route":
					http.Redirect(w, r, "https://127.0.0.1:1/", 302)
					return
				case "instance":
					io.WriteString(w, strings.TrimPrefix(strings.Split(r.Host, ".")[0], "check-"))
					return
				}
				for _, part := range []string{"host", "path", "method", "query"} {
					bad := r.Clone(t.Context())
					switch part {
					case "host":
						bad.Host = "old." + suffix
					case "path":
						bad.URL.Path += "/"
					case "method":
						bad.Method = "POST"
					case "query":
						bad.URL.RawQuery = "p=1"
					}
					if c.Respond(httptest.NewRecorder(), bad) {
						t.Error("challenge accepted wrong " + part)
					}
				}
				if !c.Respond(w, r) || c.Respond(httptest.NewRecorder(), r) {
					t.Error("one-time proof invalid")
				}
				if want == "oversize" {
					io.WriteString(w, "extra")
				}
			}))
			server.Config.ErrorLog = log.New(io.Discard, "", 0)
			server.TLS = &tls.Config{Certificates: []tls.Certificate{{Certificate: [][]byte{der}, PrivateKey: key}}}
			server.StartTLS()
			defer server.Close()
			c.dial = func(ctx context.Context, network, address string) (net.Conn, error) {
				if network != "tcp" || address != "8.8.4.4:443" {
					t.Fatalf("expected literal address, got %s %s", network, address)
				}
				return (&net.Dialer{}).DialContext(ctx, network, server.Listener.Addr().String())
			}
			got, e := c.Check(t.Context(), suffix)
			expected := want
			if want == "oversize" {
				expected = "instance"
			}
			if e != nil || got != expected {
				t.Fatalf("check got %s %v, want %s", got, e, expected)
			}
			if (want == "tls" && calls.Load() != 0) || (want != "tls" && calls.Load() != 1) {
				t.Errorf("unexpected request count: %d", calls.Load())
			}
			req := httptest.NewRequest("GET", Path, nil)
			req.Host = host
			if c.Respond(httptest.NewRecorder(), req) {
				t.Error("stale challenge accepted")
			}
		})
	}
}
