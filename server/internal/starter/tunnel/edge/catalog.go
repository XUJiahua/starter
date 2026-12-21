package edge

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

var ErrCatalogRead = errors.New("current control catalogue unavailable; inspect service status")
var ErrCatalogNotConfigured = errors.New("upgrade_catalog_not_configured")

type catalogReadFailure struct{ cause error }

func (e *catalogReadFailure) Error() string        { return ErrCatalogRead.Error() }
func (e *catalogReadFailure) Unwrap() error        { return e.cause }
func (e *catalogReadFailure) Is(target error) bool { return target == ErrCatalogRead }

// CatalogObservation is an independent, read-only snapshot for this operation.
// Callers must fetch again for every later privileged operation. It never owns
// binaries or grants admission and is not accepted by LoadCatalog.
type CatalogObservation struct{ value agentartifact.CatalogResponse }

func (o *CatalogObservation) AgentID() string   { return o.value.AgentID }
func (o *CatalogObservation) Generation() int64 { return o.value.Generation }
func (o *CatalogObservation) Revision() int64   { return o.value.CatalogRevision }
func (o *CatalogObservation) Digest() string    { return o.value.CatalogDigest }
func (o *CatalogObservation) Descriptors() []agentartifact.Descriptor {
	return append([]agentartifact.Descriptor(nil), o.value.Bundles...)
}

// ReadCatalog makes exactly one fresh request with the current security set and
// credential. No redirects, proxy, retry, supplementary probe or session renewal.
func ReadCatalog(ctx context.Context, cfg Config) (*CatalogObservation, error) {
	if ctx == nil || cfg.CAFile == "" {
		return nil, ErrAgentConfig
	}
	u, _, err := cfg.validate()
	if err != nil {
		return nil, err
	}
	pool, err := roots(cfg.CAFile)
	if err != nil {
		return nil, err
	}
	raw, err := privateRead(cfg.CredentialFile, 4096)
	if err != nil {
		return nil, err
	}
	var credential Credential
	if httpinput.Decode(raw, &credential) != nil || !agentmeta.CanonicalUUID(credential.AgentID) || credential.Generation < 1 || !validOpaque(credential.Secret) {
		return nil, ErrAgentConfig
	}
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	u.Path = "/api/starter/tunnel/agent/catalog"
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, ErrAgentConfig
	}
	req.Header.Set("Authorization", "Bearer "+credential.Secret)
	req.Header.Set("Cache-Control", "no-store")
	transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return readCatalogHTTP(ctx, client, req, credential)
}

// The public entry constructs the fixed trusted transport. Keep completion,
// protocol validation and decoding in one private request-context boundary.
func readCatalogHTTP(ctx context.Context, client *http.Client, req *http.Request, credential Credential) (observation *CatalogObservation, result error) {
	// A response can win net/http's completion race with cancellation. Normalize
	// at the public operation boundary, including after protocol validation and
	// Body.Close, preserving the original private cause and the fixed message.
	defer func() {
		if cause := ctx.Err(); cause != nil {
			observation = nil
			result = &catalogReadFailure{errors.Join(result, cause)}
		}
	}()
	response, err := client.Do(req)
	if err != nil {
		return nil, &catalogReadFailure{err}
	}
	defer response.Body.Close()
	if response.StatusCode == http.StatusConflict && response.Header.Get("X-Starter-Tunnel-Error") == "upgrade_catalog_not_configured" {
		return nil, ErrCatalogNotConfigured
	}
	if response.StatusCode != http.StatusOK || response.Header.Get("Cache-Control") != "no-store" || response.Header.Get("Content-Type") != "application/json" {
		return nil, ErrCatalogRead
	}
	raw, err := io.ReadAll(io.LimitReader(response.Body, agentartifact.CatalogResponseLimit+1))
	if err != nil {
		return nil, &catalogReadFailure{err}
	}
	value, err := agentartifact.DecodeCatalogResponse(raw, credential.AgentID, credential.Generation)
	if err != nil {
		return nil, ErrCatalogRead
	}
	return &CatalogObservation{value: value}, nil
}
