package runtime

import (
	"context"
	"errors"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityhttp"
	"github.com/XUJiahua/starter/server/internal/starter/oidcclient"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestGatewayOpaqueAdapterRechecksCanonicalLocalSession(t *testing.T) {
	f := newAdminFixture(t, false)
	local := passwordauth.New(f.db, true)
	a := newGatewayAuthentication(identityhttp.NewAuth(identityhttp.AuthOptions{Local: local}))
	ctx, _, e := local.Authenticate(context.Background(), f.token, false)
	mustAdmin(t, e)
	ref, e := a.Capture(ctx, httptest.NewRequest("POST", "https://control.test/launch", nil))
	mustAdmin(t, e)
	if ref.Kind != "local" || ref.Cipher != "" || ref.Reference == f.token {
		t.Fatal("reference leaked token or retained JWT semantics")
	}
	p, e := a.Verify(context.Background(), ref)
	mustAdmin(t, e)
	if p.Subject != f.subject {
		t.Fatal("wrong principal")
	}
	altered := ref
	altered.Reference = strings.Repeat("0", 64)
	if _, e = a.Verify(context.Background(), altered); e == nil {
		t.Fatal("forged hash accepted")
	}
	altered = ref
	altered.Kind = "jwt"
	if _, e = a.Verify(context.Background(), altered); e == nil {
		t.Fatal("retired JWT accepted")
	}
	forged := identity.WithPrincipal(ctx, identity.Principal{Subject: "gva:other"})
	if _, e = a.Capture(forged, httptest.NewRequest("POST", "https://control.test", nil)); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("principal mismatch accepted")
	}
	mustAdmin(t, local.Logout(context.Background(), f.token))
	if _, e = a.Verify(context.Background(), ref); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("logout did not revoke captured reference")
	}
}

func TestGatewayCanonicalProviderRejectionKeepsErrorChain(t *testing.T) {
	failure := &gatewayVerificationFailure{cause: oidcclient.ErrUnauthenticated}
	if !errors.Is(failure, identity.ErrUnauthenticated) || !errors.Is(failure, oidcclient.ErrUnauthenticated) || errors.Unwrap(failure) != oidcclient.ErrUnauthenticated || failure.GatewayFailureClass() != "control_identity_invalid" {
		t.Fatal("canonical provider rejection lost HTTP classification or source")
	}
	unavailable := &gatewayVerificationFailure{cause: context.DeadlineExceeded}
	if errors.Is(unavailable, identity.ErrUnauthenticated) || !errors.Is(unavailable, context.DeadlineExceeded) || unavailable.GatewayFailureClass() != "control_identity_unavailable" {
		t.Fatal("unknown provider failure was guessed to be invalid identity")
	}
}
