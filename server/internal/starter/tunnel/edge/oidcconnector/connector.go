// Package oidcconnector provides an in-process, read-only Agent preflight.
// There is no interactive profile, inbound listener or credential forwarding.
package oidcconnector

import (
	"context"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"regexp"
	"slices"
	"sync"
	"time"

	core "github.com/coreos/go-oidc/v3/oidc"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	jose "github.com/go-jose/go-jose/v4"
)

var (
	ErrDenied      = errors.New("realm check denied")
	ErrUnavailable = errors.New("realm check unavailable")
	label          = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)
)

type Binding struct{ Caller, Deployment, ClientID string }

// Config is supplied only by the trusted deployment. KeyHash is SHA-256 of a
// separate random capability, never an OAuth client secret or a user token.
type Config struct {
	Enabled bool
	Binding Binding
	KeyHash [32]byte
	Issuer  string
	Address netip.Addr
	CA      []byte
}

type Connector struct {
	binding Binding
	hash    [32]byte
	issuer  string
	client  *http.Client
	mu      sync.Mutex
	closed  bool
	cancel  context.CancelFunc
	pending sync.WaitGroup
}

func New(c Config, policy oidchttp.Policy) (*Connector, error) {
	b := c.Binding
	if !c.Enabled || !label.MatchString(b.Caller) || !label.MatchString(b.Deployment) || !label.MatchString(b.ClientID) ||
		c.KeyHash == [32]byte{} || c.KeyHash == sha256.Sum256(make([]byte, 32)) {
		return nil, ErrDenied
	}
	tr, err := policy.RealmTransport(c.Issuer, c.Address, c.CA)
	if err != nil {
		return nil, ErrDenied
	}
	client := &http.Client{Transport: tr, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return &Connector{binding: b, hash: c.KeyHash, issuer: c.Issuer, client: client}, nil
}

// Check admits one operation at a time without queuing or retry.
func (c *Connector) Check(ctx context.Context, b Binding, key [32]byte) error {
	hash := sha256.Sum256(key[:])
	if b != c.binding || subtle.ConstantTimeCompare(hash[:], c.hash[:]) != 1 {
		return ErrDenied
	}
	c.mu.Lock()
	if c.closed || c.cancel != nil || ctx.Err() != nil {
		c.mu.Unlock()
		return ErrUnavailable
	}
	// Propagate cancellation, not caller-supplied HTTP trace hooks or SDK options.
	run, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	stop := context.AfterFunc(ctx, cancel)
	c.cancel = cancel
	c.pending.Add(1)
	c.mu.Unlock()
	defer c.pending.Done()
	defer cancel()
	defer stop()
	ok := c.readRealm(run)
	c.mu.Lock()
	defer c.mu.Unlock()
	c.cancel = nil
	if c.closed || ctx.Err() != nil || run.Err() != nil || !ok {
		return ErrUnavailable
	}
	return nil
}

// Close permanently stops admission and joins the active check, if any.
func (c *Connector) Close() {
	c.mu.Lock()
	c.closed = true
	if c.cancel != nil {
		c.cancel()
	}
	c.mu.Unlock()
	c.pending.Wait()
}

func (c *Connector) readRealm(ctx context.Context) bool {
	provider, err := core.NewProvider(core.ClientContext(ctx, c.client), c.issuer)
	if err != nil {
		return false
	}
	var m oidcclient.Metadata
	base := c.issuer + "/protocol/openid-connect/"
	if provider.Claims(&m) != nil || m.Issuer != c.issuer ||
		m.AuthorizationEndpoint != base+"auth" || m.TokenEndpoint != base+"token" ||
		m.IntrospectionEndpoint != base+"token/introspect" || m.JWKSURI != base+"certs" ||
		!slices.Contains(m.SigningAlgs, "RS256") {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.JWKSURI, nil)
	if err != nil {
		return false
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	data, err := io.ReadAll(resp.Body)
	var keys jose.JSONWebKeySet
	if err != nil || json.Unmarshal(data, &keys) != nil {
		return false
	}
	usable := false
	for _, key := range keys.Keys {
		if !key.Valid() || !key.IsPublic() {
			return false
		}
		if pub, ok := key.Key.(*rsa.PublicKey); ok && pub.N.BitLen() >= 2048 && (key.Use == "" || key.Use == "sig") && (key.Algorithm == "" || key.Algorithm == "RS256") {
			usable = true
		}
	}
	return usable
}
