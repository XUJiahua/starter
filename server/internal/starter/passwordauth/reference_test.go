package passwordauth

import (
	"context"
	"errors"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"strings"
	"testing"
)

func TestTrustedReferenceUsesCanonicalLocalChecks(t *testing.T) {
	db, s, a := setup(t)
	ctx := context.Background()
	first, e := s.Login(ctx, "firstadmin", temporary)
	if e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.AuthenticateReference(ctx, Hash(first.Token)); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("restricted reference accepted")
	}
	restricted, _, e := s.Authenticate(ctx, first.Token, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = s.ChangePassword(restricted, temporary, changed); e != nil {
		t.Fatal(e)
	}
	formal, e := s.Login(ctx, "firstadmin", changed)
	if e != nil {
		t.Fatal(e)
	}
	verified, row, e := s.AuthenticateReference(ctx, Hash(formal.Token))
	if e != nil {
		t.Fatal(e)
	}
	p, _ := identity.FromContext(verified)
	if p.Subject != identity.GVA(a.ID).Subject || row.Kind != "local" {
		t.Fatal("reference identity/kind mismatch")
	}
	if _, _, e = s.Authenticate(ctx, Hash(formal.Token), false); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("hash accepted as HTTP credential")
	}
	for _, bad := range []string{"", formal.Token, strings.Repeat("A", 64)} {
		if _, _, e = s.AuthenticateReference(ctx, bad); !errors.Is(e, identity.ErrUnauthenticated) {
			t.Fatal("invalid reference accepted")
		}
	}
	if e = db.Model(&identitystore.Account{}).Where("id=?", a.ID).Update("enabled", false).Error; e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.AuthenticateReference(ctx, Hash(formal.Token)); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("account disable bypass")
	}
	if e = db.Model(&identitystore.Account{}).Where("id=?", a.ID).Update("enabled", true).Error; e != nil {
		t.Fatal(e)
	}
	if e = s.Logout(ctx, formal.Token); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.AuthenticateReference(ctx, Hash(formal.Token)); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("logout bypass")
	}
}
