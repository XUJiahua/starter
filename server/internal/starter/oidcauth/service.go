// Package oidcauth joins validated external proof to Starter access records.
// Protocol exchanges and token validation belong to oidcclient's mature SDKs.
package oidcauth

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"net/url"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/oidcclient"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/XUJiahua/starter/server/internal/starter/providers"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"golang.org/x/oauth2"
	"gorm.io/gorm"
)

var ErrUnauthenticated = identity.ErrUnauthenticated
var ErrUnavailable = oidcclient.ErrUnavailable
var opaque = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)

type Options struct {
	Admin         *identityadmin.Service
	Providers     *providers.Service
	Vault         *identitystore.Vault
	Mode          string
	PublicBaseURL string
	TTL           time.Duration
	Maximum       time.Duration
}
type Service struct {
	db           *gorm.DB
	admin        *identityadmin.Service
	providers    *providers.Service
	vault        *identitystore.Vault
	mode, base   string
	profile      string
	ttl, maximum time.Duration
}

func New(in Options) (*Service, error) {
	// One fixed cookie/session profile. The auth_profile column is retained and
	// always "standard"; browsers already isolate the console and application hosts.
	profile := "standard"
	if in.TTL == 0 {
		in.TTL = 15 * time.Minute
	}
	if in.Maximum == 0 {
		in.Maximum = 8 * time.Hour
	}
	if in.TTL < time.Minute || in.TTL > time.Hour || in.Maximum < in.TTL || in.Maximum > 24*time.Hour || in.Admin == nil || in.Providers == nil || in.Mode != "local" && in.Vault == nil {
		return nil, access.ErrInvalid
	}
	if in.Mode == "local" && in.PublicBaseURL == "" {
		return &Service{db: identitystore.Quiet(in.Admin.DB()), admin: in.Admin, providers: in.Providers, vault: in.Vault, mode: in.Mode, ttl: in.TTL, maximum: in.Maximum, profile: profile}, nil
	}
	u, e := url.Parse(in.PublicBaseURL)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || strings.HasSuffix(in.PublicBaseURL, "/") {
		return nil, access.ErrInvalid
	}
	if u.Scheme != "https" && !(in.Providers.Policy().Development && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		return nil, access.ErrInvalid
	}
	if in.Mode != "local" && in.Mode != "mixed" && in.Mode != "oidc" {
		return nil, access.ErrInvalid
	}
	return &Service{db: identitystore.Quiet(in.Admin.DB()), admin: in.Admin, providers: in.Providers, vault: in.Vault, mode: in.Mode, base: in.PublicBaseURL, ttl: in.TTL, maximum: in.Maximum, profile: profile}, nil
}
func (s *Service) callback(id string) string {
	return s.base + "/starter/auth/oidc/" + id + "/callback"
}

type ProviderInfo struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	LoginURL string `json:"loginUrl"`
}

func (s *Service) List(ctx context.Context) ([]ProviderInfo, error) {
	out := []ProviderInfo{}
	if s.mode == "local" {
		return out, nil
	}
	var rows []identitystore.Provider
	if e := s.db.WithContext(ctx).Where("enabled=TRUE").Order("name,id").Find(&rows).Error; e != nil {
		return out, ErrUnavailable
	}
	for _, p := range rows {
		out = append(out, ProviderInfo{p.ID, p.Name, s.base + "/starter/auth/oidc/" + p.ID + "/login"})
	}
	return out, nil
}

type StartResult struct {
	State            string    `json:"-"`
	AuthorizationURL string    `json:"authorizationUrl"`
	ExpiresAt        time.Time `json:"expiresAt"`
}

func (s *Service) Start(ctx context.Context, providerID, purpose, password string) (StartResult, error) {
	var out StartResult
	if s.mode == "local" || purpose != "login" && purpose != "link" || purpose == "link" && s.mode != "mixed" {
		return out, ErrUnauthenticated
	}
	p, client, e := s.providers.Runtime(ctx, providerID, s.callback(providerID))
	if e != nil {
		return out, e
	}
	state, e := passwordauth.Random()
	if e != nil {
		return out, ErrUnavailable
	}
	nonce, e := passwordauth.Random()
	if e != nil {
		return out, ErrUnavailable
	}
	now := identitystore.Now()
	flow := identitystore.Flow{AuthProfile: s.profile, StateHash: passwordauth.Hash(state), ProviderID: p.ID, ProviderVersion: p.Version, Nonce: nonce, Verifier: oauth2.GenerateVerifier(), Purpose: purpose, ExpiresAt: now.Add(5 * time.Minute)}
	var credential identitystore.PasswordCredential
	if purpose == "link" {
		info := identity.Authentication(ctx)
		principal, e := identity.FromContext(ctx)
		if e != nil || info.Kind != "local" {
			return out, ErrUnauthenticated
		}
		id, e := access.SubjectUUID(principal.Subject)
		if e != nil {
			return out, ErrUnauthenticated
		}
		if e = s.db.WithContext(ctx).Where("account_id=? AND must_change=FALSE", id).Take(&credential).Error; e != nil {
			return out, ErrUnauthenticated
		}
		if len(password) < 12 || len(password) > 72 || bcrypt.CompareHashAndPassword([]byte(credential.PasswordHash), []byte(password)) != nil {
			return out, passwordauth.ErrInvalidCurrentPassword
		}
		flow.InitiatorAccountID = &id
		flow.InitiatorSessionHash = &info.SessionHash
		flow.InitiatorCredentialVersion = &credential.Version
		flow.ReauthenticatedAt = &now
	}
	e = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if e := s.checkProvider(tx, p, false); e != nil {
			return e
		}
		if purpose == "link" {
			if e := s.checkInitiator(ctx, tx, flow); e != nil {
				return e
			}
		}
		if e := tx.Where("expires_at<=?", now).Delete(&identitystore.Flow{}).Error; e != nil {
			return e
		}
		return tx.Create(&flow).Error
	})
	if e != nil {
		return out, e
	}
	return StartResult{state, client.AuthorizationURL(state, nonce, flow.Verifier), flow.ExpiresAt}, nil
}
func (s *Service) checkProvider(tx *gorm.DB, p identitystore.Provider, authOnly bool) error {
	var count int64
	q := tx.Model(&identitystore.Provider{}).Where("id=? AND issuer=? AND enabled=TRUE AND auth_revision=?", p.ID, p.Issuer, p.AuthRevision)
	if !authOnly {
		q = q.Where("version=?", p.Version)
	}
	if e := q.Count(&count).Error; e != nil {
		return ErrUnavailable
	}
	if count != 1 {
		return ErrUnauthenticated
	}
	return nil
}
func (s *Service) checkInitiator(ctx context.Context, tx *gorm.DB, f identitystore.Flow) error {
	if f.Purpose != "link" || f.InitiatorAccountID == nil || f.InitiatorSessionHash == nil || f.InitiatorCredentialVersion == nil || f.ReauthenticatedAt == nil || f.ReauthenticatedAt.Before(identitystore.Now().Add(-5*time.Minute)) {
		return ErrUnauthenticated
	}
	info := identity.Authentication(ctx)
	principal, e := identity.FromContext(ctx)
	if e != nil || info.Kind != "local" || info.SessionHash != *f.InitiatorSessionHash || principal.Subject != identity.GVA(*f.InitiatorAccountID).Subject {
		return ErrUnauthenticated
	}
	var count int64
	e = tx.Raw(`SELECT COUNT(*) FROM starter_sessions s JOIN starter_accounts a ON a.id=s.account_id AND a.enabled=TRUE AND a.deleted_at IS NULL JOIN starter_password_credentials c ON c.account_id=a.id AND c.must_change=FALSE WHERE s.token_hash=? AND s.account_id=? AND s.kind='local' AND s.expires_at>? AND c.version=?`, *f.InitiatorSessionHash, *f.InitiatorAccountID, identitystore.Now(), *f.InitiatorCredentialVersion).Scan(&count).Error
	if e != nil {
		return ErrUnavailable
	}
	if count != 1 {
		return ErrUnauthenticated
	}
	return nil
}

// checkWaitingInitiator is the callback's DB-only recheck. The browser confirms
// the original local session again at Complete; a GET callback cannot supply it.
func (s *Service) checkWaitingInitiator(tx *gorm.DB, f identitystore.Flow) error {
	if f.Purpose != "link" {
		return nil
	}
	if f.InitiatorAccountID == nil || f.InitiatorSessionHash == nil {
		return ErrUnauthenticated
	}
	c := identity.WithAuthentication(identity.WithPrincipal(context.Background(), identity.GVA(*f.InitiatorAccountID)), identity.AuthenticationInfo{Kind: "local", SessionHash: *f.InitiatorSessionHash})
	return s.checkInitiator(c, tx, f)
}

type CallbackResult struct {
	Token             string
	AbsoluteExpiresAt time.Time
	LinkPending       bool
}
type linkProof struct {
	Subject            string
	DisplayName, Email *string
	EmailVerified      *bool
	AuthRevision       int64
	VerifiedAt         time.Time
}

func snapshot(p identitystore.Provider, proof oidcclient.Proof) linkProof {
	get := func(key string, max int) *string {
		if key == "" {
			return nil
		}
		var v string
		if e := json.Unmarshal(proof.Claims[key], &v); e != nil || !utf8.ValidString(v) {
			return nil
		}
		v = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, v))
		r := []rune(v)
		if len(r) > max {
			v = string(r[:max])
		}
		if v == "" {
			return nil
		}
		return &v
	}
	var verified *bool
	if raw, ok := proof.Claims[p.EmailVerifiedClaim]; ok {
		var v bool
		if json.Unmarshal(raw, &v) == nil {
			verified = &v
		}
	}
	return linkProof{proof.Subject, get(p.DisplayNameClaim, 100), get(p.EmailClaim, 320), verified, p.AuthRevision, identitystore.Now()}
}
func (s *Service) abandon(ctx context.Context, hash string) {
	_ = s.db.WithContext(ctx).Where("auth_profile=?", s.profile).Where("state_hash=?", hash).Delete(&identitystore.Flow{}).Error
}
func (s *Service) Callback(ctx context.Context, providerID, state, cookie, code string) (CallbackResult, error) {
	var out CallbackResult
	if s.mode == "local" || !opaque.MatchString(state) || subtle.ConstantTimeCompare([]byte(state), []byte(cookie)) != 1 || code == "" || len(code) > 8192 {
		return out, ErrUnauthenticated
	}
	hash := passwordauth.Hash(state)
	var flow identitystore.Flow
	// Consume the code exchange once, while retaining the row as a revocation
	// sentinel. Deleting first then recreating would resurrect a disabled flow.
	e := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if e := tx.Where("auth_profile=?", s.profile).Where("state_hash=? AND provider_id=? AND expires_at>? AND verifier<>'' AND callback_verified_at IS NULL", hash, providerID, identitystore.Now()).Take(&flow).Error; e != nil {
			return ErrUnauthenticated
		}
		return tx.Model(&identitystore.Flow{}).Where("state_hash=? AND verifier=?", hash, flow.Verifier).Update("verifier", "").Error
	})
	if e != nil {
		return out, e
	}
	succeeded := false
	defer func() {
		if !succeeded {
			s.abandon(ctx, hash)
		}
	}()
	p, client, e := s.providers.Runtime(ctx, providerID, s.callback(providerID))
	if e != nil {
		return out, e
	}
	if p.Version != flow.ProviderVersion {
		return out, ErrUnauthenticated
	}
	token, e := client.Exchange(ctx, code, flow.Verifier)
	if e != nil {
		return out, e
	}
	proof, e := client.Verify(ctx, token, "", flow.Nonce, false)
	if e != nil {
		return out, e
	}
	if p.SessionCheckMode == "introspection" {
		expiry, e := client.Introspect(ctx, token.AccessToken, proof.Subject)
		if e != nil {
			return out, e
		}
		if !expiry.IsZero() && (token.Expiry.IsZero() || expiry.Before(token.Expiry)) {
			token.Expiry = expiry
		}
	}
	if flow.Purpose == "link" {
		data, e := json.Marshal(snapshot(p, proof))
		if e != nil {
			return out, ErrUnavailable
		}
		sealed, e := s.vault.Seal("link-proof", hash+"\n"+p.ID, data)
		if e != nil {
			return out, ErrUnavailable
		}
		e = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
			if e := s.checkProvider(tx, p, false); e != nil {
				return e
			}
			if e := s.checkWaitingInitiator(tx, flow); e != nil {
				return e
			}
			result := tx.Model(&identitystore.Flow{}).Where("state_hash=? AND provider_version=? AND verifier='' AND callback_verified_at IS NULL AND expires_at>?", hash, p.Version, identitystore.Now()).Updates(map[string]any{"callback_verified_at": identitystore.Now(), "link_proof_cipher": sealed})
			if result.Error != nil {
				return ErrUnavailable
			}
			if result.RowsAffected != 1 {
				return ErrUnauthenticated
			}
			return nil
		})
		if e != nil {
			return out, e
		}
		succeeded = true
		return CallbackResult{LinkPending: true}, nil
	}
	raw, e := passwordauth.Random()
	if e != nil {
		return out, ErrUnavailable
	}
	e = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if e := s.checkProvider(tx, p, false); e != nil {
			return e
		}
		var current identitystore.Flow
		if e := tx.Where("auth_profile=?", s.profile).Where("state_hash=? AND purpose='login' AND verifier='' AND callback_verified_at IS NULL AND expires_at>?", hash, identitystore.Now()).Take(&current).Error; e != nil {
			return ErrUnauthenticated
		}
		if e := tx.Where("state_hash=?", hash).Delete(&identitystore.Flow{}).Error; e != nil {
			return e
		}
		var external identitystore.ExternalIdentity
		e := tx.Where("issuer=? AND external_subject=?", p.Issuer, proof.Subject).Take(&external).Error
		fresh := errors.Is(e, gorm.ErrRecordNotFound)
		if e != nil && !fresh {
			return ErrUnavailable
		}
		var account identitystore.Account
		now := identitystore.Now()
		snap := snapshot(p, proof)
		if fresh {
			if !p.AllowJIT {
				return ErrUnauthenticated
			}
			account = identitystore.Account{ID: uuid.NewString(), Enabled: true, Version: 1, PlatformAssignmentVersion: 1, CreatedAt: now, UpdatedAt: now}
			if e := tx.Create(&account).Error; e != nil {
				return e
			}
			external = identitystore.ExternalIdentity{ID: uuid.NewString(), AccountID: &account.ID, ProviderID: p.ID, Issuer: p.Issuer, ExternalSubject: proof.Subject, LinkState: "bound", Version: 1, CreatedAt: now, LinkedAt: now}
		} else {
			if external.LinkState != "bound" || external.AccountID == nil || external.ProviderID != p.ID {
				return ErrUnauthenticated
			}
			if e := tx.Where("id=? AND enabled=TRUE AND deleted_at IS NULL", *external.AccountID).Take(&account).Error; e != nil {
				return ErrUnauthenticated
			}
		}
		applySnapshot(&external, snap)
		if fresh {
			e = tx.Create(&external).Error
		} else {
			e = tx.Model(&external).Select("*").Updates(&external).Error
		}
		if e != nil {
			return e
		}
		if e := identityadmin.ProjectProfile(tx, account.ID); e != nil {
			return e
		}
		row, e := s.newSession(raw, p, external, token, proof, flow.Nonce)
		if e != nil {
			return e
		}
		if e := tx.Create(&row).Error; e != nil {
			return e
		}
		authctx := externalContext(ctx, row)
		if p.SessionCheckMode == "refresh" {
			status := "unavailable"
			if row.RefreshCipher != nil {
				status = "available"
			}
			// Same identity lock and transaction as login; configuration changes
			// invalidate flows and reset this informational observation.
			if e := tx.Model(&identitystore.Provider{}).Where("id=? AND auth_revision=?", p.ID, p.AuthRevision).Updates(map[string]any{"renewal_status": status, "renewal_observed_at": now}).Error; e != nil {
				return e
			}
			if e := identityadmin.Audit(authctx, tx, "", "provider.renewal_observed", p.ID, "oidc", "", nil, map[string]any{"status": status, "authRevision": p.AuthRevision}); e != nil {
				return e
			}
		}
		if fresh {
			if e := identityadmin.Audit(authctx, tx, "", "account.jit", account.ID, "oidc", "", nil, map[string]any{"providerId": p.ID, "bare": true}); e != nil {
				return e
			}
		}
		if e := identityadmin.Audit(authctx, tx, "", "session.login", account.ID, "oidc", "", nil, map[string]any{"providerId": p.ID, "mode": p.SessionCheckMode}); e != nil {
			return e
		}
		out = CallbackResult{Token: raw, AbsoluteExpiresAt: row.AbsoluteExpiresAt}
		return nil
	})
	if e != nil {
		return CallbackResult{}, e
	}
	succeeded = true
	return out, nil
}
func applySnapshot(i *identitystore.ExternalIdentity, p linkProof) {
	i.ExternalDisplayName = p.DisplayName
	i.ExternalEmail = p.Email
	i.ExternalEmailVerified = p.EmailVerified
	i.ProfileSeenAt = &p.VerifiedAt
	i.AuthenticatedAt = &p.VerifiedAt
	i.AuthenticatedAuthRevision = &p.AuthRevision
	i.Version++
}
func sessionOwner(row identitystore.Session) string {
	if row.ProviderID == nil || row.ExternalIdentityID == nil {
		return ""
	}
	return row.TokenHash + "\n" + *row.ProviderID + "\n" + *row.ExternalIdentityID
}
func minTime(values ...time.Time) time.Time {
	var out time.Time
	for _, t := range values {
		if !t.IsZero() && (out.IsZero() || t.Before(out)) {
			out = t
		}
	}
	return out.UTC().Truncate(time.Microsecond)
}
func (s *Service) newSession(raw string, p identitystore.Provider, i identitystore.ExternalIdentity, token *oauth2.Token, proof oidcclient.Proof, nonce string) (identitystore.Session, error) {
	now := identitystore.Now()
	row := identitystore.Session{AuthProfile: s.profile, TokenHash: passwordauth.Hash(raw), AccountID: *i.AccountID, Kind: "oidc", ProviderID: &p.ID, ExternalIdentityID: &i.ID, ProviderAuthRevision: &p.AuthRevision, OIDCCheckMode: &p.SessionCheckMode, OIDCNonce: &nonce, OriginalAuthTime: proof.AuthTime, Version: 1, CreatedAt: now, AbsoluteExpiresAt: now.Add(s.maximum)}
	row.ExpiresAt = minTime(now.Add(s.ttl), token.Expiry, proof.Expiry, row.AbsoluteExpiresAt)
	if !row.ExpiresAt.After(now) {
		return row, ErrUnauthenticated
	}
	if p.SessionCheckMode == "introspection" {
		row.AbsoluteExpiresAt = row.ExpiresAt
	}
	sealed, e := s.vault.Seal("oidc-access", sessionOwner(row), []byte(token.AccessToken))
	if e != nil {
		return row, ErrUnavailable
	}
	row.AccessCipher = &sealed
	if p.SessionCheckMode == "refresh" && token.RefreshToken != "" {
		sealed, e := s.vault.Seal("oidc-refresh", sessionOwner(row), []byte(token.RefreshToken))
		if e != nil {
			return row, ErrUnavailable
		}
		row.RefreshCipher = &sealed
	}
	return row, nil
}
func externalContext(ctx context.Context, row identitystore.Session) context.Context {
	return identity.WithAuthentication(identity.WithPrincipal(ctx, identity.GVA(row.AccountID)), identity.AuthenticationInfo{Kind: "oidc", SessionHash: row.TokenHash})
}
func (s *Service) Complete(ctx context.Context, state string) error {
	if s.mode != "mixed" || !opaque.MatchString(state) {
		return ErrUnauthenticated
	}
	hash := passwordauth.Hash(state)
	return identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		var f identitystore.Flow
		if e := tx.Where("auth_profile=?", s.profile).Where("state_hash=? AND purpose='link' AND callback_verified_at IS NOT NULL AND link_proof_cipher IS NOT NULL AND expires_at>?", hash, identitystore.Now()).Take(&f).Error; e != nil {
			return ErrUnauthenticated
		}
		if e := s.checkInitiator(ctx, tx, f); e != nil {
			return e
		}
		var p identitystore.Provider
		if e := tx.Where("id=? AND version=? AND enabled=TRUE", f.ProviderID, f.ProviderVersion).Take(&p).Error; e != nil {
			return ErrUnauthenticated
		}
		data, e := s.vault.Open("link-proof", hash+"\n"+p.ID, *f.LinkProofCipher)
		if e != nil {
			return ErrUnauthenticated
		}
		var proof linkProof
		if json.Unmarshal(data, &proof) != nil || proof.AuthRevision != p.AuthRevision || proof.VerifiedAt.Before(identitystore.Now().Add(-5*time.Minute)) {
			return ErrUnauthenticated
		}
		var i identitystore.ExternalIdentity
		e = tx.Where("issuer=? AND external_subject=?", p.Issuer, proof.Subject).Take(&i).Error
		fresh := errors.Is(e, gorm.ErrRecordNotFound)
		if e != nil && !fresh {
			return ErrUnavailable
		}
		if !fresh && i.LinkState == "bound" && (i.AccountID == nil || *i.AccountID != *f.InitiatorAccountID) {
			return access.Because("identity_already_linked", access.ErrConflict)
		}
		now := identitystore.Now()
		if fresh {
			i = identitystore.ExternalIdentity{ID: uuid.NewString(), ProviderID: p.ID, Issuer: p.Issuer, ExternalSubject: proof.Subject, Version: 1, CreatedAt: now}
		}
		i.AccountID = f.InitiatorAccountID
		i.LinkState = "bound"
		i.UnlinkedAt = nil
		i.LinkedAt = now
		applySnapshot(&i, proof)
		if fresh {
			e = tx.Create(&i).Error
		} else {
			e = tx.Model(&i).Select("*").Updates(&i).Error
		}
		if e != nil {
			return e
		}
		if e := identityadmin.ProjectProfile(tx, *i.AccountID); e != nil {
			return e
		}
		if e := tx.Where("state_hash=?", hash).Delete(&identitystore.Flow{}).Error; e != nil {
			return e
		}
		return identityadmin.Audit(ctx, tx, "", "identity.link", i.ID, "self", "", nil, map[string]any{"providerId": p.ID})
	})
}
