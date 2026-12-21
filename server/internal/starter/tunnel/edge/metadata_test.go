package edge

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
)

func metadataInfo() agentmeta.Info {
	return agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: "11111111-1111-4111-8111-111111111111", GOOS: "linux", GOARCH: "amd64", Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
}

func TestRuntimeConfigDigestBindsEffectiveACLAndActualCA(t *testing.T) {
	server := httptest.NewTLSServer(http.NotFoundHandler())
	defer server.Close()
	dir := t.TempDir()
	ca := filepath.Join(dir, "ca.pem")
	bytes := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: server.Certificate().Raw})
	if err := os.WriteFile(ca, bytes, 0600); err != nil {
		t.Fatal(err)
	}
	cfg := Config{ControlURL: server.URL, CAFile: ca, CredentialFile: filepath.Join(dir, "credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/8", Host: "PRIVATE.EXAMPLE", Ports: []int{8080, 80, 80}}}}
	_, _, _, first, err := runtimeMetadata(cfg, metadataInfo())
	if err != nil {
		t.Fatal(err)
	}
	// Cosmetic reorder/canonical CIDR and credential path do not reapprove a
	// safety configuration; neither file is opened as credential input here.
	cfg.Rules = []Rule{{CIDR: "127.0.0.0/8", Host: "private.example", Ports: []int{80, 8080}}}
	cfg.CredentialFile = filepath.Join(dir, "new-private-path.json")
	_, _, _, same, err := runtimeMetadata(cfg, metadataInfo())
	if err != nil || same.ConfigHash != first.ConfigHash {
		t.Fatal("display/path change altered safety configuration")
	}
	cfg.Rules[0].Ports = []int{8080}
	_, _, _, different, err := runtimeMetadata(cfg, metadataInfo())
	if err != nil || different.ConfigHash == first.ConfigHash {
		t.Fatal("changed ACL retained config digest")
	}
	cfg.Rules[0].Ports = []int{80, 8080}
	// Byte identity deliberately includes the supplied bundle, even if an
	// operator rewrites it to another semantically equivalent PEM encoding.
	if err = os.WriteFile(ca, append(bytes, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	_, _, _, different, err = runtimeMetadata(cfg, metadataInfo())
	if err != nil || different.ConfigHash == first.ConfigHash {
		t.Fatal("changed CA bundle retained digest")
	}
	cfg.CAFile = ""
	if _, _, _, _, err = runtimeMetadata(cfg, metadataInfo()); err == nil {
		t.Fatal("runtime admitted unpinned implicit system root configuration")
	}
}

func TestActualTLSHandshakeRequiresCompatibleUniqueAckBeforeTransport(t *testing.T) {
	hello := agentmeta.Hello{Info: metadataInfo(), ConfigHash: strings.Repeat("c", 64)}
	a := agentmeta.Ack{Hello: hello, Nonce: "33333333-3333-4333-8333-333333333333"}
	value, _ := a.HeaderValue()
	makeWrongAck := func(change func(*agentmeta.Ack)) http.Header {
		bad := a
		change(&bad)
		raw, _ := json.Marshal(bad)
		return http.Header{agentmeta.AckHeader: []string{base64.RawURLEncoding.EncodeToString(raw)}}
	}
	for name, headers := range map[string]http.Header{
		"valid":            {agentmeta.AckHeader: []string{value}},
		"wrong_build":      makeWrongAck(func(a *agentmeta.Ack) { a.BuildID = "22222222-2222-4222-8222-222222222222" }),
		"wrong_source":     makeWrongAck(func(a *agentmeta.Ack) { a.SourceHash = strings.Repeat("d", 64) }),
		"wrong_capability": makeWrongAck(func(a *agentmeta.Ack) { a.Capability = "unsupported" }),
		"invalid_nonce":    makeWrongAck(func(a *agentmeta.Ack) { a.Nonce = "not-a-server-nonce" }),
		"missing":          {},
		"duplicate":        {agentmeta.AckHeader: []string{value, value}},
		"oversized":        {agentmeta.AckHeader: []string{strings.Repeat("A", agentmeta.MaxHeader+1)}},
		"unsupported":      {agentmeta.AckHeader: []string{"not-supported"}},
		"old_protocol":     {agentmeta.AckHeader: []string{value}, remotedialer.ProtocolHeader: []string{"1"}},
		"future_protocol":  {agentmeta.AckHeader: []string{value}, remotedialer.ProtocolHeader: []string{"3"}},
		"wrong_protocol":   {agentmeta.AckHeader: []string{value}, remotedialer.ProtocolHeader: []string{"starter-tunnel/old"}},
	} {
		t.Run(name, func(t *testing.T) {
			server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if _, err := agentmeta.ReadHello(r.Header, hello.Info); err != nil {
					http.Error(w, "incompatible", 426)
					return
				}
				response := headers.Clone()
				if len(response.Values(remotedialer.ProtocolHeader)) == 0 {
					response.Set(remotedialer.ProtocolHeader, remotedialer.ProtocolVersion)
				}
				conn, err := (&websocket.Upgrader{}).Upgrade(w, r, response)
				if err != nil {
					return
				}
				defer conn.Close()
				for {
					if _, _, err = conn.ReadMessage(); err != nil {
						return
					}
				}
			}))
			defer server.Close()
			pool := x509.NewCertPool()
			pool.AddCert(server.Certificate())
			dialer := &websocket.Dialer{TLSClientConfig: server.Client().Transport.(*http.Transport).TLSClientConfig, HandshakeTimeout: time.Second}
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			connected := false
			err := connectTunnelWithHello(ctx, "wss"+strings.TrimPrefix(server.URL, "https"), nil, dialer, nil, func() { connected = true; cancel() }, &hello)
			if name == "valid" {
				if err != nil || !connected {
					t.Fatal("valid actual TLS ACK failed")
				}
			} else {
				if err == nil || connected || ctx.Err() != nil {
					t.Fatal("unconfirmed control started transport or timed out")
				}
			}
		})
	}
}
