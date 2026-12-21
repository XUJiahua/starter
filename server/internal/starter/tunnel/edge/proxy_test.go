package edge

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
)

func TestParseConfigExplicitTunnelProxy(t *testing.T) {
	base := map[string]any{"controlURL": "https://control.example", "caFile": "/release/roots.crt", "credentialFile": "/private/credential.json", "rules": []Rule{{CIDR: "10.0.0.0/8", Host: "app.internal", Ports: []int{8080}}}}
	for _, value := range []string{"http://127.0.0.1:7890", "http://192.168.1.18:7890"} {
		base["tunnelProxy"] = value
		raw, _ := json.Marshal(base)
		cfg, err := ParseConfig(raw)
		if err != nil {
			t.Fatalf("explicit canonical proxy rejected: %v", err)
		}
		encoded, _ := json.Marshal(cfg)
		var decoded map[string]any
		_ = json.Unmarshal(encoded, &decoded)
		if decoded["tunnelProxy"] != value {
			t.Fatal("explicit proxy was silently lost")
		}
	}
	for _, value := range []any{"http://8.8.8.8:7890", "http://proxy.internal:7890", "http://user:secret@127.0.0.1:7890", "http://127.0.0.1:7890/", "http://127.0.0.1:07890", "http://127.0.0.1:7890?secret=x", "socks5://127.0.0.1:7890", "http://[::1]:7890", 7, nil} {
		base["tunnelProxy"] = value
		raw, _ := json.Marshal(base)
		if _, err := ParseConfig(raw); err == nil {
			t.Fatal("invalid explicit proxy accepted")
		}
	}
}

func TestTunnelProxyActualRuntimeTLSHelloAckAndBearer(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	info := metadataInfo()
	inner := make(chan bool, 1)
	upgrader := websocket.Upgrader{}
	var expectedHost, expectedSNI string
	target := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hello, err := agentmeta.ReadHello(r.Header, info)
		if err != nil {
			t.Error("original hello missing or altered")
			return
		}
		inner <- r.Host == expectedHost && r.TLS.ServerName == expectedSNI && r.Header.Get("Authorization") == "Bearer "+strings.Repeat("s", 43)
		ack, _ := (agentmeta.Ack{Hello: hello, Nonce: "33333333-3333-4333-8333-333333333333"}).HeaderValue()
		headers := http.Header{agentmeta.AckHeader: []string{ack}, remotedialer.ProtocolHeader: []string{remotedialer.ProtocolVersion}}
		ws, err := upgrader.Upgrade(w, r, headers)
		if err != nil {
			t.Error("target upgrade failed")
			return
		}
		defer ws.Close()
		_, _, _ = ws.NextReader()
	}))
	defer target.Close()
	_, port, _ := net.SplitHostPort(target.Listener.Addr().String())
	expectedSNI = target.Certificate().DNSNames[0]
	expectedHost = net.JoinHostPort(expectedSNI, port)
	proxyObservations := make(chan bool, 4)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxyObservations <- r.Method == http.MethodConnect && r.Host == expectedHost && r.Header.Get("Authorization") == "" && r.Header.Get("Cookie") == "" && r.Header.Get("Proxy-Authorization") == ""
		upstream, err := net.DialTimeout("tcp", target.Listener.Addr().String(), time.Second)
		if err != nil {
			t.Error("test target unavailable")
			return
		}
		client, _, err := w.(http.Hijacker).Hijack()
		if err != nil {
			upstream.Close()
			return
		}
		defer client.Close()
		defer upstream.Close()
		_, _ = fmt.Fprint(client, "HTTP/1.1 200 Connection Established\r\n\r\n")
		done := make(chan struct{})
		go func() { defer close(done); _, _ = io.Copy(upstream, client); upstream.Close() }()
		_, _ = io.Copy(client, upstream)
		client.Close()
		<-done
	}))
	defer proxy.Close()
	dir := t.TempDir()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: target.Certificate().Raw})
	cfg := Config{ControlURL: "https://" + expectedHost, CAFile: filepath.Join(dir, "ca.pem"), CredentialFile: filepath.Join(dir, "credential.json"), Rules: []Rule{{CIDR: "10.0.0.0/8", Host: "app.internal", Ports: []int{8080}}}, TunnelProxy: proxy.URL}
	if err := os.WriteFile(cfg.CAFile, ca, 0600); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(Credential{AgentID: "11111111-1111-4111-8111-111111111111", Generation: 2, Secret: strings.Repeat("s", 43)})
	if err := os.WriteFile(cfg.CredentialFile, raw, 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	connected := false
	if err := RunObservedWithBuild(ctx, cfg, info, func(event StatusEvent) {
		if event.Status == "connected" {
			connected = true
			cancel()
		}
	}); err != nil || !connected {
		t.Fatalf("runtime did not connect through explicit proxy: %v", err)
	}
	if !<-inner || !<-proxyObservations {
		t.Fatal("control TLS/Host/SNI/bearer or CONNECT isolation changed")
	}
	// The same proxy cannot substitute an untrusted target certificate.
	d, err := tunnelDialer(cfg, x509.NewCertPool())
	if err != nil {
		t.Fatal(err)
	}
	if ws, _, err := d.DialContext(context.Background(), "wss://"+expectedHost+"/", nil); err == nil {
		ws.Close()
		t.Fatal("untrusted TLS peer accepted through proxy")
	}
	if !<-proxyObservations {
		t.Fatal("negative request bypassed the explicit proxy")
	}
}

func TestTunnelProxyDeadlineRejectAndDefaultEnvironmentIsolation(t *testing.T) {
	d, err := tunnelDialer(Config{}, nil)
	if err != nil || d.Proxy != nil || d.HandshakeTimeout != 5*time.Second {
		t.Fatal("default route or handshake budget changed")
	}
	for _, mode := range []string{"reject", "deadline"} {
		t.Run(mode, func(t *testing.T) {
			proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if mode == "reject" {
					w.WriteHeader(http.StatusProxyAuthRequired)
					return
				}
				<-r.Context().Done()
			}))
			defer proxy.Close()
			d, err := tunnelDialer(Config{TunnelProxy: proxy.URL}, nil)
			if err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
			defer cancel()
			if ws, _, err := d.DialContext(ctx, "wss://control.example/", nil); err == nil {
				ws.Close()
				t.Fatal("rejected or expired CONNECT accepted")
			}
		})
	}
}

func TestTunnelProxyBindsDigestAndPreservesLegacyDefault(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	ca := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	cfg := Config{ControlURL: "https://control.example", CAFile: "/public-roots.pem", CredentialFile: "/private/credential.json", Rules: []Rule{{CIDR: "10.0.0.0/8", Host: "app.internal", Ports: []int{8080}}}}
	legacy, _ := json.Marshal(struct {
		ControlURL, CAHash string
		Rules              []string
	}{cfg.ControlURL, digestBytes(ca), []string{`{"CIDR":"10.0.0.0/8","Host":"app.internal","Ports":[8080]}`}})
	before, err := SecurityDigest(cfg, ca)
	if err != nil || before != digestBytes(append([]byte("starter-edge-config/1\x00"), legacy...)) {
		t.Fatal("default digest changed from the legacy contract")
	}
	cfg.TunnelProxy = "http://127.0.0.1:7890"
	after, err := SecurityDigest(cfg, ca)
	if err != nil || after == before {
		t.Fatal("proxy route not bound into effective safety digest")
	}
	u, _ := url.Parse(cfg.ControlURL)
	_, policy, _ := cfg.validate()
	if after != configurationDigest(u, policy, ca, cfg.TunnelProxy) {
		t.Fatal("relocation and runtime digest disagree")
	}
}
