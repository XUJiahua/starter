package access_test

import (
	"context"
	"errors"
	. "github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"testing"
)

type fixture struct {
	db                         *gorm.DB
	admin, other, businessRole string
}

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func setup(t *testing.T) *fixture {
	t.Helper()
	db := testutil.Open(t)
	ctx := context.Background()
	must(t, migrate.Install(ctx, db))
	subject := "gva:" + uuid.NewString()
	must(t, testfixture.Account(ctx, db, subject))
	seed, e := testfixture.Bootstrap(ctx, db, CoreCatalog(), "alpha", []testfixture.MemberInput{{Subject: subject, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{subject})
	must(t, e)
	return &fixture{db: db, admin: seed.AdminSubject, other: subject, businessRole: seed.DataRole}
}
func TestLivePerKeyUnionAndIntersection(t *testing.T) {
	f := setup(t)
	ctx := testfixture.Actor(f.other)
	guard := NewGuard(f.db, CRUDSpec("projects"))
	decision, e := guard.AuthorizeAll(ctx, "alpha", []string{"projects.read", "projects.update"})
	must(t, e)
	if decision.Range() != "own" {
		t.Fatal("scope", decision.Range())
	}
	must(t, f.db.Model(&identitystore.Permission{}).Where("role_id=? AND permission_key='projects.update'", f.businessRole).Update("data_range", "tenant").Error)
	decision, e = guard.AuthorizeAll(ctx, "alpha", []string{"projects.read", "projects.update"})
	must(t, e)
	if decision.Range() != "own" {
		t.Fatal("read dependency did not constrain mutation")
	}
	must(t, f.db.Where("role_id=? AND permission_key='projects.read'", f.businessRole).Delete(&identitystore.Permission{}).Error)
	if _, e = guard.AuthorizeAll(ctx, "alpha", []string{"projects.read", "projects.update"}); !errors.Is(e, ErrForbidden) {
		t.Fatal("missing read dependency accepted", e)
	}
	if _, e = guard.AuthorizeAll(ctx, "beta", []string{"projects.update"}); !errors.Is(e, ErrForbidden) {
		t.Fatal("cross-tenant grant", e)
	}
	if _, e = guard.AuthorizeAll(context.Background(), "alpha", []string{"projects.read"}); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal(e)
	}
	if _, e = guard.AuthorizeAll(ctx, "alpha", []string{"customers.read"}); !errors.Is(e, ErrInvalid) {
		t.Fatal("unknown module key", e)
	}
	must(t, f.db.Model(&identitystore.Account{}).Where("id=?", f.other[4:]).Update("enabled", false).Error)
	if _, e = guard.AuthorizeAll(ctx, "alpha", []string{"projects.update"}); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("disabled account", e)
	}
}
