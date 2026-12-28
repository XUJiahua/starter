package oidcauth

import (
	"context"
	"crypto/subtle"
	"errors"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/oidcclient"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// ErrUnifiedLogoutUnsupported means the current enabled provider did not
// advertise a usable end_session_endpoint. It is fail-closed: no local session
// is deleted and no local-only success is reported.
var ErrUnifiedLogoutUnsupported = access.Because("unified_logout_unsupported", access.ErrConflict)

var (
	ErrLogoutStateUnavailable = access.Because("unified_logout_state_unavailable", ErrUnauthenticated)
	ErrLogoutStateConsumed    = access.Because("unified_logout_consumed", ErrUnauthenticated)
	ErrLogoutSessionMismatch  = access.Because("unified_logout_session_mismatch", ErrUnauthenticated)
	ErrLogoutSessionAbsent    = access.Because("unified_logout_session_absent", ErrUnauthenticated)
)

var errLogoutSessionAbsent = errors.New("logout state session absent")

const unifiedLogoutStateTTL = 5 * time.Minute

// Test barrier seam only. Nil in production; tests set it to synchronize
// goroutines immediately before the real identitystore.Locked transaction so
// PostgreSQL namespace/lock contention is exercised without sleeps or serial
// calls. It never changes state or bypasses validation.
var unifiedLogoutTestHook func(context.Context)

// Test clock seam only; production uses the same UTC source as identitystore.
// Tests use it with the pre-lock barrier to prove expiry is evaluated after a
// transaction acquires the lock rather than from a stale pre-lock timestamp.
var unifiedLogoutClock = identitystore.Now

// Protocol/DB timestamp canonical precision for RP-Initiated Logout metadata.
// PostgreSQL TIMESTAMP stores microseconds; truncating UTC toward the past is
// idempotent for persisted values and never widens the 5-minute TTL.
const logoutTimestampPrecision = time.Microsecond

func canonicalLogoutTime(t time.Time) time.Time { return t.UTC().Truncate(logoutTimestampPrecision) }

// LogoutTarget is returned only in memory to the HTTP boundary. The cookie
// carries the random state only; all binding, expiry, integrity and single-use
// decisions are validated against starter_oidc_logout_states on return.
type LogoutTarget struct {
	RedirectURL string
	State       string
	IssuedAt    time.Time
	ExpiresAt   time.Time
}

func (s *Service) logoutRedirect() string {
	return s.base + "/starter/auth/logout/callback"
}

// Bounded opportunistic cleanup; no background service and no unbounded scan.
// Expired rows are removed in batches of 100 using the expiry index when a new
// logout starts or completes. Consumed rows stay until expiry so a replay before
// expiry is rejected as consumed; they are cleaned after expiry.
func cleanupLogoutStates(tx *gorm.DB, now time.Time) {
	_ = tx.Exec("DELETE FROM starter_oidc_logout_states WHERE state_hash IN (SELECT state_hash FROM starter_oidc_logout_states WHERE expires_at<=? ORDER BY expires_at LIMIT 100)", now).Error
}

// BeginUnifiedLogout verifies the current live external session through every
// normal check (including per-request introspection / refresh), resolves only
// that session's enabled provider, and persists a bound single-use state row.
// It intentionally does not mutate the local session: only a validated IdP
// return callback completes logout. The existing identitystore.Locked namespace
// lock serializes state creation/consumption with provider updates/disables and
// session finalization, and the database re-reads the session/provider binding
// inside that transaction. A new initiation supersedes prior pending state for
// the same profile/session; the unique pending index is a second fence.
func (s *Service) BeginUnifiedLogout(ctx context.Context, raw string) (LogoutTarget, error) {
	return s.BeginUnifiedLogoutIf(ctx, raw, nil)
}

// BeginUnifiedLogoutIf checks the authenticated caller before creating or
// superseding any pending logout. Do not perform introspection twice.
func (s *Service) BeginUnifiedLogoutIf(ctx context.Context, raw string, condition identity.AccountMatch) (LogoutTarget, error) {
	var out LogoutTarget
	if s.mode == "local" || s.base == "" {
		return out, ErrUnauthenticated
	}
	_, row, e := s.Authenticate(ctx, raw)
	if e != nil {
		return out, e
	}
	if row.Kind != "oidc" || row.ProviderID == nil || row.ProviderAuthRevision == nil || row.AccountID == "" || row.TokenHash == "" {
		return out, ErrUnauthenticated
	}
	if err := condition.Check(row.Kind, identity.GVA(row.AccountID)); err != nil {
		return out, err
	}
	p, client, e := s.providers.Runtime(ctx, *row.ProviderID, s.callback(*row.ProviderID))
	if e != nil {
		return out, e
	}
	if !p.Enabled || p.AuthRevision != *row.ProviderAuthRevision {
		return out, ErrUnauthenticated
	}
	state, e := passwordauth.Random()
	if e != nil {
		return out, ErrUnavailable
	}
	redirect, e := client.LogoutURL(s.logoutRedirect(), state)
	if e != nil {
		if errors.Is(e, oidcclient.ErrInvalid) {
			return out, ErrUnifiedLogoutUnsupported
		}
		return out, ErrUnavailable
	}
	var issued, expires time.Time
	if unifiedLogoutTestHook != nil {
		unifiedLogoutTestHook(ctx)
	}
	e = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		now := unifiedLogoutClock().UTC()
		issued = canonicalLogoutTime(now)
		expires = issued.Add(unifiedLogoutStateTTL)
		cleanupLogoutStates(tx, now)
		var live identitystore.Session
		e := tx.Where("auth_profile=? AND token_hash=? AND kind='oidc' AND account_id=? AND provider_id=? AND provider_auth_revision=? AND expires_at>? AND absolute_expires_at>?", s.profile, row.TokenHash, row.AccountID, *row.ProviderID, *row.ProviderAuthRevision, now, now).Take(&live).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrUnauthenticated
		}
		if e != nil {
			return ErrUnavailable
		}
		var provider identitystore.Provider
		e = tx.Where("id=? AND enabled=TRUE AND auth_revision=?", p.ID, p.AuthRevision).Take(&provider).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrUnauthenticated
		}
		if e != nil {
			return ErrUnavailable
		}
		var liveAccounts int64
		if e := tx.Table("starter_accounts").Where("id=? AND enabled=TRUE AND deleted_at IS NULL", live.AccountID).Count(&liveAccounts).Error; e != nil {
			return ErrUnavailable
		}
		if liveAccounts != 1 {
			return ErrUnauthenticated
		}
		if e := tx.Where("auth_profile=? AND session_hash=? AND completed_at IS NULL", s.profile, live.TokenHash).Delete(&identitystore.LogoutState{}).Error; e != nil {
			return ErrUnavailable
		}
		created := identitystore.LogoutState{StateHash: passwordauth.Hash(state), AuthProfile: s.profile, ProviderID: provider.ID, ProviderAuthRevision: provider.AuthRevision, AccountID: live.AccountID, SessionHash: live.TokenHash, CreatedAt: issued, ExpiresAt: expires}
		if e := tx.Create(&created).Error; e != nil {
			return ErrUnavailable
		}
		return nil
	})
	if e != nil {
		return out, e
	}
	out = LogoutTarget{RedirectURL: redirect, State: state, IssuedAt: issued, ExpiresAt: expires}
	return out, nil
}

// CompleteUnifiedLogout atomically consumes a server-issued state row and
// deletes only the exact bound session. It never calls Authenticate/IdP network:
// after the IdP return it must work even when the IdP session is inactive or the
// account/provider was disabled. State/profile/expiry/binding are re-read in the
// locked transaction; concurrent starts/completions serialize with provider
// updates and session finalization. A state that expired, was consumed, belongs
// to another profile/session, or whose current session cookie no longer matches
// fails before mutating any session. A state whose bound session was already
// independently revoked is consumed as outcome=session-absent without creating
// a successful logout audit; callers must not report that as fresh success.
func (s *Service) CompleteUnifiedLogout(ctx context.Context, raw, state, stateCookie string) error {
	if s.mode == "local" || !opaque.MatchString(state) || !opaque.MatchString(stateCookie) || subtle.ConstantTimeCompare([]byte(state), []byte(stateCookie)) != 1 {
		return ErrLogoutStateUnavailable
	}
	hash := passwordauth.Hash(state)
	absentCommitted := false
	if unifiedLogoutTestHook != nil {
		unifiedLogoutTestHook(ctx)
	}
	e := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		now := unifiedLogoutClock()
		cleanupLogoutStates(tx, now)
		var st identitystore.LogoutState
		e := tx.Where("state_hash=? AND auth_profile=?", hash, s.profile).Take(&st).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrLogoutStateUnavailable
		}
		if e != nil {
			return ErrUnavailable
		}
		if st.CompletedAt != nil {
			return ErrLogoutStateConsumed
		}
		if !st.ExpiresAt.After(now) {
			return ErrLogoutStateUnavailable
		}
		if raw == "" {
			upd := tx.Model(&identitystore.LogoutState{}).Where("state_hash=? AND auth_profile=? AND provider_id=? AND provider_auth_revision=? AND account_id=? AND session_hash=? AND expires_at>? AND completed_at IS NULL", st.StateHash, s.profile, st.ProviderID, st.ProviderAuthRevision, st.AccountID, st.SessionHash, now).Updates(map[string]any{"completed_at": now, "outcome": "session-absent", "audit_event_id": nil})
			if upd.Error != nil {
				return ErrUnavailable
			}
			if upd.RowsAffected != 1 {
				return ErrLogoutStateConsumed
			}
			absentCommitted = true
			return nil
		}
		if !opaque.MatchString(raw) || subtle.ConstantTimeCompare([]byte(passwordauth.Hash(raw)), []byte(st.SessionHash)) != 1 {
			return ErrLogoutSessionMismatch
		}
		auditID := uuid.NewString()
		upd := tx.Model(&identitystore.LogoutState{}).Where("state_hash=? AND auth_profile=? AND provider_id=? AND provider_auth_revision=? AND account_id=? AND session_hash=? AND expires_at>? AND completed_at IS NULL", st.StateHash, s.profile, st.ProviderID, st.ProviderAuthRevision, st.AccountID, st.SessionHash, now).Updates(map[string]any{"completed_at": now, "outcome": "completed", "audit_event_id": auditID})
		if upd.Error != nil {
			return ErrUnavailable
		}
		if upd.RowsAffected != 1 {
			return ErrLogoutStateConsumed
		}
		del := tx.Where("auth_profile=? AND token_hash=? AND kind='oidc' AND account_id=? AND provider_id=? AND provider_auth_revision=? AND expires_at>? AND absolute_expires_at>?", s.profile, st.SessionHash, st.AccountID, st.ProviderID, st.ProviderAuthRevision, now, now).Delete(&identitystore.Session{})
		if del.Error != nil {
			return ErrUnavailable
		}
		if del.RowsAffected != 1 {
			return errLogoutSessionAbsent
		}
		row := identitystore.Session{TokenHash: st.SessionHash, AccountID: st.AccountID, Kind: "oidc", ProviderID: &st.ProviderID}
		if e := identityadmin.AuditEventWithID(externalContext(ctx, row), tx, auditID, "", "session.logout", st.AccountID, "oidc", "", nil, map[string]any{"scope": "unified", "providerId": st.ProviderID, "providerAuthRevision": st.ProviderAuthRevision}); e != nil {
			return ErrUnavailable
		}
		return nil
	})
	if errors.Is(e, errLogoutSessionAbsent) {
		if unifiedLogoutTestHook != nil {
			unifiedLogoutTestHook(ctx)
		}
		e = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
			now := unifiedLogoutClock()
			cleanupLogoutStates(tx, now)
			var st identitystore.LogoutState
			if err := tx.Where("state_hash=? AND auth_profile=?", hash, s.profile).Take(&st).Error; err != nil {
				if errors.Is(err, gorm.ErrRecordNotFound) {
					return ErrLogoutStateUnavailable
				}
				return ErrUnavailable
			}
			if st.CompletedAt != nil || !st.ExpiresAt.After(now) {
				return ErrLogoutStateConsumed
			}
			upd := tx.Model(&identitystore.LogoutState{}).Where("state_hash=? AND auth_profile=? AND provider_id=? AND provider_auth_revision=? AND account_id=? AND session_hash=? AND expires_at>? AND completed_at IS NULL", st.StateHash, s.profile, st.ProviderID, st.ProviderAuthRevision, st.AccountID, st.SessionHash, now).Updates(map[string]any{"completed_at": now, "outcome": "session-absent", "audit_event_id": nil})
			if upd.Error != nil {
				return ErrUnavailable
			}
			if upd.RowsAffected != 1 {
				return ErrLogoutStateConsumed
			}
			return nil
		})
		if e != nil {
			return e
		}
		return ErrLogoutSessionAbsent
	}
	if e != nil {
		return e
	}
	if absentCommitted {
		return ErrLogoutSessionAbsent
	}
	return nil
}
