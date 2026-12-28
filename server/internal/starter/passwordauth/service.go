// Package passwordauth issues revocable opaque local sessions, including the
// restricted first-login state. Only this adapter turns local proof into identity.
package passwordauth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"regexp"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

var ErrUnauthenticated = identity.ErrUnauthenticated
var ErrInvalidCurrentPassword = errors.New("invalid current password")
var ErrPasswordUnchanged = errors.New("new password must differ from current password")
var ErrUnavailable = errors.New("local authentication unavailable")
var username = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{4,63}$`)
var opaque = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

// A valid bcrypt hash makes missing/disabled accounts follow the same expensive
// password check. Credentials and SQL parameters never enter logs.
const dummyHash = "$2a$10$7EqJtq98hPqEX7fNZaFWoO5Luo8yrtQ7jntQJHqbAvhM1HP4JuEKy"

type Service struct {
	db      *gorm.DB
	enabled bool
}

func New(db *gorm.DB, enabled bool) *Service { return &Service{identitystore.Quiet(db), enabled} }
func Hash(raw string) string                 { sum := sha256.Sum256([]byte(raw)); return hex.EncodeToString(sum[:]) }
func Random() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

type LoginResult struct {
	Token      string    `json:"token"`
	ExpiresAt  time.Time `json:"expiresAt"`
	NextAction string    `json:"nextAction"`
	AccountID  string    `json:"accountId"`
}

func (s *Service) Login(ctx context.Context, user, password string) (LoginResult, error) {
	var result LoginResult
	if !s.enabled || !username.MatchString(user) || len(password) < 12 || len(password) > 72 {
		return result, ErrUnauthenticated
	}
	var credential identitystore.PasswordCredential
	err := s.db.WithContext(ctx).Where("username=?", user).Take(&credential).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return result, ErrUnavailable
	}
	hash := credential.PasswordHash
	if err != nil {
		hash = dummyHash
	}
	if bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil || credential.AccountID == "" {
		return result, ErrUnauthenticated
	}
	raw, err := Random()
	if err != nil {
		return result, ErrUnavailable
	}
	err = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		var current identitystore.PasswordCredential
		if err := tx.Where("account_id=? AND username=? AND version=? AND password_hash=?", credential.AccountID, user, credential.Version, credential.PasswordHash).Take(&current).Error; err != nil {
			return identitystore.LiveLookupError(err, ErrUnavailable)
		}
		var a identitystore.Account
		if err := tx.Where("id=? AND enabled=TRUE AND deleted_at IS NULL", credential.AccountID).Take(&a).Error; err != nil {
			return identitystore.LiveLookupError(err, ErrUnavailable)
		}
		now := identitystore.Now()
		kind := "local"
		ttl := time.Hour
		next := "ready"
		if current.MustChange {
			if current.TemporaryExpiresAt == nil || !current.TemporaryExpiresAt.After(now) {
				return ErrUnauthenticated
			}
			kind = "password_change"
			ttl = 5 * time.Minute
			next = "changePassword"
		}
		expiry := now.Add(ttl)
		if current.MustChange && current.TemporaryExpiresAt.Before(expiry) {
			expiry = *current.TemporaryExpiresAt
		}
		row := identitystore.Session{TokenHash: Hash(raw), AccountID: a.ID, Kind: kind, Version: 1, CreatedAt: now, ExpiresAt: expiry, AbsoluteExpiresAt: expiry}
		if err := tx.Create(&row).Error; err != nil {
			return ErrUnavailable
		}
		authctx := identity.WithAuthentication(identity.WithPrincipal(ctx, identity.GVA(a.ID)), identity.AuthenticationInfo{Kind: kind, SessionHash: row.TokenHash})
		if err := identityadmin.Audit(authctx, tx, "", "session.login", a.ID, "local", "", nil, map[string]any{"kind": kind}); err != nil {
			return ErrUnavailable
		}
		result = LoginResult{Token: raw, ExpiresAt: expiry, NextAction: next, AccountID: a.ID}
		return nil
	})
	if err != nil {
		return LoginResult{}, err
	}
	return result, nil
}

func (s *Service) Authenticate(ctx context.Context, raw string, restricted bool) (context.Context, identitystore.Session, error) {
	if !opaque.MatchString(raw) {
		return ctx, identitystore.Session{}, ErrUnauthenticated
	}
	return s.authenticateReference(ctx, Hash(raw), restricted)
}

// AuthenticateReference revalidates a previously captured internal reference.
// No HTTP route accepts this hash. Restricted password-change sessions are denied.
func (s *Service) AuthenticateReference(ctx context.Context, hash string) (context.Context, identitystore.Session, error) {
	return s.authenticateReference(ctx, hash, false)
}
func (s *Service) authenticateReference(ctx context.Context, hash string, restricted bool) (context.Context, identitystore.Session, error) {
	var row identitystore.Session
	if !s.enabled || !identitystore.ValidSessionHash(hash) {
		return ctx, row, ErrUnauthenticated
	}

	err := s.db.WithContext(ctx).Table("starter_sessions s").Select("s.*").Joins("JOIN starter_accounts a ON a.id=s.account_id AND a.enabled=TRUE AND a.deleted_at IS NULL").Where("s.token_hash=? AND s.kind IN ('local','password_change') AND s.expires_at>?", hash, identitystore.Now()).Take(&row).Error
	if err != nil {
		return ctx, row, identitystore.LiveLookupError(err, ErrUnavailable)
	}
	if row.Kind != "local" && !restricted {
		return ctx, identitystore.Session{}, ErrUnauthenticated
	}
	ctx = identity.WithPrincipal(ctx, identity.GVA(row.AccountID))
	ctx = identity.WithAuthentication(ctx, identity.AuthenticationInfo{Kind: row.Kind, SessionHash: row.TokenHash})
	return ctx, row, nil
}
func (s *Service) ChangePassword(ctx context.Context, currentPassword, newPassword string) error {
	info := identity.Authentication(ctx)
	if info.Kind != "local" && info.Kind != "password_change" || len(info.SessionHash) != 64 {
		return ErrUnauthenticated
	}
	p, err := identity.FromContext(ctx)
	if err != nil {
		return err
	}
	var session identitystore.Session
	if err := s.db.WithContext(ctx).Where("token_hash=? AND kind IN ('local','password_change') AND expires_at>?", info.SessionHash, identitystore.Now()).Take(&session).Error; err != nil {
		return identitystore.LiveLookupError(err, ErrUnavailable)
	}
	if identity.GVA(session.AccountID).Subject != p.Subject {
		return ErrUnauthenticated
	}
	var c identitystore.PasswordCredential
	if err := s.db.WithContext(ctx).Where("account_id=?", session.AccountID).Take(&c).Error; err != nil {
		return identitystore.LiveLookupError(err, ErrUnavailable)
	}
	if len(currentPassword) < 12 || len(currentPassword) > 72 || bcrypt.CompareHashAndPassword([]byte(c.PasswordHash), []byte(currentPassword)) != nil {
		return ErrInvalidCurrentPassword
	}
	if newPassword == currentPassword {
		return ErrPasswordUnchanged
	}
	hash, err := identityadmin.PasswordHash(newPassword)
	if err != nil {
		return err
	}
	return identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		var count int64
		if err := tx.Model(&identitystore.Account{}).Where("id=? AND enabled=TRUE AND deleted_at IS NULL", session.AccountID).Count(&count).Error; err != nil {
			return ErrUnavailable
		}
		if count != 1 {
			return ErrUnauthenticated
		}
		var live identitystore.Session
		if err := tx.Where("token_hash=? AND account_id=? AND kind=? AND expires_at>?", session.TokenHash, session.AccountID, session.Kind, identitystore.Now()).Take(&live).Error; err != nil {
			return identitystore.LiveLookupError(err, ErrUnavailable)
		}
		now := identitystore.Now()
		if c.MustChange && (c.TemporaryExpiresAt == nil || !c.TemporaryExpiresAt.After(now)) {
			return ErrUnauthenticated
		}
		result := tx.Model(&identitystore.PasswordCredential{}).Where("account_id=? AND version=? AND password_hash=?", c.AccountID, c.Version, c.PasswordHash).Updates(map[string]any{"password_hash": hash, "must_change": false, "temporary_expires_at": nil, "changed_at": now, "version": c.Version + 1})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrUnauthenticated
		}
		if err := identityadmin.RevokeAccount(tx, c.AccountID); err != nil {
			return err
		}
		return identityadmin.Audit(ctx, tx, "", "account.password.change", c.AccountID, "local", "", nil, map[string]any{"mustChange": false})
	})
}
func (s *Service) Logout(ctx context.Context, raw string) error {
	return s.LogoutIf(ctx, raw, nil)
}

// LogoutIf checks the actual row before deleting it. An absent session remains
// an idempotent cleanup, even when the external provider is unavailable.
func (s *Service) LogoutIf(ctx context.Context, raw string, condition identity.AccountMatch) error {
	if !opaque.MatchString(raw) {
		return nil
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var row identitystore.Session
		if err := tx.Where("token_hash=? AND kind IN ('local','password_change')", Hash(raw)).Take(&row).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil
			}
			return ErrUnavailable
		}
		if err := condition.Check(row.Kind, identity.GVA(row.AccountID)); err != nil {
			return err
		}
		if err := tx.Where("token_hash=?", row.TokenHash).Delete(&identitystore.Session{}).Error; err != nil {
			return ErrUnavailable
		}
		authctx := identity.WithAuthentication(identity.WithPrincipal(ctx, identity.GVA(row.AccountID)), identity.AuthenticationInfo{Kind: row.Kind, SessionHash: row.TokenHash})
		return identityadmin.Audit(authctx, tx, "", "session.logout", row.AccountID, "local", "", nil, nil)
	})
}
