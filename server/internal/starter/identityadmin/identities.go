package identityadmin

import (
	"context"
	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"gorm.io/gorm"
)

type UnlinkInput struct {
	Version        int64  `json:"version"`
	AccountVersion int64  `json:"accountVersion"`
	Reason         string `json:"reason"`
}

func (s *Service) Unlink(ctx context.Context, account, identityID string, in UnlinkInput) error {
	if !isUUID(account) || !isUUID(identityID) || in.Version < 1 || in.AccountVersion < 1 || !reasonOK(in.Reason) {
		return access.ErrInvalid
	}
	return identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if _, err := s.require(ctx, tx, "", "platform.accounts.read", "platform.accounts.manageIdentities"); err != nil {
			return err
		}
		var a identitystore.Account
		if err := tx.Where("id=? AND deleted_at IS NULL", account).Take(&a).Error; err != nil {
			return access.ErrNotFound
		}
		if a.Version != in.AccountVersion {
			return access.ErrConflict
		}
		var i identitystore.ExternalIdentity
		if err := tx.Where("id=? AND account_id=? AND link_state='bound'", identityID, account).Take(&i).Error; err != nil {
			return access.ErrNotFound
		}
		if i.Version != in.Version {
			return access.ErrConflict
		}
		if err := tx.Where("external_identity_id=?", identityID).Delete(&identitystore.Session{}).Error; err != nil {
			return err
		}
		now := identitystore.Now()
		if err := tx.Model(&i).Updates(map[string]any{"account_id": nil, "link_state": "unlinked", "unlinked_at": now, "authenticated_auth_revision": nil, "authenticated_at": nil, "version": i.Version + 1}).Error; err != nil {
			return err
		}
		usable := int64(0)
		if s.localLogin {
			if err := tx.Model(&identitystore.PasswordCredential{}).Where("account_id=? AND username IS NOT NULL AND (must_change=FALSE OR temporary_expires_at>?)", account, now).Count(&usable).Error; err != nil {
				return err
			}
		}
		if usable == 0 && s.externalLogin {
			if err := tx.Raw(`SELECT COUNT(*) FROM starter_external_identities i JOIN starter_oidc_providers p ON p.id=i.provider_id AND p.enabled=TRUE WHERE i.account_id=? AND i.link_state='bound' AND i.authenticated_auth_revision=p.auth_revision AND i.authenticated_at IS NOT NULL`, account).Scan(&usable).Error; err != nil {
				return err
			}
		}
		if usable == 0 {
			var count int64
			if err := tx.Raw(`SELECT (SELECT COUNT(*) FROM starter_tenant_members WHERE account_id=?) + (SELECT COUNT(*) FROM starter_platform_assignments WHERE account_id=?)`, account, account).Scan(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return access.Because("unlink_last_login", access.ErrConflict)
			}
			if err := tx.Model(&a).Update("enabled", false).Error; err != nil {
				return err
			}
			if err := RevokeAccount(tx, account); err != nil {
				return err
			}
		}
		if err := ProjectProfile(tx, account); err != nil {
			return err
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		return Audit(ctx, tx, "", "identity.unlink", identityID, "platform", in.Reason, map[string]any{"accountId": account, "providerId": i.ProviderID}, map[string]any{"state": "unlinked"})
	})
}

// ProjectProfile is called under the governance lock after a validated external
// login/link/unlink. Emails and names remain nullable presentation, never keys.
func ProjectProfile(tx *gorm.DB, account string) error {
	var rows []identitystore.ExternalIdentity
	if err := tx.Where("account_id=? AND link_state='bound' AND profile_seen_at IS NOT NULL", account).Order("profile_seen_at DESC,id DESC").Limit(1).Find(&rows).Error; err != nil {
		return err
	}
	values := map[string]any{"display_name": nil, "email": nil, "profile_seen_at": nil, "updated_at": identitystore.Now(), "version": gorm.Expr("version+1")}
	if len(rows) > 0 {
		values["display_name"] = rows[0].ExternalDisplayName
		values["email"] = rows[0].ExternalEmail
		values["profile_seen_at"] = rows[0].ProfileSeenAt
	}
	return tx.Model(&identitystore.Account{}).Where("id=?", account).Updates(values).Error
}
