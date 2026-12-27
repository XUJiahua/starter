package edge

import (
	"context"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
)

func metadataInfo() agentmeta.Info {
	return agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: "11111111-1111-4111-8111-111111111111", GOOS: "linux", GOARCH: runtime.GOARCH, Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
}

func TestRuntimeConfigDigestBindsEffectiveACL(t *testing.T) {
	dir := t.TempDir()
	cfg := Config{ControlURL: "https://control.example", CredentialFile: filepath.Join(dir, "credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/8", Host: "PRIVATE.EXAMPLE", Ports: []int{8080, 80, 80}}}}
	_, _, first, err := runtimeMetadata(cfg, metadataInfo())
	if err != nil {
		t.Fatal(err)
	}
	// Cosmetic reorder/canonical CIDR and credential path do not reapprove a
	// safety configuration; neither file is opened as credential input here.
	cfg.Rules = []Rule{{CIDR: "127.0.0.0/8", Host: "private.example", Ports: []int{80, 8080}}}
	cfg.CredentialFile = filepath.Join(dir, "new-private-path.json")
	_, _, same, err := runtimeMetadata(cfg, metadataInfo())
	if err != nil || same.ConfigHash != first.ConfigHash {
		t.Fatal("display/path change altered safety configuration")
	}
	cfg.Rules[0].Ports = []int{8080}
	_, _, different, err := runtimeMetadata(cfg, metadataInfo())
	if err != nil || different.ConfigHash == first.ConfigHash {
		t.Fatal("changed ACL retained config digest")
	}
}

func TestActualTLSHandshakeRequiresCompatibleUniqueAckBeforeTransport(t *testing.T) {
	hello := agentmeta.Hello{Info: metadataInfo(), ConfigHash: strings.Repeat("c", 64)}
	a := agentmeta.Ack{Hello: hello, Nonce: "33333333-3333-4333-8333-333333333333"}
	value, _ := a.HeaderValue()
	id := "11111111-1111-4111-8111-111111111111"
	scope, _ := agentmeta.ScopeValue(a.Nonce, id, 2, 3, nil)
	stale, _ := agentmeta.ScopeValue(id, id, 2, 3, nil)
	makeWrongAck := func(change func(*agentmeta.Ack)) http.Header {
		bad := a
		change(&bad)
		raw, _ := json.Marshal(bad)
		return http.Header{agentmeta.AckHeader: []string{base64.RawURLEncoding.EncodeToString(raw)}}
	}
	for name, headers := range map[string]http.Header{
		"valid":            {agentmeta.AckHeader: []string{value}, agentmeta.ScopeHeader: []string{scope}},
		"missing_scope":    {agentmeta.AckHeader: []string{value}},
		"duplicate_scope":  {agentmeta.AckHeader: []string{value}, agentmeta.ScopeHeader: []string{scope, scope}},
		"stale_scope":      {agentmeta.AckHeader: []string{value}, agentmeta.ScopeHeader: []string{stale}},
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
			if !strings.Contains(name, "scope") {
				headers.Set(agentmeta.ScopeHeader, scope)
			}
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
			err := connectTunnelWithHello(ctx, "wss"+strings.TrimPrefix(server.URL, "https"), nil, dialer, nil, func() { connected = true; cancel() }, &handshake{hello, id, 2})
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
