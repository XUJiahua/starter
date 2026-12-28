package passwordauth

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"gorm.io/gorm"
)

const temporary = "disposable-password-123!"
const changed = "changed-disposable-password-456!"

func setup(t *testing.T) (*gorm.DB, *Service, identitystore.Account) {
	t.Helper()
	db := testutil.Open(t)
	if e := migrate.Install(context.Background(), db); e != nil {
		t.Fatal(e)
	}
	a, e := identityadmin.New(db, access.CoreCatalog(), "local", true).Init(context.Background(), identityadmin.AccountInput{Username: "firstadmin", DisplayName: "First", TemporaryPassword: temporary, Reason: "test fixture"})
	if e != nil {
		t.Fatal(e)
	}
	return db, New(db, true), a
}
func TestRestrictedPasswordSessionAndRotation(t *testing.T) {
	db, s, a := setup(t)
	ctx := context.Background()
	result, e := s.Login(ctx, "firstadmin", temporary)
	if e != nil {
		t.Fatal(e)
	}
	if result.NextAction != "changePassword" || len(result.Token) != 43 || result.AccountID != a.ID {
		t.Fatalf("restricted result %#v", result)
	}
	if _, _, e = s.Authenticate(ctx, result.Token, false); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("restricted token accepted business access", e)
	}
	restricted, _, e := s.Authenticate(ctx, result.Token, true)
	if e != nil {
		t.Fatal(e)
	}
	var row identitystore.Session
	if e = db.Where("token_hash=?", Hash(result.Token)).Take(&row).Error; e != nil {
		t.Fatal(e)
	}
	if row.TokenHash == result.Token || row.Kind != "password_change" || time.Until(row.ExpiresAt) > 5*time.Minute {
		t.Fatal("restricted storage or lifetime", row.Kind)
	}
	if e = s.ChangePassword(restricted, "wrong-password-123!", changed); !errors.Is(e, ErrInvalidCurrentPassword) {
		t.Fatal("wrong reauthentication accepted", e)
	}
	if e = s.ChangePassword(restricted, temporary, temporary); !errors.Is(e, ErrPasswordUnchanged) {
		t.Fatal("temporary password reused", e)
	}
	if _, _, e = s.Authenticate(ctx, result.Token, true); e != nil {
		t.Fatal("input error revoked restricted session", e)
	}
	if e = s.ChangePassword(restricted, temporary, changed); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.Authenticate(ctx, result.Token, true); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("old restricted session survived", e)
	}
	if _, e = s.Login(ctx, "firstadmin", temporary); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("temporary password survived", e)
	}
	formal, e := s.Login(ctx, "firstadmin", changed)
	if e != nil {
		t.Fatal(e)
	}
	if formal.NextAction != "ready" || time.Until(formal.ExpiresAt) > time.Hour {
		t.Fatal("formal lifetime/nextAction", formal.NextAction)
	}
	verified, _, e := s.Authenticate(ctx, formal.Token, false)
	if e != nil {
		t.Fatal(e)
	}
	if p, _ := identity.FromContext(verified); p.Subject != "gva:"+a.ID {
		t.Fatal("principal mismatch")
	}
	for _, attempt := range []struct {
		current, next string
		want          error
	}{{"wrong-password-123!", temporary, ErrInvalidCurrentPassword}, {changed, changed, ErrPasswordUnchanged}} {
		if e = s.ChangePassword(verified, attempt.current, attempt.next); !errors.Is(e, attempt.want) {
			t.Fatal("formal validation", e)
		}
		if _, _, e = s.Authenticate(ctx, formal.Token, false); e != nil {
			t.Fatal("input error revoked formal session", e)
		}
	}
	if e = s.Logout(ctx, formal.Token); e != nil {
		t.Fatal(e)
	}
	if _, _, e = s.Authenticate(ctx, formal.Token, false); e == nil {
		t.Fatal("logout failed")
	}
}
func TestExpiredTemporaryPasswordAndLiveAccount(t *testing.T) {
	db, s, a := setup(t)
	ctx := context.Background()
	r, e := s.Login(ctx, "firstadmin", temporary)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Model(&identitystore.PasswordCredential{}).Where("account_id=?", a.ID).Update("temporary_expires_at", identitystore.Now().Add(-time.Second)).Error; e != nil {
		t.Fatal(e)
	}
	if _, e = s.Login(ctx, "firstadmin", temporary); !errors.Is(e, identity.ErrUnauthenticated) {
		t.Fatal("expired temporary credential accepted", e)
	}
	restricted, _, e := s.Authenticate(ctx, r.Token, true)
	if e == nil {
		if e = s.ChangePassword(restricted, temporary, changed); e == nil {
			t.Fatal("expired temporary credential changed password")
		}
	}
	for _, mutation := range []map[string]any{{"enabled": false}, {"enabled": true, "deleted_at": identitystore.Now()}} {
		if e = db.Model(&identitystore.Account{}).Where("id=?", a.ID).Updates(mutation).Error; e != nil {
			t.Fatal(e)
		}
		if _, _, e = s.Authenticate(ctx, r.Token, true); !errors.Is(e, identity.ErrUnauthenticated) {
			t.Fatal("non-live account accepted", e)
		}
	}
	for _, token := range []string{"", "eyJhbGciOiJIUzI1NiJ9.e30.invalid", strings.Repeat("x", 43)} {
		if _, _, e = s.Authenticate(ctx, token, true); !errors.Is(e, identity.ErrUnauthenticated) {
			t.Fatal("invalid proof accepted", e)
		}
	}
}
func TestPasswordAuditFailureRollsBackCredentialAndSession(t *testing.T) {
	db, s, a := setup(t)
	ctx := context.Background()
	r, e := s.Login(ctx, "firstadmin", temporary)
	if e != nil {
		t.Fatal(e)
	}
	verified, _, e := s.Authenticate(ctx, r.Token, true)
	if e != nil {
		t.Fatal(e)
	}
	if e = db.Callback().Create().Before("gorm:create").Register("test:audit-fail", func(tx *gorm.DB) {
		if tx.Statement.Table == "starter_identity_audit_events" {
			tx.AddError(errors.New("test audit unavailable"))
		}
	}); e != nil {
		t.Fatal(e)
	}
	if e = s.ChangePassword(verified, temporary, changed); e == nil {
		t.Fatal("audit failure committed password")
	}
	if e = db.Callback().Create().Remove("test:audit-fail"); e != nil {
		t.Fatal(e)
	}
	var credential identitystore.PasswordCredential
	if e = db.Where("account_id=?", a.ID).Take(&credential).Error; e != nil {
		t.Fatal(e)
	}
	if !credential.MustChange {
		t.Fatal("audit rollback lost restricted flag")
	}
	if _, _, e = s.Authenticate(ctx, r.Token, true); e != nil {
		t.Fatal("audit rollback revoked session", e)
	}
	if _, e = s.Login(ctx, "firstadmin", temporary); e != nil {
		t.Fatal("audit rollback changed password", e)
	}
}

func TestChangePasswordStoreFailureDoesNotExpireCredentials(t *testing.T) {
	db, s, _ := setup(t)
	login, err := s.Login(context.Background(), "firstadmin", temporary)
	if err != nil {
		t.Fatal(err)
	}
	ctx, _, err := s.Authenticate(context.Background(), login.Token, true)
	if err != nil {
		t.Fatal(err)
	}
	var fail string
	if err := db.Callback().Query().Before("gorm:query").Register("unavailable", func(tx *gorm.DB) {
		if fail != "" && tx.Statement.Schema != nil && tx.Statement.Schema.Table == fail {
			tx.AddError(errors.New("temporary read failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	for _, table := range []string{"starter_sessions", "starter_password_credentials"} {
		fail = table
		if err := s.ChangePassword(ctx, temporary, changed); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s unavailable, got %v", table, err)
		}
	}
	fail = ""
	if err := s.ChangePassword(ctx, temporary, changed); err != nil {
		t.Fatal(err)
	}
}
