//go:build oidcisolation

package providers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
)

func fixedFixture(t *testing.T) (*isolatedRealm, identitystore.Provider, oidcclient.Connection) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	c := oidcclient.Connection{Issuer: isolatedIssuer, ClientID: isolatedClient, ClientSecret: rand.Text()}
	c.Defaults()
	a := &isolatedRealm{secret: sha256.Sum256([]byte(c.ClientSecret)), lifetime: ctx, cancel: cancel, transport: &http.Transport{}, generation: rand.Text()}
	t.Cleanup(a.close)
	m := oidcclient.Metadata{Issuer: isolatedIssuer, AuthorizationEndpoint: protocol + "auth", JWKSURI: protocol + "certs", TokenEndpoint: protocol + "token", IntrospectionEndpoint: protocol + "token/introspect"}
	row := identitystore.Provider{ID: isolatedProvider, Enabled: true, SessionCheckMode: "introspection", Version: 1, AuthRevision: 1, DiscoveryJSON: jsonString(m), IntrospectionEndpoint: &m.IntrospectionEndpoint}
	return a, row, c
}

func TestIsolatedMetadataRoles(t *testing.T) {
	before := oidcclient.Metadata{Issuer: isolatedIssuer, AuthorizationEndpoint: protocol + "auth", JWKSURI: protocol + "certs", TokenEndpoint: protocol + "token", IntrospectionEndpoint: protocol + "token/introspect"}
	if !validIsolatedMetadata(before) {
		t.Fatal("fixed metadata rejected")
	}
	for _, mutate := range []func(*oidcclient.Metadata){
		func(m *oidcclient.Metadata) { m.Issuer += "/other" },
		func(m *oidcclient.Metadata) { m.AuthorizationEndpoint = m.TokenEndpoint },
		func(m *oidcclient.Metadata) { m.JWKSURI += "?other" },
		func(m *oidcclient.Metadata) { m.TokenEndpoint = m.IntrospectionEndpoint },
		func(m *oidcclient.Metadata) { m.IntrospectionEndpoint = "" },
	} {
		m := before
		mutate(&m)
		if validIsolatedMetadata(m) {
			t.Fatal("unexpected metadata accepted")
		}
	}
}

func TestIsolatedVersionRetiresGrant(t *testing.T) {
	for _, field := range []string{"version", "authRevision"} {
		t.Run(field, func(t *testing.T) {
			a, p, c := fixedFixture(t)
			runtime := func() error { _, err := a.runtime(t.Context(), p, c, isolatedCallback); return err }
			if runtime() == nil {
				t.Fatal("previous approval inherited")
			}
			a.saved(p)
			must(t, runtime())
			wrong := c
			wrong.ClientSecret = rand.Text()
			if a.permits(p.ID, wrong) || a.permits("other", c) {
				t.Fatal("foreign binding")
			}
			changed := p
			if field == "version" {
				changed.Version++
			} else {
				changed.AuthRevision++
			}
			if _, err := a.runtime(t.Context(), changed, c, isolatedCallback); err == nil {
				t.Fatal("revision accepted")
			}
			a.saved(p)
			if runtime() == nil || a.receiptPolicy() != "" {
				t.Fatal("closed approval revived")
			}
		})
	}
}

func TestIsolatedCancelDuringHandshake(t *testing.T) {
	a, _, _ := fixedFixture(t)
	started := make(chan struct{})
	client, server := net.Pipe()
	defer server.Close()
	a.transport.DialContext = func(context.Context, string, string) (net.Conn, error) { close(started); return client, nil }
	r, err := http.NewRequestWithContext(t.Context(), http.MethodGet, protocol+"certs", nil)
	must(t, err)
	done := make(chan error, 1)
	go func() { _, err := a.RoundTrip(r); done <- err }()
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("dial missing")
	}
	if _, err := a.RoundTrip(r.Clone(t.Context())); !errors.Is(err, oidchttp.ErrTarget) {
		t.Fatal("slot reused")
	}
	a.close()
	if err := <-done; !errors.Is(err, oidchttp.ErrTarget) {
		t.Fatal("late response")
	}
	if _, err := a.RoundTrip(r.Clone(t.Context())); !errors.Is(err, oidchttp.ErrTarget) {
		t.Fatal("slot reopened")
	}
}
