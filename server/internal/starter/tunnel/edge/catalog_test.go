package edge

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
)

func catalogClientFixture(t *testing.T, handler http.HandlerFunc) (Config, Credential) {
	t.Helper()
	server := httptest.NewUnstartedServer(handler)
	server.Config.ErrorLog = log.New(io.Discard, "", 0)
	server.StartTLS()
	t.Cleanup(server.Close)
	dir := t.TempDir()
	if err := os.Chmod(dir, 0700); err != nil {
		t.Fatal("private directory preparation failed")
	}
	trustCertificates(t, server.Certificate())
	cfg := Config{AgentID: "33333333-3333-4333-8333-333333333333", ControlURL: server.URL, CredentialFile: filepath.Join(dir, "credential.json"), Rules: []Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{8080}}}}
	credential := Credential{Format: CredentialFormat, ControlOrigin: cfg.ControlURL, AgentID: "33333333-3333-4333-8333-333333333333", Generation: 4, Secret: strings.Repeat("A", 43)}
	raw, _ := json.Marshal(credential)
	if err := os.WriteFile(cfg.CredentialFile, raw, 0600); err != nil {
		t.Fatal("credential preparation failed")
	}
	return cfg, credential
}

func clientCatalogResponse(t *testing.T, c Credential) []byte {
	t.Helper()
	d := agentartifact.Descriptor{Format: "starter-edge-artifact/v1", Filename: "starteredge", Info: metadataInfo(), GoVersion: runtime.Version(), Size: 1, SHA256: strings.Repeat("c", 64)}
	m, _ := json.Marshal(struct {
		Format  string                     `json:"format"`
		Bundles []agentartifact.Descriptor `json:"bundles"`
	}{"starter-edge-catalog/v1", []agentartifact.Descriptor{d}})
	digest, err := agentartifact.InspectCatalogManifest(m)
	if err != nil {
		t.Fatal("metadata fixture invalid")
	}
	raw, err := agentartifact.EncodeCatalogResponse(agentartifact.CatalogResponse{Format: "starter-edge-catalog-response/v1", AgentID: c.AgentID, Generation: c.Generation, CatalogRevision: 2, CatalogDigest: digest, Bundles: []agentartifact.Descriptor{d}})
	if err != nil {
		t.Fatal("response fixture invalid")
	}
	return raw
}

func TestReadCatalogFreshSingleTLSRequestAndReadOnlyBinding(t *testing.T) {
	var calls atomic.Int32
	var raw []byte
	cfg, c := catalogClientFixture(t, func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Method != "GET" || r.URL.Path != "/api/starter/tunnel/agent/catalog" || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "Bearer "+strings.Repeat("A", 43) || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || r.Header.Get("X-Token") != "" || r.Header.Get("Cache-Control") != "no-store" {
			t.Error("request boundary changed")
		}
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(raw)
	})
	raw = clientCatalogResponse(t, c)
	t.Setenv("HTTPS_PROXY", "http://127.0.0.1:1")
	t.Setenv("HTTP_PROXY", "http://127.0.0.1:1")
	t.Setenv("NO_PROXY", "")
	before, _ := os.ReadFile(cfg.CredentialFile)
	first, err := ReadCatalog(context.Background(), cfg)
	if err != nil || first.AgentID() != c.AgentID || first.Generation() != c.Generation || first.Revision() != 2 || len(first.Descriptors()) != 1 {
		t.Fatal("exact TLS binding rejected")
	}
	projection := first.Descriptors()
	projection[0].Info.SourceHash = strings.Repeat("e", 64)
	if first.Descriptors()[0].Info.SourceHash != metadataInfo().SourceHash {
		t.Fatal("read-only scope mutated by caller projection")
	}
	second, err := ReadCatalog(context.Background(), cfg)
	if err != nil || second == first || second.Digest() != first.Digest() || calls.Load() != 2 {
		t.Fatal("response reused or extra probes sent")
	}
	after, _ := os.ReadFile(cfg.CredentialFile)
	if string(before) != string(after) {
		t.Fatal("read changed credential")
	}
}

func TestReadCatalogRejectsUntrustedControlWithoutRequest(t *testing.T) {
	var calls atomic.Int32
	cfg, _ := catalogClientFixture(t, func(w http.ResponseWriter, r *http.Request) { calls.Add(1) })
	trustCertificates(t)
	if _, err := ReadCatalog(context.Background(), cfg); !errors.Is(err, ErrCatalogRead) || calls.Load() != 0 {
		t.Fatal("untrusted control certificate accepted")
	}
}

func TestReadCatalogRejectsRedirectMalformedIdentityAndMissingNoStoreWithoutRetry(t *testing.T) {
	for _, kind := range []string{"redirect", "wrong agent", "wrong generation", "unknown", "oversize", "missing no-store", "not configured", "status", "truncated"} {
		t.Run(kind, func(t *testing.T) {
			var calls atomic.Int32
			var raw []byte
			cfg, c := catalogClientFixture(t, func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				w.Header().Set("Cache-Control", "no-store")
				w.Header().Set("Content-Type", "application/json")
				switch kind {
				case "redirect":
					w.Header().Set("Location", "/must-not-follow")
					w.WriteHeader(302)
					return
				case "not configured":
					w.Header().Set("X-Starter-Tunnel-Error", "upgrade_catalog_not_configured")
					w.WriteHeader(409)
					return
				case "status":
					w.WriteHeader(403)
					return
				case "missing no-store":
					w.Header().Del("Cache-Control")
				case "truncated":
					w.Header().Set("Content-Length", "8192")
				}
				_, _ = w.Write(raw)
			})
			raw = clientCatalogResponse(t, c)
			switch kind {
			case "wrong agent":
				raw = []byte(strings.Replace(string(raw), c.AgentID, "44444444-4444-4444-8444-444444444444", 1))
			case "wrong generation":
				raw = []byte(strings.Replace(string(raw), `"generation":4`, `"generation":5`, 1))
			case "unknown":
				raw = append(append([]byte(nil), raw[:len(raw)-1]...), []byte(`,"token":"private-marker"}`)...)
			case "oversize":
				raw = []byte(strings.Repeat("x", 8193))
			}
			_, err := ReadCatalog(context.Background(), cfg)
			if kind == "not configured" {
				if !errors.Is(err, ErrCatalogNotConfigured) {
					t.Fatal("zero catalog classification lost")
				}
			} else if !errors.Is(err, ErrCatalogRead) {
				t.Fatal("invalid response accepted")
			}
			if kind == "truncated" && (!errors.Is(err, io.ErrUnexpectedEOF) || err.Error() != ErrCatalogRead.Error()) {
				t.Fatal("underlying body failure lost or leaked")
			}
			if calls.Load() != 1 {
				t.Fatal("read retried or followed redirect")
			}
		})
	}
}

func TestReadCatalogCancellationDeadlineAndTLSFailureRetainCauseWithoutDetails(t *testing.T) {
	for _, kind := range []string{"cancel", "deadline", "tls", "hostname"} {
		t.Run(kind, func(t *testing.T) {
			arrived := make(chan struct{})
			done := make(chan struct{})
			cfg, stored := catalogClientFixture(t, func(w http.ResponseWriter, r *http.Request) { close(arrived); <-r.Context().Done(); close(done) })
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			if kind == "hostname" {
				cfg.ControlURL = strings.Replace(cfg.ControlURL, "127.0.0.1", "localhost", 1)
				if _, err := ReadCatalog(ctx, cfg); !errors.Is(err, ErrAgentConfig) {
					t.Fatal("changed origin accepted")
				}
				stored.ControlOrigin = cfg.ControlURL
				b, _ := json.Marshal(stored)
				if os.WriteFile(cfg.CredentialFile, b, 0600) != nil {
					t.Fatal("could not prepare mismatched hostname fixture")
				}
				_, err := ReadCatalog(ctx, cfg)
				var hostname x509.HostnameError
				if !errors.Is(err, ErrCatalogRead) || !errors.As(err, &hostname) || err.Error() != ErrCatalogRead.Error() {
					t.Fatal("TLS SNI verification weakened or underlying error lost")
				}
				return
			}

			if kind == "tls" {
				trustCertificates(t)
				if _, err := ReadCatalog(ctx, cfg); !errors.Is(err, ErrCatalogRead) {
					t.Fatal("untrusted control certificate accepted")
				}
				return
			}
			result := make(chan error, 1)
			start := time.Now()
			go func() { _, err := ReadCatalog(ctx, cfg); result <- err }()
			select {
			case <-arrived:
			case <-time.After(time.Second):
				t.Fatal("single TLS request did not arrive")
			}
			if kind == "cancel" {
				cancel()
			}
			select {
			case err := <-result:
				want := context.Canceled
				if kind == "deadline" {
					want = context.DeadlineExceeded
				}
				readSentinel := errors.Is(err, ErrCatalogRead)
				cancel := errors.Is(err, context.Canceled)
				deadline := errors.Is(err, context.DeadlineExceeded)
				fixedMessage := err != nil && err.Error() == ErrCatalogRead.Error()
				if !readSentinel || !errors.Is(err, want) || !fixedMessage {
					t.Fatalf("original cancellation lost or raw error leaked: readSentinel=%v cancel=%v deadline=%v fixedMessage=%v", readSentinel, cancel, deadline, fixedMessage)
				}
			case <-time.After(3 * time.Second):
				t.Fatal("catalog read exceeded original two-second bound")
			}
			if kind == "deadline" && time.Since(start) > 3*time.Second {
				t.Fatal("deadline bound changed")
			}
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Fatal("owned request did not cancel/join")
			}
		})
	}
}

type cancelAfterCatalogResponse struct {
	transport http.RoundTripper
	cancel    context.CancelFunc
}

func (t cancelAfterCatalogResponse) RoundTrip(r *http.Request) (*http.Response, error) {
	response, err := t.transport.RoundTrip(r)
	if err == nil {
		t.cancel()
	}
	return response, err
}

func TestCatalogHTTPCompletionRetainsCancellationBeforeValidation(t *testing.T) {
	for _, valid := range []bool{false, true} {
		name := "empty-protocol-response"
		if valid {
			name = "valid-protocol-response"
		}
		t.Run(name, func(t *testing.T) {
			var body []byte
			cfg, credential := catalogClientFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if valid {
					w.Header().Set("Cache-Control", "no-store")
					w.Header().Set("Content-Type", "application/json")
					_, _ = w.Write(body)
				} else {
					w.WriteHeader(http.StatusOK)
				}
			})
			if valid {
				body = clientCatalogResponse(t, credential)
			}
			roots := testRootCAs
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, DisableKeepAlives: true}
			defer transport.CloseIdleConnections()
			client := &http.Client{Transport: cancelAfterCatalogResponse{transport, cancel}, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, cfg.ControlURL+"/api/starter/tunnel/agent/catalog", nil)
			if err != nil {
				t.Fatal("owned fixture request unavailable")
			}
			req.Header.Set("Authorization", "Bearer "+credential.Secret)
			observation, err := readCatalogHTTP(ctx, client, req, credential)
			if observation != nil || !errors.Is(err, ErrCatalogRead) || !errors.Is(err, context.Canceled) || err.Error() != ErrCatalogRead.Error() {
				t.Fatal("HTTP completion before cancellation dropped the cause or returned usable observation")
			}
		})
	}
}
