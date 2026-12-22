package runtime

import (
	"context"
	"errors"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityhttp"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/oidcclient"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"net/http"
)

type gatewayAuthentication struct{ auth *identityhttp.Auth }

func newGatewayAuthentication(auth *identityhttp.Auth) *gatewayAuthentication {
	return &gatewayAuthentication{auth: auth}
}
func (a *gatewayAuthentication) authenticate(ctx context.Context, kind, hash string) (context.Context, identitystore.Session, error) {
	switch kind {
	case "local":
		return a.auth.Local.AuthenticateReference(ctx, hash)
	case "oidc":
		return a.auth.External.AuthenticateReference(ctx, hash)
	default:
		return ctx, identitystore.Session{}, identity.ErrUnauthenticated
	}
}
func (a *gatewayAuthentication) Capture(ctx context.Context, _ *http.Request) (tunnel.SessionReference, error) {
	p, e := identity.FromContext(ctx)
	if e != nil {
		return tunnel.SessionReference{}, e
	}
	proof := identity.Authentication(ctx)
	verified, row, e := a.authenticate(ctx, proof.Kind, proof.SessionHash)
	if e != nil {
		return tunnel.SessionReference{}, &gatewayVerificationFailure{cause: e}
	}
	actual, e := identity.FromContext(verified)
	if e != nil || actual.Subject != p.Subject {
		return tunnel.SessionReference{}, identity.ErrUnauthenticated
	}
	return tunnel.SessionReference{Kind: row.Kind, Reference: row.TokenHash, ExpiresAt: row.AbsoluteExpiresAt}, nil
}
func (a *gatewayAuthentication) Verify(ctx context.Context, ref tunnel.SessionReference) (identity.Principal, error) {
	if ref.Cipher != "" {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	verified, row, e := a.authenticate(ctx, ref.Kind, ref.Reference)
	if e != nil {
		return identity.Principal{}, &gatewayVerificationFailure{cause: e}
	}
	if !ref.ExpiresAt.Equal(row.AbsoluteExpiresAt) {
		return identity.Principal{}, identity.ErrUnauthenticated
	}
	return identity.FromContext(verified)
}

type gatewayVerificationFailure struct{ cause error }

func (e *gatewayVerificationFailure) Error() string {
	return "gateway control identity validation failed"
}
func (e *gatewayVerificationFailure) Unwrap() error { return e.cause }

// Match the canonical human HTTP boundary's two unauthenticated sentinels while
// keeping the original SDK error and its entire chain available to Is/As.
func (e *gatewayVerificationFailure) Is(target error) bool {
	return target == identity.ErrUnauthenticated && errors.Is(e.cause, oidcclient.ErrUnauthenticated)
}
func (e *gatewayVerificationFailure) GatewayFailureClass() string {
	if errors.Is(e, identity.ErrUnauthenticated) {
		return "control_identity_invalid"
	}
	return "control_identity_unavailable"
}
