// Task-owned acceptance fixture, never linked into production commands. Its
// explicit modes cannot invoke shell commands or select an arbitrary IdP relay.
package main

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httputil"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/gorilla/websocket"
)

const (
	defaultCertificateValidityHours = 12
	maxCertificateValidityHours     = 168
)

// certificateValidityHours is an optional strict integer field. Absence keeps
// the ordinary 12h fixture lifetime; any explicit value (including null, zero,
// negative, non-integer or >7d) is rejected by the closed fixture config.
type certificateValidityHours struct {
	set   bool
	hours int
}

func (v *certificateValidityHours) UnmarshalJSON(raw []byte) error {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return errors.New("certificate validity hours must be a strict integer 1..168")
	}
	var hours int
	if err := json.Unmarshal(trimmed, &hours); err != nil {
		return errors.New("certificate validity hours must be a strict integer 1..168")
	}
	if hours < 1 || hours > maxCertificateValidityHours {
		return errors.New("certificate validity hours must be a strict integer 1..168")
	}
	v.set = true
	v.hours = hours
	return nil
}

func (v certificateValidityHours) value() (int, error) {
	if !v.set {
		return defaultCertificateValidityHours, nil
	}
	if v.hours < 1 || v.hours > maxCertificateValidityHours {
		return 0, errors.New("certificate validity hours must be a strict integer 1..168")
	}
	return v.hours, nil
}

type configuration struct {
	Identity      *identityConfiguration   `json:"identity"`
	Mode          string                   `json:"mode"`
	Listen        string                   `json:"listen"`
	Directory     string                   `json:"directory"`
	Names         []string                 `json:"names"`
	Hosts         []string                 `json:"hosts"`
	Backend       string                   `json:"backend"`
	Targets       []string                 `json:"targets"`
	Cookie        string                   `json:"cookie"`
	ProbeID       string                   `json:"probeId"`
	ValidityHours certificateValidityHours `json:"validityHours"`
	PageContext   string                   `json:"pageContext"`
	Deployment    string                   `json:"deployment"`
}

func certificates(c configuration) error {
	if !filepath.IsAbs(c.Directory) || len(c.Names) == 0 || len(c.Names) > 64 {
		return errors.New("invalid certificate fixture")
	}
	validityHours, e := c.ValidityHours.value()
	if e != nil {
		return e
	}
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return e
	}
	serial, e := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if e != nil {
		return e
	}
	notBefore := time.Now().Add(-time.Minute)
	notAfter := notBefore.Add(time.Duration(validityHours) * time.Hour)
	ca := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "disposable-tunnel-suite"}, NotBefore: notBefore, NotAfter: notAfter, IsCA: true, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageCertSign | x509.KeyUsageDigitalSignature}
	der, e := x509.CreateCertificate(rand.Reader, ca, ca, &key.PublicKey, key)
	if e != nil {
		return e
	}
	ca, e = x509.ParseCertificate(der)
	if e != nil {
		return e
	}
	serverKey, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		return e
	}
	serial, e = rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 120))
	if e != nil {
		return e
	}
	server := &x509.Certificate{SerialNumber: serial, Subject: pkix.Name{CommonName: "task-owned-fixture"}, NotBefore: ca.NotBefore, NotAfter: ca.NotAfter, BasicConstraintsValid: true, KeyUsage: x509.KeyUsageDigitalSignature, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	for _, name := range c.Names {
		if ip := net.ParseIP(name); ip != nil {
			server.IPAddresses = append(server.IPAddresses, ip)
		} else {
			if strings.ContainsAny(name, "/:* ") || len(name) > 253 {
				return errors.New("invalid certificate name")
			}
			server.DNSNames = append(server.DNSNames, name)
		}
	}
	serverDER, e := x509.CreateCertificate(rand.Reader, server, ca, &serverKey.PublicKey, key)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(c.Directory, 0700); e != nil {
		return e
	}
	write := func(name, kind string, b []byte, mode os.FileMode) error {
		return os.WriteFile(filepath.Join(c.Directory, name), pem.EncodeToMemory(&pem.Block{Type: kind, Bytes: b}), mode)
	}
	caKey, e := x509.MarshalPKCS8PrivateKey(key)
	if e != nil {
		return e
	}
	serverPK, e := x509.MarshalPKCS8PrivateKey(serverKey)
	if e != nil {
		return e
	}
	for _, file := range []struct {
		name, kind string
		b          []byte
		mode       os.FileMode
	}{{"ca.crt", "CERTIFICATE", der, 0644}, {"ca.key", "PRIVATE KEY", caKey, 0600}, {"server.crt", "CERTIFICATE", serverDER, 0644}, {"server.key", "PRIVATE KEY", serverPK, 0600}} {
		if e = write(file.name, file.kind, file.b, file.mode); e != nil {
			return e
		}
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"status": "created", "names": len(c.Names), "caSHA256": fmt.Sprintf("%x", sha256.Sum256(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))), "validityHours": validityHours, "notBefore": ca.NotBefore.UTC().Format(time.RFC3339), "notAfter": ca.NotAfter.UTC().Format(time.RFC3339)})
}

func probe(c configuration) error {
	if len(c.Targets) > 128 {
		return errors.New("too many probe targets")
	}
	interfaces, e := net.Interfaces()
	if e != nil {
		return e
	}
	inventory := map[string][]string{}
	for _, nic := range interfaces {
		addresses, e := nic.Addrs()
		if e != nil {
			return e
		}
		for _, address := range addresses {
			inventory[nic.Name] = append(inventory[nic.Name], address.String())
		}
	}
	type result struct {
		Address   string `json:"address"`
		Connected bool   `json:"connected"`
	}
	results := make([]result, len(c.Targets))
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, address := range c.Targets {
		host, _, e := net.SplitHostPort(address)
		if e != nil || net.ParseIP(host) == nil {
			return errors.New("probe requires explicit owned IP and port")
		}
		slots <- struct{}{}
		wg.Add(1)
		go func(i int, address string) {
			defer wg.Done()
			defer func() { <-slots }()
			conn, e := net.DialTimeout("tcp", address, 500*time.Millisecond)
			results[i] = result{address, e == nil}
			if conn != nil {
				conn.Close()
			}
		}(i, address)
	}
	wg.Wait()
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"interfaces": inventory, "probes": results})
}

func frontend(c configuration) (http.Handler, error) {
	u, e := url.Parse(c.Backend)
	if e != nil || u.Scheme != "http" || net.ParseIP(u.Hostname()) == nil || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Path != "" || len(c.Hosts) == 0 || len(c.Hosts) > 16 {
		return nil, errors.New("invalid fixed frontend backend")
	}
	allowed := map[string]bool{}
	for _, host := range c.Hosts {
		if host == "" || allowed[host] {
			return nil, errors.New("invalid frontend hosts")
		}
		allowed[host] = true
	}
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(u)
		r.Out.Host = r.In.Host
		for _, key := range []string{"Forwarded", "X-Forwarded-For", "X-Forwarded-Host", "X-Forwarded-Proto", "X-Forwarded-Port", "X-Real-Ip"} {
			r.Out.Header.Del(key)
		}
	}, FlushInterval: -1, Transport: &http.Transport{Proxy: nil, MaxResponseHeaderBytes: 64 << 10, DisableCompression: true}, ErrorLog: nil, ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) {
		http.Error(w, "fixture backend unavailable", 502)
	}}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !allowed[r.Host] {
			http.Error(w, "unlisted host", 421)
			return
		}
		proxy.ServeHTTP(w, r)
	}), nil
}

// Chrome149 binds CDP to its namespace loopback despite the address flag. This
// acceptance-only shim has one compiled destination and a fixed loopback public
// authority; it cannot forward an IdP/application or trust a caller's Host.
func browserCDP(c configuration) (http.Handler, error) {
	if c.Listen != "0.0.0.0:9223" || len(c.Hosts) != 1 {
		return nil, errors.New("invalid browser CDP fixture")
	}
	host, port, e := net.SplitHostPort(c.Hosts[0])
	numericPort, portError := strconv.Atoi(port)
	if e != nil || portError != nil || numericPort < 1025 || numericPort > 65535 || host != "127.0.0.1" {
		return nil, errors.New("invalid CDP public authority")
	}
	target, _ := url.Parse("http://127.0.0.1:9222")
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) {
		r.SetURL(target)
		r.Out.Host = "127.0.0.1:9222"
		r.Out.Header.Del("Origin")
	}, Transport: &http.Transport{Proxy: nil, MaxResponseHeaderBytes: 64 << 10, DisableCompression: true}, ErrorHandler: func(w http.ResponseWriter, r *http.Request, e error) {
		http.Error(w, "browser debugger unavailable", 502)
	}}
	proxy.ModifyResponse = func(r *http.Response) error {
		if strings.TrimSuffix(r.Request.URL.Path, "/") != "/json/version" {
			return nil
		}
		raw, e := io.ReadAll(io.LimitReader(r.Body, 65537))
		r.Body.Close()
		if e != nil || len(raw) > 65536 {
			return errors.New("CDP metadata limit")
		}
		var value map[string]any
		if json.Unmarshal(raw, &value) != nil {
			return errors.New("invalid CDP metadata")
		}
		endpoint, ok := value["webSocketDebuggerUrl"].(string)
		if !ok {
			return errors.New("missing CDP endpoint")
		}
		u, e := url.Parse(endpoint)
		if e != nil || u.Scheme != "ws" || u.Host != "127.0.0.1:9222" && u.Host != "localhost:9222" || !strings.HasPrefix(u.Path, "/devtools/browser/") {
			return errors.New("unexpected Chrome endpoint")
		}
		u.Host = c.Hosts[0]
		value["webSocketDebuggerUrl"] = u.String()
		body, e := json.Marshal(value)
		if e != nil {
			return e
		}
		r.Body = io.NopCloser(bytes.NewReader(body))
		r.ContentLength = int64(len(body))
		r.Header.Set("Content-Length", fmt.Sprint(len(body)))
		return nil
	}
	slots := make(chan struct{}, 8)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != c.Hosts[0] || r.Method != "GET" || r.URL.RawQuery != "" || strings.TrimSuffix(r.URL.Path, "/") != "/json/version" && !strings.HasPrefix(r.URL.Path, "/devtools/browser/") {
			http.Error(w, "unlisted debugger entry", 421)
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		case <-r.Context().Done():
			return
		default:
			http.Error(w, "debugger capacity", 429)
			return
		}
		proxy.ServeHTTP(w, r)
	}), nil
}

const demoPage = `<!doctype html>
<html lang="zh-CN"><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<title>内网接入演示</title>
<style>body{font:1rem/1.7 system-ui;color:#19324a;background:#f4f7fb;margin:0}main{max-width:34rem;margin:12vh auto;padding:2rem;background:white;border-top:4px solid #165dcc}strong{color:#10745a}h1{font-size:1.6rem}</style>
<main><strong>内网接入演示</strong><h1>已访问内网示例应用</h1>
<p>这次请求通过业务入口和出站 Agent 到达了内网服务。</p>
<p>此页面仅演示访问链路。要检查服务是否持续可用，请回到控制台，选择“维护接入”中的“业务健康与历史”。</p></main></html>`

func demoNavigation(r *http.Request) bool {
	if (r.Host != "onboarding.tunnel.test:8443" && r.Host != "demo.tunnel.test:8443") || r.URL.RequestURI() != "/" || (r.Method != http.MethodGet && r.Method != http.MethodHead) {
		return false
	}
	for _, part := range strings.Split(r.Header.Get("Accept"), ",") {
		if strings.EqualFold(strings.TrimSpace(part), "text/html") {
			return true
		}
	}
	return false
}

func echo(edge string) http.Handler {
	var writes atomic.Int64
	// Task-only health oracle: no reset/control input and no unbounded counter.
	// HEAD and GET share the same per-instance three-failure sequence.
	var healthMu sync.Mutex
	healthReads := 0
	var largeMu sync.Mutex
	largeStates := map[string]*largeState{}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Tunnel-Fixture-Edge", edge)
		if demoNavigation(r) {
			w.Header().Set("Vary", "Accept")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			if r.Method == http.MethodGet {
				_, _ = io.WriteString(w, demoPage)
			}
			return
		}
		switch r.URL.Path {
		case "/health-sequence":
			if r.URL.RawQuery != "" || r.URL.ForceQuery {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.Method != http.MethodGet && r.Method != http.MethodHead {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			healthMu.Lock()
			status := http.StatusOK
			if healthReads < 3 {
				healthReads++
				status = http.StatusServiceUnavailable
			}
			healthMu.Unlock()
			w.WriteHeader(status)
		case "/ws":
			conn, e := (&websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == "https://"+r.Host }}).Upgrade(w, r, nil)
			if e != nil {
				return
			}
			defer conn.Close()
			conn.SetReadLimit(64 << 10)
			for {
				kind, b, e := conn.ReadMessage()
				if e != nil {
					return
				}
				if conn.WriteMessage(kind, b) != nil {
					return
				}
			}
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			w.WriteHeader(200)
			flusher, ok := w.(http.Flusher)
			if !ok {
				return
			}
			ticker := time.NewTicker(250 * time.Millisecond)
			defer ticker.Stop()
			for i := 0; ; i++ {
				if _, e := fmt.Fprintf(w, "data: %d\n\n", i); e != nil {
					return
				}
				flusher.Flush()
				select {
				case <-r.Context().Done():
					return
				case <-ticker.C:
				}
			}
		case "/one-kib":
			w.Header().Set("Content-Type", "application/octet-stream")
			w.Write(bytes.Repeat([]byte("x"), 1024))
		case "/large-state":
			id := r.URL.Query().Get("capacityRun")
			if !validCapacityID(id) {
				w.WriteHeader(400)
				return
			}
			largeMu.Lock()
			state := largeStates[id]
			var copy largeState
			if state != nil {
				copy = *state
			}
			largeMu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{"known": state != nil, "state": copy})
			return
		case "/large":
			id := r.URL.Query().Get("capacityRun")
			if !validCapacityID(id) {
				w.WriteHeader(400)
				return
			}
			largeMu.Lock()
			if largeStates[id] != nil || len(largeStates) >= 2 {
				largeMu.Unlock()
				w.WriteHeader(429)
				return
			}
			state := &largeState{ID: id, StartedAt: time.Now().UnixMilli(), Reason: "active"}
			largeStates[id] = state
			largeMu.Unlock()
			reason := "completed"
			defer func() {
				largeMu.Lock()
				defer largeMu.Unlock()
				state.EndedAt = time.Now().UnixMilli()
				if r.Context().Err() != nil {
					state.Reason = "request_cancelled"
				} else {
					state.Reason = reason
				}
			}()
			w.Header().Set("Content-Type", "application/octet-stream")
			chunk := bytes.Repeat([]byte("x"), 16<<10)
			for range 2048 {
				n, e := w.Write(chunk)
				largeMu.Lock()
				state.BytesWritten += int64(n)
				state.LastWriteAt = time.Now().UnixMilli()
				largeMu.Unlock()
				if e != nil {
					reason = "write_error"
					return
				}
				if e = http.NewResponseController(w).Flush(); e != nil {
					reason = "write_error"
					return
				}
			}
		case "/held":
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			<-r.Context().Done()
		case "/slow":
			<-r.Context().Done()
		case "/write-and-disconnect":
			writes.Add(1)
			if h, ok := w.(http.Hijacker); ok {
				conn, _, e := h.Hijack()
				if e == nil {
					conn.Close()
				}
			}
		case "/write-count":
			_ = json.NewEncoder(w).Encode(map[string]int64{"writes": writes.Load()})
		default:
			h := sha256.New()
			n, e := io.Copy(h, http.MaxBytesReader(w, r.Body, 32<<20))
			if e != nil {
				http.Error(w, "body limit", 413)
				return
			}
			if r.Method != "GET" && r.Method != "HEAD" {
				writes.Add(1)
			}
			cookieNames := []string{}
			for _, cookie := range r.Cookies() {
				cookieNames = append(cookieNames, cookie.Name)
			}
			w.Header().Set("X-Tunnel-Fixture", "owned-diagnostic")
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{"fixture": "transport-only", "method": r.Method, "path": r.URL.Path, "query": r.URL.RawQuery, "host": r.Host, "origin": r.Header.Get("Origin"), "bytes": n, "sha256": hex.EncodeToString(h.Sum(nil)), "cookieNames": cookieNames, "identityHeaderAbsent": r.Header.Get("X-Token") == "" && r.Header.Get("Authorization") == "" && r.Header.Get("Forwarded") == ""})
		}
	})
}

func decodeFixtureConfig(input io.Reader) (configuration, error) {
	var c configuration
	decoder := json.NewDecoder(io.LimitReader(input, 32769))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&c) != nil || decoder.Decode(new(any)) != io.EOF {
		return configuration{}, errors.New("invalid fixture config")
	}
	if c.ValidityHours.set && c.Mode != "certificates" {
		return configuration{}, errors.New("invalid fixture config")
	}
	return c, nil
}

func run() error {
	if len(os.Args) != 2 {
		return errors.New("explicit fixture configuration required")
	}
	var input io.Reader
	if os.Args[1] == "-probe-stdin" || os.Args[1] == "-request-stdin" || os.Args[1] == "-identity-stdin" {
		input = os.Stdin
	} else {
		f, e := os.Open(os.Args[1])
		if e != nil {
			return errors.New("fixture config unavailable")
		}
		defer f.Close()
		input = f
	}
	c, e := decodeFixtureConfig(input)
	if e != nil {
		return e
	}
	if os.Args[1] == "-probe-stdin" && c.Mode != "probe" {
		return errors.New("stdin only permits bounded probe")
	}
	if os.Args[1] == "-identity-stdin" && c.Mode != "identity" {
		return errors.New("stdin only permits finite identity fixture")
	}
	if c.Mode == "identity" {
		return identityFixture(c)
	}
	if os.Args[1] == "-request-stdin" && c.Mode != "measure" && c.Mode != "slow-client" {
		return errors.New("stdin only permits finite measurement")
	}
	if c.Mode == "measure" {
		return measure(c)
	}
	if c.Mode == "slow-client" {
		return slowClient(c)
	}
	if c.Mode == "certificates" {
		return certificates(c)
	}
	if c.Mode == "probe" {
		return probe(c)
	}
	var handler http.Handler
	switch c.Mode {
	case "frontend":
		handler, e = frontend(c)
	case "cdp":
		handler, e = browserCDP(c)
	case "echo":
		if len(c.Names) != 1 || (c.Names[0] != "a" && c.Names[0] != "b") {
			return errors.New("explicit finite echo identity required")
		}
		handler = echo(c.Names[0])
	default:
		return errors.New("unknown fixture mode")
	}
	if e != nil {
		return e
	}
	server := &http.Server{Addr: c.Listen, Handler: handler, ReadHeaderTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 64 << 10, TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12}}
	ctx, cancel := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		if c.Mode == "frontend" {
			done <- server.ListenAndServeTLS(filepath.Join(c.Directory, "server.crt"), filepath.Join(c.Directory, "server.key"))
		} else {
			done <- server.ListenAndServe()
		}
	}()
	select {
	case e = <-done:
		if e != http.ErrServerClosed {
			return errors.New("fixture listener failed")
		}
	case <-ctx.Done():
		stop, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if server.Shutdown(stop) != nil {
			return server.Close()
		}
	}
	return nil
}
func main() {
	if err := run(); err != nil {
		var failure *measurementFailure
		if errors.As(err, &failure) {
			_ = json.NewEncoder(os.Stderr).Encode(failure)
		} else {
			fmt.Fprintln(os.Stderr, "tunnel fixture failed; private diagnostic required")
		}
		os.Exit(1)
	}
}
