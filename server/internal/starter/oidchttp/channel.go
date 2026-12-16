package oidchttp

import (
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"io"
	"mime"
	"net/http"
	"net/netip"
	"regexp"
	"sync"
	"time"
)

// SDKBinding identifies one in-process SDK installation. A preflight grant
// does not authorize a backchannel.
type SDKBinding struct{ Caller, Deployment, ClientID string }

// SDKApproval is deployment-owned. KeyHash is the digest of a dedicated
// random 32-byte channel capability, independent of the client secret in
// the application vault. Only client_secret_basic is supported.
type SDKApproval struct {
	Enabled                bool
	Binding                SDKBinding
	KeyHash, SecretHash    [32]byte
	Issuer, Callback, Mode string
	Address                netip.Addr
	CA                     []byte
}

// Backchannel is handed only to the approved SDK during trusted assembly.
// Never expose it as a listener or share it across providers or deployments.
type Backchannel struct {
	wire    *sdkTransport
	mu      sync.Mutex
	closed  bool
	cancel  context.CancelFunc
	pending sync.WaitGroup
}

var sdkLabel = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

// OpenBackchannel is the sole constructor for authenticated Realm operations.
func (p Policy) OpenBackchannel(a SDKApproval, caller SDKBinding, key [32]byte) (*Backchannel, error) {
	h := sha256.Sum256(key[:])
	if !a.Enabled || caller != a.Binding || !sdkLabel.MatchString(caller.Caller) || !sdkLabel.MatchString(caller.Deployment) ||
		!sdkLabel.MatchString(caller.ClientID) || key == [32]byte{} || a.KeyHash == a.SecretHash || subtle.ConstantTimeCompare(a.KeyHash[:], h[:]) != 1 {
		return nil, ErrTarget
	}
	tr, err := p.sdkTransport(a)
	if err != nil {
		return nil, ErrTarget
	}
	return &Backchannel{wire: tr}, nil
}

func (b *Backchannel) RoundTrip(r *http.Request) (*http.Response, error) {
	b.mu.Lock()
	if b.closed || b.cancel != nil || b.wire == nil || r.Context().Err() != nil {
		b.mu.Unlock()
		if r.Body != nil {
			_ = r.Body.Close()
		}
		return nil, ErrTarget
	}
	// Do not propagate trace hooks or caller-supplied SDK options into TLS.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	b.cancel = cancel
	b.pending.Add(1)
	b.mu.Unlock()
	defer b.pending.Done()
	defer cancel()
	stop := context.AfterFunc(r.Context(), cancel)
	defer stop()
	data, err := b.read(ctx, r)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.cancel = nil
	if err != nil || b.closed || r.Context().Err() != nil || ctx.Err() != nil {
		return nil, ErrTarget
	}
	// Only a bounded JSON success reaches the SDK. No redirects, cookies,
	// challenge headers or raw upstream errors are passed through.
	return &http.Response{StatusCode: http.StatusOK, Status: "200 OK", Header: http.Header{"Content-Type": {"application/json"}}, ContentLength: int64(len(data)), Body: io.NopCloser(bytes.NewReader(data))}, nil
}

func (b *Backchannel) read(ctx context.Context, r *http.Request) ([]byte, error) {
	if r.Body != nil {
		closeBody := sync.OnceFunc(func() { _ = r.Body.Close() })
		unblock := context.AfterFunc(ctx, closeBody)
		defer unblock()
		defer closeBody()
	}
	resp, err := b.wire.roundTrip(r.WithContext(ctx))
	if err != nil {
		return nil, ErrTarget
	}
	defer resp.Body.Close()
	media, _, err := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	if err != nil || resp.StatusCode != http.StatusOK || len(resp.Header.Values("Content-Type")) != 1 ||
		(media != "application/json" && !(r.Method == http.MethodGet && media == "application/jwk-set+json")) {
		return nil, ErrResponse
	}
	return io.ReadAll(resp.Body)
}

// Close stops admission, cancels the request and waits for both bodies to close.
func (b *Backchannel) Close() {
	b.mu.Lock()
	b.closed = true
	if b.cancel != nil {
		b.cancel()
	}
	b.mu.Unlock()
	b.pending.Wait()
}
