package projects

import (
	"context"
	"errors"
	authz "github.com/XUJiahua/starter/server/internal/starter/access"
	starteraudit "github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func setup(t *testing.T) (*Service, *gorm.DB, context.Context, context.Context) {
	t.Helper()
	db := testutil.Open(t)
	if err := migrate.Install(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	alice := identity.GVA(uuid.NewString())
	bob := identity.GVA(uuid.NewString())
	for _, p := range []identity.Principal{alice, bob} {
		if err := testfixture.Account(context.Background(), db, p.Subject); err != nil {
			t.Fatal(err)
		}
	}
	for _, tenant := range []string{"alpha", "beta"} {
		_, err := testfixture.Bootstrap(context.Background(), db, authz.CoreCatalog(), tenant, []testfixture.MemberInput{{Subject: alice.Subject, Enabled: true, RoleRead: "own", RoleWrite: "own"}, {Subject: bob.Subject, Enabled: true, RoleRead: "own", RoleWrite: "own"}}, []string{alice.Subject, bob.Subject})
		if err != nil {
			t.Fatal(err)
		}
	}
	return New(db), db, identity.WithPrincipal(context.Background(), alice), identity.WithPrincipal(context.Background(), bob)
}
func mustProject(t *testing.T, s *Service, ctx context.Context, tenant string) Project {
	t.Helper()
	p, err := s.Create(ctx, tenant, "Project")
	if err != nil {
		t.Fatal(err)
	}
	return p
}
func wantError(t *testing.T, err, want error) {
	t.Helper()
	if !errors.Is(err, want) {
		t.Fatalf("got %v, want %v", err, want)
	}
}

func TestTenantAndOwnerIsolation(t *testing.T) {
	s, db, alice, bob := setup(t)
	own := mustProject(t, s, alice, "alpha")
	peer := mustProject(t, s, bob, "alpha")
	foreign := mustProject(t, s, alice, "beta")
	rows, err := s.List(alice, "alpha", 20, 0)
	if err != nil || len(rows) != 1 || rows[0].ID != own.ID {
		t.Fatalf("list: %+v %v", rows, err)
	}
	for _, hidden := range []Project{peer, foreign} {
		_, err = s.Get(alice, "alpha", hidden.ID)
		wantError(t, err, ErrNotFound)
		_, err = s.Update(alice, "alpha", hidden.ID, "stolen", 1)
		wantError(t, err, ErrNotFound)
		wantError(t, s.Delete(alice, "alpha", hidden.ID, 1), ErrNotFound)
	}
	_, err = s.Create(context.Background(), "alpha", "anonymous")
	wantError(t, err, identity.ErrUnauthenticated)
	_, err = s.List(alice, "unjoined", 20, 0)
	wantError(t, err, ErrForbidden)
	p, _ := identity.FromContext(alice)
	if err := testfixture.SetCRUD(alice, db, authz.CoreCatalog(), "alpha", p.Subject, "tenant", "none"); err != nil {
		t.Fatal(err)
	}
	rows, err = s.List(alice, "alpha", 20, 0)
	if err != nil || len(rows) != 2 {
		t.Fatalf("tenant scope: %v %v", rows, err)
	}
	_, err = s.Get(alice, "alpha", foreign.ID)
	wantError(t, err, ErrNotFound)
	_, err = s.Create(alice, "alpha", "readonly")
	wantError(t, err, ErrForbidden)
	_, err = s.Update(alice, "alpha", own.ID, "readonly", 1)
	wantError(t, err, ErrForbidden)
	wantError(t, s.Delete(alice, "alpha", own.ID, 1), ErrForbidden)
	// Missing the action permission is decided before any record lookup: a missing
	// or out-of-range ID gets the same 403, so the status never reveals existence.
	for _, id := range []string{uuid.NewString(), foreign.ID} {
		_, err = s.Update(alice, "alpha", id, "probe", 1)
		wantError(t, err, ErrForbidden)
	}
	// Revocation is read from the database on the next operation, not token roles.
	if err := db.Where("tenant_id = ? AND account_id = ?", "alpha", strings.TrimPrefix(p.Subject, "gva:")).Model(&identitystore.Member{}).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	_, err = s.Get(alice, "alpha", own.ID)
	wantError(t, err, ErrForbidden)
}

func TestCRUDVersionAndAtomicAudit(t *testing.T) {
	s, db, alice, _ := setup(t)
	p := mustProject(t, s, alice, "alpha")
	updated, err := s.Update(alice, "alpha", p.ID, " Revised ", 1)
	if err != nil || updated.Version != 2 || updated.Title != "Revised" {
		t.Fatalf("update: %+v %v", updated, err)
	}
	for _, value := range []Project{p, updated} {
		if value.CreatedAt.Nanosecond()%int(time.Microsecond) != 0 || value.UpdatedAt.Nanosecond()%int(time.Microsecond) != 0 {
			t.Fatalf("business timestamps must retain UTC microsecond precision across database drivers: %+v", value)
		}
	}
	_, err = s.Update(alice, "alpha", p.ID, "stale", 1)
	wantError(t, err, ErrConflict)
	wantError(t, s.Delete(alice, "alpha", p.ID, 1), ErrConflict)
	if err = s.Delete(alice, "alpha", p.ID, 2); err != nil {
		t.Fatal(err)
	}
	_, err = s.Get(alice, "alpha", p.ID)
	wantError(t, err, ErrNotFound)
	var count int64
	db.Model(&starteraudit.Event{}).Where("action LIKE ?", "project.%").Count(&count)
	if count != 3 {
		t.Fatalf("audit count %d", count)
	}
	// A failed audit write must roll back the corresponding business operation.
	p = mustProject(t, s, alice, "alpha")
	if err = db.Migrator().DropTable(&starteraudit.Event{}); err != nil {
		t.Fatal(err)
	}
	_, err = s.Update(alice, "alpha", p.ID, "must rollback", 1)
	if err == nil {
		t.Fatal("expected audit failure")
	}
	persisted, err := s.Get(alice, "alpha", p.ID)
	if err != nil || persisted.Version != 1 || persisted.Title != "Project" {
		t.Fatalf("rollback: %+v %v", persisted, err)
	}
	if err = s.Delete(alice, "alpha", p.ID, 1); err == nil {
		t.Fatal("delete must roll back")
	}
	_, err = s.Get(alice, "alpha", p.ID)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.Create(alice, "alpha", "must rollback")
	if err == nil {
		t.Fatal("create must roll back")
	}
	rows, err := s.List(alice, "alpha", 20, 0)
	if err != nil || len(rows) != 1 {
		t.Fatalf("rollback rows %v %v", rows, err)
	}
}

func TestValidationAndPagination(t *testing.T) {
	s, _, alice, _ := setup(t)
	_, err := s.Create(alice, "alpha", " ")
	wantError(t, err, ErrInvalid)
	_, err = s.List(alice, "alpha", 101, 0)
	wantError(t, err, ErrInvalid)
	_, err = s.List(alice, "alpha", 20, -1)
	wantError(t, err, ErrInvalid)
	for i := 0; i < 3; i++ {
		mustProject(t, s, alice, "alpha")
	}
	first, err := s.List(alice, "alpha", 1, 0)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.List(alice, "alpha", 1, 1)
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 1 || len(second) != 1 || first[0].ID == second[0].ID {
		t.Fatal("pagination repeated rows")
	}
}
