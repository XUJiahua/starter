package oidcauth

import (
	"context"
	"errors"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/oidcclient"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"gorm.io/gorm"
)

// live checks binding, provider revision and account on each request. The
// provider SDK cache never supplies enabled state or identity ownership.
func (s *Service) live(ctx context.Context, tx *gorm.DB, hash string) (identitystore.Session, identitystore.ExternalIdentity, error) {
	var row identitystore.Session
	var i identitystore.ExternalIdentity
	e := tx.WithContext(ctx).Table("starter_sessions s").Select("s.*").Joins("JOIN starter_accounts a ON a.id=s.account_id AND a.enabled=TRUE AND a.deleted_at IS NULL").Joins("JOIN starter_external_identities i ON i.id=s.external_identity_id AND i.account_id=s.account_id AND i.link_state='bound' AND i.provider_id=s.provider_id").Joins("JOIN starter_oidc_providers p ON p.id=s.provider_id AND p.issuer=i.issuer AND p.enabled=TRUE AND p.auth_revision=s.provider_auth_revision AND p.session_check_mode=s.oidc_check_mode").Where("s.auth_profile=?", s.profile).Where("s.token_hash=? AND s.kind='oidc' AND s.absolute_expires_at>?", hash, identitystore.Now()).Take(&row).Error
	if e != nil {
		return row, i, identitystore.LiveLookupError(e, ErrUnavailable)
	}
	if e := tx.WithContext(ctx).Where("id=? AND account_id=?", *row.ExternalIdentityID, row.AccountID).Take(&i).Error; e != nil {
		return row, i, identitystore.LiveLookupError(e, ErrUnavailable)
	}
	return row, i, nil
}

// The HTTP boundary checks Origin before invoking this on cookie-auth writes.
func (s *Service) Authenticate(ctx context.Context, raw string) (context.Context, identitystore.Session, error) {
	if !opaque.MatchString(raw) {
		return ctx, identitystore.Session{}, ErrUnauthenticated
	}
	return s.AuthenticateReference(ctx, passwordauth.Hash(raw))
}

// AuthenticateReference is for an already captured trusted runtime reference,
// not an HTTP credential. It shares every live/refresh/introspection check.
func (s *Service) AuthenticateReference(ctx context.Context, hash string) (context.Context, identitystore.Session, error) {
	var empty identitystore.Session
	if s.mode == "local" || !identitystore.ValidSessionHash(hash) {
		return ctx, empty, ErrUnauthenticated
	}

	row, external, e := s.live(ctx, s.db, hash)
	if e != nil {
		return ctx, empty, e
	}
	if !row.ExpiresAt.After(identitystore.Now()) {
		if row.OIDCCheckMode == nil || *row.OIDCCheckMode != "refresh" {
			s.revoke(ctx, row.TokenHash)
			return ctx, empty, ErrUnauthenticated
		}
		if e := s.refresh(ctx, row); e != nil {
			return ctx, empty, e
		}
		row, external, e = s.live(ctx, s.db, row.TokenHash)
		if e != nil {
			return ctx, empty, e
		}
		if !row.ExpiresAt.After(identitystore.Now()) {
			return ctx, empty, ErrUnauthenticated
		}
	}
	if *row.OIDCCheckMode == "introspection" {
		p, client, e := s.providers.Runtime(ctx, *row.ProviderID, s.callback(*row.ProviderID))
		if e != nil {
			return ctx, empty, e
		}
		if p.AuthRevision != *row.ProviderAuthRevision {
			return ctx, empty, ErrUnauthenticated
		}
		access, e := s.vault.Open("oidc-access", sessionOwner(row), *row.AccessCipher)
		if e != nil {
			return ctx, empty, ErrUnavailable
		}
		if _, e = client.Introspect(ctx, string(access), external.ExternalSubject); e != nil {
			if errors.Is(e, oidcclient.ErrUnauthenticated) {
				s.revoke(ctx, row.TokenHash)
			}
			return ctx, empty, e
		}
		row, _, e = s.live(ctx, s.db, row.TokenHash)
		if e != nil {
			return ctx, empty, e
		}
		if !row.ExpiresAt.After(identitystore.Now()) {
			return ctx, empty, ErrUnauthenticated
		}
	}
	return externalContext(ctx, row), row, nil
}
func (s *Service) revoke(ctx context.Context, hash string) {
	_ = s.db.WithContext(context.WithoutCancel(ctx)).Where("auth_profile=?", s.profile).Where("token_hash=? AND kind='oidc'", hash).Delete(&identitystore.Session{}).Error
}
func (s *Service) refresh(ctx context.Context, original identitystore.Session) error {
	lease, e := passwordauth.Random()
	if e != nil {
		return ErrUnavailable
	}
	var claimed identitystore.Session
	var external identitystore.ExternalIdentity
	owned := false
	expiredLease := false
	e = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		var e error
		claimed, external, e = s.live(ctx, tx, original.TokenHash)
		if e != nil {
			return e
		}
		now := identitystore.Now()
		if claimed.ExpiresAt.After(now) {
			return nil
		}
		if claimed.RefreshOwner != nil {
			if claimed.RefreshLeaseUntil == nil || !claimed.RefreshLeaseUntil.After(now) {
				// Unknown outcome may have consumed a rotating refresh token already.
				if e := tx.Where("token_hash=?", claimed.TokenHash).Delete(&identitystore.Session{}).Error; e != nil {
					return e
				}
				expiredLease = true
				return nil
			}
			return ErrUnavailable
		}
		if claimed.RefreshCipher == nil {
			if e := tx.Where("token_hash=?", claimed.TokenHash).Delete(&identitystore.Session{}).Error; e != nil {
				return e
			}
			expiredLease = true
			return nil
		}
		until := now.Add(15 * time.Second)
		result := tx.Model(&identitystore.Session{}).Where("token_hash=? AND version=? AND refresh_owner IS NULL", claimed.TokenHash, claimed.Version).Updates(map[string]any{"refresh_owner": lease, "refresh_lease_until": until, "version": claimed.Version + 1})
		if result.Error != nil {
			return ErrUnavailable
		}
		if result.RowsAffected != 1 {
			return ErrUnavailable
		}
		claimed.RefreshOwner = &lease
		claimed.RefreshLeaseUntil = &until
		claimed.Version++
		owned = true
		return nil
	})
	if e != nil {
		return e
	}
	if expiredLease {
		return ErrUnauthenticated
	}
	if !owned {
		return nil
	}
	successful := false
	defer func() {
		if !successful {
			s.revoke(ctx, claimed.TokenHash)
		}
	}()
	p, client, e := s.providers.Runtime(ctx, *claimed.ProviderID, s.callback(*claimed.ProviderID))
	if e != nil {
		return e
	}
	if p.AuthRevision != *claimed.ProviderAuthRevision {
		return ErrUnauthenticated
	}
	refresh, e := s.vault.Open("oidc-refresh", sessionOwner(claimed), *claimed.RefreshCipher)
	if e != nil {
		return ErrUnavailable
	}
	token, e := client.Refresh(ctx, string(refresh))
	if e != nil {
		return e
	}
	var proof *oidcclient.Proof
	if raw, exists := token.Extra("id_token").(string); exists && raw != "" {
		validated, e := client.Verify(ctx, token, external.ExternalSubject, *claimed.OIDCNonce, true)
		if e != nil {
			return e
		}
		if validated.AuthTime != nil && (claimed.OriginalAuthTime == nil || !validated.AuthTime.Equal(*claimed.OriginalAuthTime)) {
			return ErrUnauthenticated
		}
		proof = &validated
	} else if token.Extra("id_token") != nil {
		return ErrUnauthenticated
	}
	now := identitystore.Now()
	expiry := minTime(now.Add(s.ttl), token.Expiry, claimed.AbsoluteExpiresAt)
	if proof != nil {
		expiry = minTime(expiry, proof.Expiry)
	}
	if !expiry.After(now) {
		return ErrUnauthenticated
	}
	if token.RefreshToken == "" {
		token.RefreshToken = string(refresh)
	}
	accessCipher, e := s.vault.Seal("oidc-access", sessionOwner(claimed), []byte(token.AccessToken))
	if e != nil {
		return ErrUnavailable
	}
	refreshCipher, e := s.vault.Seal("oidc-refresh", sessionOwner(claimed), []byte(token.RefreshToken))
	if e != nil {
		return ErrUnavailable
	}
	e = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		live, current, e := s.live(ctx, tx, claimed.TokenHash)
		if e != nil {
			return e
		}
		now := identitystore.Now()
		if live.Version != claimed.Version || live.RefreshOwner == nil || *live.RefreshOwner != lease || live.RefreshLeaseUntil == nil || !live.RefreshLeaseUntil.After(now) || current.Version != external.Version {
			return ErrUnauthenticated
		}
		if proof != nil {
			snap := snapshot(p, *proof)
			applySnapshot(&current, snap)
			if e := tx.Model(&current).Select("*").Updates(&current).Error; e != nil {
				return e
			}
			if e := identityadmin.ProjectProfile(tx, live.AccountID); e != nil {
				return e
			}
		}
		result := tx.Model(&identitystore.Session{}).Where("token_hash=? AND version=? AND refresh_owner=?", live.TokenHash, live.Version, lease).Updates(map[string]any{"access_cipher": accessCipher, "refresh_cipher": refreshCipher, "expires_at": expiry, "version": live.Version + 1, "refresh_owner": nil, "refresh_lease_until": nil})
		if result.Error != nil {
			return ErrUnavailable
		}
		if result.RowsAffected != 1 {
			return ErrUnauthenticated
		}
		return identityadmin.Audit(externalContext(ctx, live), tx, "", "session.refreshed", live.AccountID, "oidc", "", nil, map[string]any{"providerId": p.ID, "verifiedNewIdToken": proof != nil})
	})
	if e != nil {
		return e
	}
	successful = true
	return nil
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
		e := tx.Where("auth_profile=?", s.profile).Where("token_hash=? AND kind='oidc'", passwordauth.Hash(raw)).Take(&row).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		if e != nil {
			return ErrUnavailable
		}
		if err := condition.Check(row.Kind, identity.GVA(row.AccountID)); err != nil {
			return err
		}
		if e := tx.Where("token_hash=?", row.TokenHash).Delete(&identitystore.Session{}).Error; e != nil {
			return e
		}
		return identityadmin.Audit(externalContext(ctx, row), tx, "", "session.logout", row.AccountID, "oidc", "", nil, nil)
	})
}
