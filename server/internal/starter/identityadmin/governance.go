package identityadmin

import (
	"context"
	"errors"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type ProtectionError struct {
	Tenants   []identitystore.Tenant `json:"tenants"`
	LoginPath bool                   `json:"loginPath"`
}

func (*ProtectionError) Error() string {
	return "at least one enabled owner and a usable platform administrator login must remain"
}
func (*ProtectionError) Unwrap() error { return access.ErrConflict }

// Protect is called AFTER tentative changes and BEFORE audit/commit, while the
// singleton governance lock is held. A current session never counts as a login path.
func (s *Service) Protect(tx *gorm.DB) error {
	var n int64
	if err := tx.Raw(`SELECT COUNT(*) FROM starter_platform_assignments x JOIN starter_accounts a ON a.id=x.account_id AND a.enabled=TRUE AND a.deleted_at IS NULL JOIN starter_roles r ON r.id=x.role_id AND r.kind='platform' AND r.builtin_key='platform_admin' AND r.enabled=TRUE`).Scan(&n).Error; err != nil {
		return err
	}
	if n < 1 {
		return &ProtectionError{}
	}
	tenants := []identitystore.Tenant{}
	if err := tx.Raw(`SELECT t.* FROM starter_tenants t WHERE NOT EXISTS (
 SELECT 1 FROM starter_tenant_members m JOIN starter_accounts a ON a.id=m.account_id AND a.enabled=TRUE AND a.deleted_at IS NULL
 JOIN starter_tenant_assignments x ON x.member_id=m.id AND x.tenant_id=t.id
 JOIN starter_roles r ON r.id=x.role_id AND r.tenant_id=t.id AND r.kind='tenant' AND r.builtin_key='tenant_owner' AND r.enabled=TRUE
 WHERE m.tenant_id=t.id AND m.enabled=TRUE) ORDER BY t.id`).Scan(&tenants).Error; err != nil {
		return err
	}
	if len(tenants) > 0 {
		return &ProtectionError{Tenants: tenants}
	}
	return s.protectLogin(tx)
}
func (s *Service) protectLogin(tx *gorm.DB) error {
	var n int64
	if s.localLogin {
		if err := tx.Raw(`SELECT COUNT(*) FROM starter_platform_assignments x JOIN starter_accounts a ON a.id=x.account_id AND a.enabled=TRUE AND a.deleted_at IS NULL
   JOIN starter_password_credentials c ON c.account_id=a.id AND c.username IS NOT NULL AND length(c.password_hash)>0
   WHERE c.must_change=FALSE OR c.temporary_expires_at>?`, identitystore.Now()).Scan(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return nil
		}
	}
	if !s.externalLogin {
		return &ProtectionError{LoginPath: true}
	}
	if err := tx.Raw(`SELECT COUNT(*) FROM starter_platform_assignments x JOIN starter_accounts a ON a.id=x.account_id AND a.enabled=TRUE AND a.deleted_at IS NULL
 JOIN starter_external_identities i ON i.account_id=a.id AND i.link_state='bound'
 JOIN starter_oidc_providers p ON p.id=i.provider_id AND p.enabled=TRUE AND p.auth_revision=i.authenticated_auth_revision
 WHERE i.authenticated_at IS NOT NULL`).Scan(&n).Error; err != nil {
		return err
	}
	if n < 1 {
		return &ProtectionError{LoginPath: true}
	}
	return nil
}

// Init is the ONLY bootstrap. It requires an uninitialized, empty identity store
// and deployment permission to use local passwords. It cannot take over a live DB.
func (s *Service) Init(ctx context.Context, in AccountInput) (identitystore.Account, error) {
	var out identitystore.Account
	if !s.localLogin || !validateAccount(in) {
		return out, access.ErrInvalid
	}
	hash, err := PasswordHash(in.TemporaryPassword)
	if err != nil {
		return out, err
	}
	err = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		var settings identitystore.Settings
		if err := tx.Where("singleton=1").Take(&settings).Error; err != nil {
			return err
		}
		if settings.InitializedAt != nil {
			return access.ErrConflict
		}
		for _, table := range []string{"starter_accounts", "starter_roles", "starter_tenants", "starter_oidc_providers"} {
			var count int64
			if err := tx.Table(table).Count(&count).Error; err != nil {
				return err
			}
			if count != 0 {
				return access.ErrConflict
			}
		}
		now := identitystore.Now()
		a, err := s.newAccount(tx, in, hash)
		if err != nil {
			return err
		}
		builtin := "platform_admin"
		role := identitystore.Role{ID: uuid.NewString(), Kind: "platform", BuiltinKey: &builtin, Name: "平台管理员", CanonicalName: "platform_admin", Enabled: true, Version: 1, CreatedAt: now, UpdatedAt: now, Permissions: map[string]string{}}
		for _, k := range s.keys("") {
			role.Permissions[k] = "platform"
		}
		if err := tx.Create(&role).Error; err != nil {
			return err
		}
		if err := s.writePermissions(tx, role); err != nil {
			return err
		}
		if err := tx.Create(&identitystore.PlatformAssignment{AccountID: a.ID, RoleID: role.ID, RoleKind: "platform", Source: "operator", GrantedBy: "operator", GrantedAt: now}).Error; err != nil {
			return err
		}
		if err := tx.Model(&identitystore.Settings{}).Where("singleton=1 AND initialized_at IS NULL").Updates(map[string]any{"initialized_at": now, "version": settings.Version + 1}).Error; err != nil {
			return err
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		if err := Audit(ctx, tx, "", "identity.init", a.ID, "operator", in.Reason, nil, map[string]any{"accountId": a.ID}); err != nil {
			return err
		}
		out = a
		return nil
	})
	if err != nil {
		return identitystore.Account{}, err
	}
	return out, nil
}

func (s *Service) enabledAccount(tx *gorm.DB, id string) (identitystore.Account, error) {
	var a identitystore.Account
	if !isUUID(id) {
		return a, access.ErrInvalid
	}
	err := tx.Where("id=? AND enabled=TRUE AND deleted_at IS NULL", id).Take(&a).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		err = access.Because("account_disabled", access.ErrConflict)
	}
	return a, err
}

type AccountStateInput struct {
	Version     int64   `json:"version"`
	Enabled     bool    `json:"enabled"`
	Reason      string  `json:"reason"`
	DisplayName *string `json:"displayName,omitempty"`
	Email       *string `json:"email,omitempty"`
}

func (s *Service) SetAccountEnabled(ctx context.Context, id string, in AccountStateInput) (identitystore.Account, error) {
	var out identitystore.Account
	if !isUUID(id) || in.Version < 1 || !reasonOK(in.Reason) {
		return out, access.ErrInvalid
	}
	if in.DisplayName != nil && !text(*in.DisplayName, 0, 100) || in.Email != nil && !text(*in.Email, 0, 320) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if _, err := s.require(ctx, tx, "", "platform.accounts.read", "platform.accounts.update"); err != nil {
			return err
		}
		if err := tx.Where("id=? AND deleted_at IS NULL", id).Take(&out).Error; err != nil {
			return access.ErrNotFound
		}
		// Disabling yourself would lock out the only session able to undo it; another administrator must do it.
		if actor, _ := accountID(ctx); actor == id && !in.Enabled {
			return access.Because("self_disable", access.ErrForbidden)
		}
		if out.Version != in.Version {
			return access.ErrConflict
		}
		before := map[string]any{"enabled": out.Enabled, "displayName": out.DisplayName, "email": out.Email}
		updates := map[string]any{"enabled": in.Enabled, "version": in.Version + 1, "updated_at": identitystore.Now()}
		if in.DisplayName != nil || in.Email != nil {
			if !s.localProvision || out.ProfileSeenAt != nil {
				return access.ErrForbidden
			}
			var count int64
			if err := tx.Model(&identitystore.PasswordCredential{}).Where("account_id=? AND username IS NOT NULL", id).Count(&count).Error; err != nil {
				return err
			}
			if count != 1 {
				return access.ErrForbidden
			}
			if in.DisplayName != nil {
				updates["display_name"] = nil
				if *in.DisplayName != "" {
					updates["display_name"] = *in.DisplayName
				}
			}
			if in.Email != nil {
				updates["email"] = nil
				if *in.Email != "" {
					updates["email"] = *in.Email
				}
			}
		}
		if err := tx.Model(&identitystore.Account{}).Where("id=? AND version=?", id, in.Version).Updates(updates).Error; err != nil {
			return err
		}
		if !in.Enabled {
			if err := RevokeAccount(tx, id); err != nil {
				return err
			}
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		if err := tx.Where("id=?", id).Take(&out).Error; err != nil {
			return err
		}
		if err := Audit(ctx, tx, "", "account.update", id, "platform", in.Reason, before, map[string]any{"enabled": out.Enabled, "displayName": out.DisplayName, "email": out.Email}); err != nil {
			return err
		}
		return tx.Where("id=?", id).Take(&out).Error
	})
	if err != nil {
		return identitystore.Account{}, err
	}
	return out, nil
}
func RevokeAccount(tx *gorm.DB, id string) error {
	// Link flows have a cascading session FK. Ordinary OIDC login flows do not
	// belong to an account until verification and recheck its live state there.
	return tx.Where("account_id=?", id).Delete(&identitystore.Session{}).Error
}

type ResetPasswordInput struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

// TemporaryPasswordResult is returned once by ResetPassword; never stored in clear.
type TemporaryPasswordResult struct {
	TemporaryPassword string `json:"temporaryPassword"`
}

func (s *Service) ResetPassword(ctx context.Context, id string, in ResetPasswordInput) (TemporaryPasswordResult, error) {
	if !s.localProvision || !isUUID(id) || in.Version < 1 || !reasonOK(in.Reason) {
		return TemporaryPasswordResult{}, access.ErrInvalid
	}
	if _, err := s.require(ctx, s.db, "", "platform.accounts.read", "platform.accounts.resetPassword"); err != nil {
		return TemporaryPasswordResult{}, err
	}
	// Resetting revokes every session of the account, so a self reset would end the
	// caller's session before the one-time result can be saved. Use change-password.
	if actor, _ := accountID(ctx); actor == id {
		return TemporaryPasswordResult{}, access.Because("self_reset", access.ErrForbidden)
	}
	password, err := TemporaryPassword()
	if err != nil {
		return TemporaryPasswordResult{}, err
	}
	hash, err := PasswordHash(password)
	if err != nil {
		return TemporaryPasswordResult{}, err
	}
	err = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if _, err := s.require(ctx, tx, "", "platform.accounts.read", "platform.accounts.resetPassword"); err != nil {
			return err
		}
		var a identitystore.Account
		if err := tx.Where("id=? AND deleted_at IS NULL", id).Take(&a).Error; err != nil {
			return access.ErrNotFound
		}
		if a.Version != in.Version {
			return access.ErrConflict
		}
		var c identitystore.PasswordCredential
		if err := tx.Where("account_id=? AND username IS NOT NULL", id).Take(&c).Error; err != nil {
			return access.ErrConflict
		}
		now := identitystore.Now()
		if err := tx.Model(&c).Where("version=?", c.Version).Updates(map[string]any{"password_hash": hash, "must_change": true, "temporary_expires_at": now.Add(24 * time.Hour), "version": c.Version + 1, "changed_at": now}).Error; err != nil {
			return err
		}
		if err := tx.Model(&a).Updates(map[string]any{"version": a.Version + 1, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := RevokeAccount(tx, id); err != nil {
			return err
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		return Audit(ctx, tx, "", "account.password.reset", id, "platform", in.Reason, nil, map[string]any{"mustChange": true})
	})
	if err != nil {
		return TemporaryPasswordResult{}, err
	}
	return TemporaryPasswordResult{TemporaryPassword: password}, nil
}
