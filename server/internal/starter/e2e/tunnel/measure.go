package main

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"
	"time"
)

type measurementFailure struct {
	Format     string `json:"format"`
	Mode       string `json:"mode"`
	Phase      string `json:"phase"`
	Code       string `json:"code"`
	HTTPStatus int    `json:"httpStatus"`
	ReadBytes  int    `json:"readBytes"`
}

func (*measurementFailure) Error() string { return "finite measurement failed" }
func slowFailure(phase, code string, status, read int) error {
	return &measurementFailure{Format: "starter-tunnel-measurement-failure/v1", Mode: "slow-client", Phase: phase, Code: code, HTTPStatus: status, ReadBytes: read}
}

// Fixed acceptance operations; never linked into production HTTP handlers.
func measure(c configuration) error {
	if len(c.Targets) != 1 || c.Cookie != "" {
		return errors.New("invalid direct measurement fixture")
	}
	host, port, err := net.SplitHostPort(c.Targets[0])
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsPrivate() || port != "8081" {
		return errors.New("invalid direct measurement peer")
	}
	transport := &http.Transport{Proxy: nil, DisableCompression: true, MaxResponseHeaderBytes: 64 << 10}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	type sample struct {
		Milliseconds float64 `json:"milliseconds"`
		Status       int     `json:"status"`
		Bytes        int64   `json:"bytes"`
		Protocol     string  `json:"protocol"`
		SHA256       string  `json:"sha256"`
	}
	samples := make([]sample, 0, 200)
	for i := 0; i < 220; i++ {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+c.Targets[0]+"/one-kib", nil)
		start := time.Now()
		res, e := client.Do(req)
		if e != nil {
			return errors.New("direct measurement unavailable")
		}
		body, e := io.ReadAll(io.LimitReader(res.Body, 1025))
		res.Body.Close()
		if e != nil || res.StatusCode != 200 || len(body) != 1024 {
			return errors.New("direct measurement response mismatch")
		}
		digest := sha256.Sum256(body)
		if i >= 20 {
			samples = append(samples, sample{float64(time.Since(start)) / float64(time.Millisecond), res.StatusCode, int64(len(body)), res.Proto, hex.EncodeToString(digest[:])})
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"mode": "direct-own-edge", "warmups": 20, "samples": samples})
}

func slowClient(c configuration) error {
	shared := len(c.Hosts) == 1 && c.Hosts[0] == "issues.tunnel.test"
	path := "/large?capacityRun=" + c.ProbeID
	if shared {
		raw, err := base64.RawURLEncoding.DecodeString(c.PageContext)
		if err != nil || len(raw) != 32 || base64.RawURLEncoding.EncodeToString(raw) != c.PageContext || !validCapacityID(c.Deployment) {
			return errors.New("invalid shared slow-client binding")
		}
		path = "/download?ctx=" + c.PageContext + "&deployment=" + c.Deployment
	} else if c.PageContext != "" || c.Deployment != "" {
		return errors.New("unexpected shared binding")
	}

	if !validCapacityID(c.ProbeID) || len(c.Targets) != 1 || !(c.Hosts != nil && len(c.Hosts) == 1 && (c.Hosts[0] == "stream-a.tunnel.test" || c.Hosts[0] == "stream-b.tunnel.test" || shared)) || !validSlowClientCookies(c.Cookie, c.PageContext, shared) {
		return errors.New("invalid finite slow-client fixture")
	}
	host, port, err := net.SplitHostPort(c.Targets[0])
	ip := net.ParseIP(host)
	if err != nil || ip == nil || !ip.IsPrivate() || port != "8443" {
		return errors.New("invalid finite frontend peer")
	}
	ca, err := os.ReadFile("/fixture/tls/ca.crt")
	if err != nil {
		return errors.New("slow-client CA unavailable")
	}
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(ca) {
		return errors.New("slow-client CA invalid")
	}
	dialer := &net.Dialer{Timeout: 2 * time.Second}
	effectiveReceiveBuffer := 0
	transport := &http.Transport{Proxy: nil, DisableCompression: true, DisableKeepAlives: true, MaxResponseHeaderBytes: 64 << 10, TLSClientConfig: &tls.Config{RootCAs: roots, ServerName: c.Hosts[0], MinVersion: tls.VersionTLS12}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != c.Hosts[0]+":8443" {
			return nil, errors.New("unreviewed slow-client address")
		}
		conn, e := dialer.DialContext(ctx, network, c.Targets[0])
		if e == nil {
			tcp := conn.(*net.TCPConn)
			if e = tcp.SetReadBuffer(16 << 10); e != nil {
				conn.Close()
				return nil, e
			}
			raw, controlErr := tcp.SyscallConn()
			if controlErr != nil {
				conn.Close()
				return nil, controlErr
			}
			var optionErr error
			if controlErr = raw.Control(func(fd uintptr) {
				effectiveReceiveBuffer, optionErr = syscall.GetsockoptInt(int(fd), syscall.SOL_SOCKET, syscall.SO_RCVBUF)
			}); controlErr != nil || optionErr != nil {
				conn.Close()
				return nil, errors.New("actual socket buffer unavailable")
			}
		}
		return conn, e
	}}
	defer transport.CloseIdleConnections()
	ctx, cancel := context.WithTimeout(context.Background(), 65*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+c.Hosts[0]+":8443"+path, nil)
	req.Header.Set("Cookie", c.Cookie)
	start := time.Now()
	res, err := (&http.Client{Transport: transport, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		return slowFailure("request", "network_or_tls", 0, 0)
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return slowFailure("response", "http_status", res.StatusCode, 0)
	}
	if res.TLS == nil || len(res.TLS.VerifiedChains) == 0 {
		return slowFailure("response", "unverified_tls", res.StatusCode, 0)
	}
	first := make([]byte, 1024)
	n, err := io.ReadFull(res.Body, first)
	if err != nil {
		return slowFailure("response", "short_first_chunk", res.StatusCode, n)
	}
	timer := time.NewTimer(60 * time.Second)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return slowFailure("nonreading", "deadline", res.StatusCode, n)
	case <-timer.C:
	}
	cancel()
	res.Body.Close()
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"mode": "real-slow-tcp-reader", "status": res.StatusCode, "protocol": res.Proto, "readBytes": n, "milliseconds": float64(time.Since(start)) / float64(time.Millisecond), "verifiedTLS": true, "receiveBufferRequestedBytes": 16 << 10, "receiveBufferEffectiveBytes": effectiveReceiveBuffer})
}

// One fresh fixture permits at most two bounded, non-secret lifecycle records.
type largeState struct {
	ID           string `json:"id"`
	StartedAt    int64  `json:"startedAt"`
	EndedAt      int64  `json:"endedAt"`
	LastWriteAt  int64  `json:"lastWriteAt"`
	BytesWritten int64  `json:"bytesWritten"`
	Reason       string `json:"reason"`
}

func validCapacityID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for i, c := range id {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// The slow reader carries exactly its existing source credential plus, only
// in the shared profile, the proof for this precise logical page. Never copy
// all browser cookies into a fixture command or accept arbitrary pairs.
func validSlowClientCookies(raw, page string, shared bool) bool {
	parts := strings.Split(raw, "; ")
	count := 1
	if shared {
		count = 2
	}
	if len(parts) != count {
		return false
	}
	names := []string{"__Host-starter_gateway"}
	if shared {
		names = append(names, "__Host-starter_page_"+page)
	}
	for i, part := range parts {
		name, value, ok := strings.Cut(part, "=")
		if !ok || name != names[i] {
			return false
		}
		decoded, err := base64.RawURLEncoding.DecodeString(value)
		if err != nil || len(decoded) != 32 || base64.RawURLEncoding.EncodeToString(decoded) != value {
			return false
		}
	}
	return true
}
