//go:build linux && amd64

package tunnel

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
)

// A finite wire allowance models the observed slow-path download boundary
// without sleeps or changing production timeouts. It wraps the actual handler.
type budgetDownloadWriter struct {
	http.ResponseWriter
	remaining int64
}

func (w *budgetDownloadWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > w.remaining {
		n, err := w.ResponseWriter.Write(p[:w.remaining])
		w.remaining -= int64(n)
		if err != nil {
			return n, err
		}
		return n, io.ErrShortWrite
	}
	n, err := w.ResponseWriter.Write(p)
	w.remaining -= int64(n)
	return n, err
}

func TestAgentDownloadCompressedTransferFitsBoundedWireAndPreservesIdentity(t *testing.T) {
	bundle := ownedDownloadBundle(t)
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	m, err := NewModule(t.Context(), f.db, ModuleOptions{
		Build: bundle.Descriptor().Info, AgentBundle: bundle,
		ConsoleURL: f.s.options.ConsoleURL, ApplicationHosts: f.s.options.AllowedHosts,
		Capture: func(context.Context, *http.Request) (SessionReference, error) { return fixtureReference(), nil },
		Verify: func(context.Context, SessionReference) (identity.Principal, error) {
			return identity.FromContext(f.alice)
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Second)
		defer cancel()
		if err := m.Close(ctx); err != nil {
			t.Error("download did not join")
		}
	})
	descriptor := bundle.Descriptor()
	completed := make(chan error, 1)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		principal, _ := identity.FromContext(f.alice)
		r = r.WithContext(identity.WithPrincipal(r.Context(), principal))
		output := w
		if r.URL.Path == "/budget" {
			output = &budgetDownloadWriter{ResponseWriter: w, remaining: descriptor.Size / 2}
		}
		completed <- m.serveAgentArtifact(output, r, "alpha", agent.ID)
	}))
	server.Config.ConnContext = ConnectionContext
	server.Start()
	defer server.Close()
	transport := &http.Transport{DisableCompression: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	for _, tc := range []struct {
		name, path, accept, encoding string
		status                       int
	}{
		{"bounded-public-transfer", "/budget", "br, gzip", "gzip", 200},
		{"identity-client", "/download", "", "", 200},
		{"excluded", "/download", "gzip;q=0, *;q=1", "", 200},
		{"prefer-identity", "/download", "gzip;q=0.2, identity;q=0.8", "", 200},
		{"none-acceptable", "/download", "gzip;q=0, identity;q=0", "", 406},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req, _ := http.NewRequest(http.MethodGet, server.URL+tc.path, nil)
			if tc.accept != "" {
				req.Header.Set("Accept-Encoding", tc.accept)
			}
			response, err := client.Do(req)
			if err != nil {
				t.Fatal("actual download connection failed")
			}
			wire, readErr := io.ReadAll(response.Body)
			response.Body.Close()
			handlerErr := <-completed
			if readErr != nil || handlerErr != nil {
				t.Fatalf("download exceeded unchanged finite wire allowance: encoding=%q complete=%t handlerOK=%t", response.Header.Get("Content-Encoding"), readErr == nil, handlerErr == nil)
			}
			if response.StatusCode != tc.status || response.Header.Get("Content-Encoding") != tc.encoding || response.Header.Get("Vary") != "Accept-Encoding" {
				t.Fatal("download representation negotiation mismatch")
			}
			if tc.status != http.StatusOK {
				if len(wire) != 0 || response.Header.Get("X-Starter-Artifact-SHA256") != "" {
					t.Fatal("unacceptable encoding disclosed an artifact")
				}
				return
			}
			if response.Header.Get("Content-Length") != strconv.Itoa(len(wire)) || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("X-Starter-Artifact-SHA256") != descriptor.SHA256 {
				t.Fatal("representation length or approved identity/cache changed")
			}
			decoded := wire
			if tc.encoding == "gzip" {
				z, err := gzip.NewReader(bytes.NewReader(wire))
				if err != nil {
					t.Fatal(err)
				}
				decoded, err = io.ReadAll(z)
				z.Close()
				if err != nil {
					t.Fatal("compressed download did not decode completely")
				}
			}
			digest := sha256.Sum256(decoded)
			if int64(len(decoded)) != descriptor.Size || hex.EncodeToString(digest[:]) != descriptor.SHA256 {
				t.Fatal("decoded executable differs from approved binary")
			}
		})
	}
}
