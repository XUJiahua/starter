// Package providers owns online OIDC configuration. No deployment-level trust
// policy or provider secret is readable or writable through a provider DTO.
package providers

import (
	"context"
	"crypto/hmac"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Only a trusted startup assembly in this package can provide the single
// deployment. The default service never delegates URL checks to the caller.
type fixedDeployment interface {
	providerID() string
	receiptPolicy() string
	saved(identitystore.Provider)
	discover(context.Context, string, oidcclient.Connection) (oidcclient.Metadata, string, error)
	runtime(context.Context, identitystore.Provider, oidcclient.Connection, string) (*oidcclient.Client, error)
	close()
}

type Service struct {
	fixed  fixedDeployment
	admin  *identityadmin.Service
	db     *gorm.DB
	vault  *identitystore.Vault
	policy oidchttp.Policy
	client *http.Client
	mu     sync.Mutex
	cache  map[string]*oidcclient.Client
}

func New(admin *identityadmin.Service, vault *identitystore.Vault, policy oidchttp.Policy) (*Service, error) {
	client, err := oidchttp.New(policy)
	if err != nil {
		return nil, err
	}
	return &Service{admin: admin, db: identitystore.Quiet(admin.DB()), vault: vault, policy: policy, client: client, cache: map[string]*oidcclient.Client{}}, nil
}
func (s *Service) HTTPClient() *http.Client { return s.client }
func (s *Service) receiptPolicy() string {
	if s.fixed != nil {
		return s.fixed.receiptPolicy()
	}
	return s.policy.Hash()
}
func (s *Service) Policy() oidchttp.Policy { return s.policy }
func (s *Service) require(ctx context.Context, db *gorm.DB, write bool) error {
	keys := []string{"platform.providers.read"}
	if write {
		keys = append(keys, "platform.providers.manage")
	}
	return s.admin.Require(ctx, db, "", keys...)
}
func actorID(ctx context.Context) (string, error) {
	p, err := identity.FromContext(ctx)
	if err != nil {
		return "", err
	}
	return access.SubjectUUID(p.Subject)
}
func validID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id
}
func text(value string, min, max int) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < min || utf8.RuneCountInString(value) > max || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func claim(value string) bool {
	if !text(value, 0, 100) {
		return false
	}
	if strings.ContainsAny(value, "/[]\x00") {
		return false
	}
	return true
}
func (s *Service) row(ctx context.Context, tx *gorm.DB, id string) (identitystore.Provider, error) {
	var p identitystore.Provider
	if !validID(id) {
		return p, access.ErrInvalid
	}
	if err := tx.WithContext(ctx).Where("id=?", id).Take(&p).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return p, access.ErrNotFound
		}
		return p, access.ErrUnavailable
	}
	return p, nil
}
func (s *Service) List(ctx context.Context) ([]identitystore.Provider, error) {
	out := []identitystore.Provider{}
	if err := s.require(ctx, s.db, false); err != nil {
		return out, err
	}
	if err := s.db.WithContext(ctx).Order("name,id").Find(&out).Error; err != nil {
		return out, access.ErrUnavailable
	}
	for i := range out {
		if err := public(&out[i]); err != nil {
			return nil, err
		}
	}
	return out, nil
}
func (s *Service) Get(ctx context.Context, id string) (identitystore.Provider, error) {
	if err := s.require(ctx, s.db, false); err != nil {
		return identitystore.Provider{}, err
	}
	p, err := s.row(ctx, s.db, id)
	if err == nil {
		err = public(&p)
	}
	return p, err
}
func (s *Service) connection(p identitystore.Provider) (oidcclient.Connection, error) {
	c := oidcclient.Connection{Issuer: p.Issuer, ClientID: p.ClientID, TokenAuthMethod: p.TokenAuthMethod}
	if err := json.Unmarshal([]byte(p.ScopesJSON), &c.Scopes); err != nil {
		return c, access.ErrUnavailable
	}
	if err := json.Unmarshal([]byte(p.SigningAlgsJSON), &c.SigningAlgs); err != nil {
		return c, access.ErrUnavailable
	}
	if err := json.Unmarshal([]byte(p.AuthParamsJSON), &c.AuthParams); err != nil {
		return c, access.ErrUnavailable
	}
	secret, err := s.vault.Open("provider-secret", p.ID+"\n"+p.Issuer, p.ClientSecretCipher)
	if err != nil {
		return c, access.ErrUnavailable
	}
	c.ClientSecret = string(secret)
	return c, nil
}

type TestInput struct {
	ID              string `json:"id"`
	ExpectedVersion int64  `json:"expectedVersion"`
	oidcclient.Connection
}
type CheckResult struct {
	CheckID            string    `json:"checkId"`
	ProviderID         string    `json:"providerId"`
	ExpiresAt          time.Time `json:"expiresAt"`
	SessionCheckMode   string    `json:"sessionCheckMode"`
	CredentialVerified bool      `json:"credentialVerified"`
	Scopes             []string  `json:"scopes"`
}
type candidate struct {
	Connection oidcclient.Connection `json:"connection"`
	Metadata   oidcclient.Metadata   `json:"metadata"`
	JWKS       string                `json:"jwks"`
}

func receiptOwner(id, actor, provider string) string { return id + "\n" + actor + "\n" + provider }
func (s *Service) Test(ctx context.Context, in TestInput) (CheckResult, error) {
	var out CheckResult
	if err := s.require(ctx, s.db, true); err != nil {
		return out, err
	}
	if s.vault == nil {
		return out, access.ErrUnavailable
	}
	actor, err := actorID(ctx)
	if err != nil {
		return out, err
	}
	c := in.Connection
	c.Defaults()
	if in.ID != "" {
		p, err := s.row(ctx, s.db, in.ID)
		if err != nil {
			return out, err
		}
		if p.Version != in.ExpectedVersion {
			return out, access.ErrConflict
		}
		if c.Issuer != p.Issuer {
			return out, access.Because("issuer_immutable", access.ErrInvalid)
		}
		if c.ClientSecret == "" {
			old, err := s.connection(p)
			if err != nil {
				return out, err
			}
			c.ClientSecret = old.ClientSecret
		}
	} else {
		if in.ExpectedVersion != 0 {
			return out, access.ErrInvalid
		}
		if s.fixed != nil {
			in.ID = s.fixed.providerID()
		} else {
			in.ID = uuid.NewString()
		}
	}
	var metadata oidcclient.Metadata
	var jwks string
	var checkErr error
	if s.fixed != nil {
		metadata, jwks, checkErr = s.fixed.discover(ctx, in.ID, c)
	} else {
		metadata, jwks, checkErr = oidcclient.Discover(ctx, c, s.client, s.policy.CheckURL)
	}
	if checkErr != nil {
		// Test failures are scrubbed governance events. Neither remote bodies nor
		// SDK errors (which can carry token responses) are persisted or returned.
		auditErr := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
			if err := s.require(ctx, tx, true); err != nil {
				return err
			}
			return identityadmin.Audit(ctx, tx, "", "provider.test", in.ID, "platform", "", nil, map[string]any{"passed": false})
		})
		if auditErr != nil {
			return out, auditErr
		}
		return out, discoveryReason(checkErr)
	}
	// Only an omitted scope list requests capability-based defaults. Explicit
	// administrator choices are preserved, including omission of offline_access.
	if len(in.Scopes) == 0 && metadata.IntrospectionEndpoint == "" {
		c.Scopes = append(c.Scopes, "offline_access")
	}
	id := uuid.NewString()
	raw, err := json.Marshal(candidate{c, metadata, jwks})
	if err != nil {
		return out, access.ErrInvalid
	}
	sealed, err := s.vault.Seal("provider-check", receiptOwner(id, actor, in.ID), raw)
	if err != nil {
		return out, access.ErrUnavailable
	}
	connectionRaw, _ := json.Marshal(c)
	mac, err := s.vault.MAC("provider-connection", connectionRaw)
	if err != nil {
		return out, access.ErrUnavailable
	}
	now := identitystore.Now()
	policyHash := s.receiptPolicy()
	if policyHash == "" {
		return out, access.ErrUnavailable
	}
	receipt := identitystore.ProviderCheck{ID: id, ActorAccountID: actor, CandidateProviderID: in.ID, ExpectedVersion: in.ExpectedVersion, CandidateHMAC: mac, CandidateCipher: sealed, SecretKeyID: s.vault.KeyID(), SSRFPolicyHash: policyHash, CheckedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
	err = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if err := s.require(ctx, tx, true); err != nil {
			return err
		}
		if in.ExpectedVersion > 0 {
			p, err := s.row(ctx, tx, in.ID)
			if err != nil {
				return err
			}
			if p.Version != in.ExpectedVersion {
				return access.ErrConflict
			}
		}
		if err := tx.Where("expires_at<=?", now).Delete(&identitystore.ProviderCheck{}).Error; err != nil {
			return err
		}
		if err := tx.Create(&receipt).Error; err != nil {
			return err
		}
		return identityadmin.Audit(ctx, tx, "", "provider.test", in.ID, "platform", "", nil, map[string]any{"passed": true, "credentialVerified": false})
	})
	if err != nil {
		return out, err
	}
	mode := "refresh"
	if metadata.IntrospectionEndpoint != "" {
		mode = "introspection"
	}
	return CheckResult{CheckID: id, ProviderID: in.ID, ExpiresAt: receipt.ExpiresAt, SessionCheckMode: mode, CredentialVerified: false, Scopes: c.Scopes}, nil
}

type SaveInput struct {
	ExpectedVersion    int64  `json:"expectedVersion"`
	CheckID            string `json:"checkId"`
	Name               string `json:"name"`
	AllowJIT           bool   `json:"allowJit"`
	DisplayNameClaim   string `json:"displayNameClaim"`
	EmailClaim         string `json:"emailClaim"`
	EmailVerifiedClaim string `json:"emailVerifiedClaim"`
	Reason             string `json:"reason"`
	// All submitted connection fields are compared against current storage when
	// no receipt is used. Empty secret on edit means keep; it never reads back.
	Connection *oidcclient.Connection `json:"connection,omitempty"`
}

// discoveryReason exposes only a fixed reason code, never remote bodies or SDK text.
func discoveryReason(err error) error {
	for _, r := range []struct {
		target error
		code   string
	}{{oidcclient.ErrConnection, "connection_invalid"}, {oidcclient.ErrIssuerPolicy, "issuer_policy"}, {oidcclient.ErrEndpointPolicy, "endpoint_policy"}, {oidcclient.ErrIssuerMismatch, "issuer_mismatch"}, {oidcclient.ErrUnreachable, "issuer_unreachable"}} {
		if errors.Is(err, r.target) {
			return access.Because(r.code, err)
		}
	}
	return err
}

func jsonString(v any) string { raw, _ := json.Marshal(v); return string(raw) }
func (s *Service) Save(ctx context.Context, id string, in SaveInput, enabling bool) (identitystore.Provider, error) {
	var out identitystore.Provider
	if !validID(id) || in.ExpectedVersion < 0 || !text(in.Name, 1, 100) || !text(in.Reason, 1, 500) || !claim(in.DisplayNameClaim) || !claim(in.EmailClaim) || !claim(in.EmailVerifiedClaim) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if err := s.require(ctx, tx, true); err != nil {
			return err
		}
		actor, err := actorID(ctx)
		if err != nil {
			return err
		}
		var old identitystore.Provider
		creating := in.ExpectedVersion == 0
		if !creating {
			old, err = s.row(ctx, tx, id)
			if err != nil {
				return err
			}
			if old.Version != in.ExpectedVersion {
				return access.ErrConflict
			}
		} else {
			var count int64
			if err := tx.Model(&identitystore.Provider{}).Where("id=?", id).Count(&count).Error; err != nil {
				return err
			}
			if count > 0 {
				return access.ErrConflict
			}
		}
		var checked candidate
		var submitted oidcclient.Connection
		if in.CheckID != "" {
			if !validID(in.CheckID) {
				return access.ErrInvalid
			}
			var receipt identitystore.ProviderCheck
			if err := tx.Where("id=? AND actor_account_id=? AND candidate_provider_id=? AND expected_version=? AND expires_at>?", in.CheckID, actor, id, in.ExpectedVersion, identitystore.Now()).Take(&receipt).Error; err != nil {
				return access.ErrConflict
			}
			if receipt.SSRFPolicyHash == "" || receipt.SSRFPolicyHash != s.receiptPolicy() {
				return access.ErrConflict
			}
			raw, err := s.vault.Open("provider-check", receiptOwner(receipt.ID, actor, id), receipt.CandidateCipher)
			if err != nil {
				return access.ErrConflict
			}
			if err := json.Unmarshal(raw, &checked); err != nil {
				return access.ErrConflict
			}
			submitted = checked.Connection
			if in.Connection != nil {
				submitted = *in.Connection
				submitted.Defaults()
				if submitted.ClientSecret == "" {
					submitted.ClientSecret = checked.Connection.ClientSecret
				}
			}
			expectedMAC, err := s.vault.MAC("provider-connection", []byte(jsonString(submitted)))
			if err != nil {
				return access.ErrUnavailable
			}
			if !hmac.Equal([]byte(expectedMAC), []byte(receipt.CandidateHMAC)) || jsonString(submitted) != jsonString(checked.Connection) {
				return access.ErrConflict
			}
		} else {
			if creating || enabling {
				return access.ErrConflict
			}
			current, err := s.connection(old)
			if err != nil {
				return err
			}
			submitted = current
			if in.Connection != nil {
				submitted = *in.Connection
				submitted.Defaults()
				if submitted.ClientSecret == "" {
					submitted.ClientSecret = current.ClientSecret
				}
			}
			if jsonString(submitted) != jsonString(current) {
				return access.ErrConflict
			}
		}
		if !creating && submitted.Issuer != old.Issuer {
			return access.ErrInvalid
		}
		if err := submitted.Validate(); err != nil {
			return err
		}

		now := identitystore.Now()
		out = old
		out.ID = id
		out.Name = in.Name
		out.AllowJIT = in.AllowJIT
		out.DisplayNameClaim = in.DisplayNameClaim
		out.EmailClaim = in.EmailClaim
		out.EmailVerifiedClaim = in.EmailVerifiedClaim
		out.Version = in.ExpectedVersion + 1
		out.UpdatedAt = now
		changed := creating
		if in.CheckID != "" {
			changed = creating || jsonString(submitted) != connectionSummary(s, old) || jsonString(checked.Metadata) != old.DiscoveryJSON
			out.Issuer = submitted.Issuer
			out.ClientID = submitted.ClientID
			out.TokenAuthMethod = submitted.TokenAuthMethod
			out.ScopesJSON = jsonString(submitted.Scopes)
			out.SigningAlgsJSON = jsonString(submitted.SigningAlgs)
			out.AuthParamsJSON = jsonString(submitted.AuthParams)
			sealed, err := s.vault.Seal("provider-secret", id+"\n"+out.Issuer, []byte(submitted.ClientSecret))
			if err != nil {
				return access.ErrUnavailable
			}
			out.ClientSecretCipher = sealed
			out.SecretKeyID = s.vault.KeyID()
			out.LastCheckedAt = now
			out.DiscoveryJSON = jsonString(checked.Metadata)
			out.JWKSJSON = checked.JWKS
			out.SessionCheckMode = "refresh"
			out.IntrospectionEndpoint = nil
			if checked.Metadata.IntrospectionEndpoint != "" {
				out.SessionCheckMode = "introspection"
				out.IntrospectionEndpoint = &checked.Metadata.IntrospectionEndpoint
			}
		}
		if creating {
			out.Enabled = true
			out.AuthRevision = 1
			out.CreatedBy = actor
			out.CreatedAt = now
		} else if changed {
			out.AuthRevision = old.AuthRevision + 1
		}
		if enabling {
			out.Enabled = true
		}
		if changed || enabling {
			out.RenewalStatus = "unverified"
			out.RenewalObservedAt = nil
		}
		if creating {
			if err := tx.Create(&out).Error; err != nil {
				return access.ErrConflict
			}
		} else {
			if err := tx.Model(&identitystore.Provider{}).Where("id=? AND version=?", id, old.Version).Select("*").Updates(&out).Error; err != nil {
				return access.ErrConflict
			}
		}
		// Metadata-only changes invalidate waiting flows, but do not revoke sessions.
		if err := tx.Where("provider_id=?", id).Delete(&identitystore.Flow{}).Error; err != nil {
			return err
		}
		if changed || enabling {
			if err := tx.Where("provider_id=?", id).Delete(&identitystore.Session{}).Error; err != nil {
				return err
			}
		}
		if err := s.admin.Protect(tx); err != nil {
			return err
		}
		if in.CheckID != "" {
			result := tx.Where("id=? AND actor_account_id=?", in.CheckID, actor).Delete(&identitystore.ProviderCheck{})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return access.ErrConflict
			}
		}
		action := "provider.update"
		if creating {
			action = "provider.create"
		}
		if enabling {
			action = "provider.enable"
		}
		if err := identityadmin.Audit(ctx, tx, "", action, id, "platform", in.Reason, map[string]any{"name": old.Name, "enabled": old.Enabled, "version": old.Version}, map[string]any{"name": out.Name, "issuer": out.Issuer, "enabled": out.Enabled, "allowJit": out.AllowJIT, "authRevision": out.AuthRevision, "connectionChanged": changed, "secretConfigured": true}); err != nil {
			return err
		}
		if err := public(&out); err != nil {
			return err
		}
		return nil
	})
	if err != nil {
		return identitystore.Provider{}, err
	}
	if s.fixed != nil {
		s.fixed.saved(out)
	}
	return out, nil
}
func connectionSummary(s *Service, p identitystore.Provider) string {
	if p.ID == "" {
		return ""
	}
	c, err := s.connection(p)
	if err != nil {
		return ""
	}
	return jsonString(c)
}

type StateInput struct {
	Version int64  `json:"version"`
	Reason  string `json:"reason"`
}

func (s *Service) Disable(ctx context.Context, id string, in StateInput) error {
	if !validID(id) || in.Version < 1 || !text(in.Reason, 1, 500) {
		return access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if err := s.require(ctx, tx, true); err != nil {
			return err
		}
		p, err := s.row(ctx, tx, id)
		if err != nil {
			return err
		}
		if p.Version != in.Version {
			return access.ErrConflict
		}
		if err := tx.Model(&identitystore.Provider{}).Where("id=? AND version=?", id, p.Version).Updates(map[string]any{"enabled": false, "version": p.Version + 1, "updated_at": identitystore.Now()}).Error; err != nil {
			return err
		}
		if err := tx.Where("provider_id=?", id).Delete(&identitystore.Session{}).Error; err != nil {
			return err
		}
		if err := tx.Where("provider_id=?", id).Delete(&identitystore.Flow{}).Error; err != nil {
			return err
		}
		if err := s.admin.Protect(tx); err != nil {
			return err
		}
		return identityadmin.Audit(ctx, tx, "", "provider.disable", id, "platform", in.Reason, map[string]any{"enabled": p.Enabled}, map[string]any{"enabled": false})
	})
	if err == nil && s.fixed != nil && id == s.fixed.providerID() {
		s.fixed.close()
	}
	return err
}

// Runtime reads the current row on EVERY authentication boundary. It never
// caches enabled/auth_revision or accepts a provider ID in place of issuer/sub.
func (s *Service) Runtime(ctx context.Context, id, callback string) (identitystore.Provider, *oidcclient.Client, error) {
	p, err := s.row(ctx, s.db, id)
	if err != nil {
		return p, nil, err
	}
	if !p.Enabled {
		if s.fixed != nil && p.ID == s.fixed.providerID() {
			s.fixed.close()
		}
		return p, nil, identity.ErrUnauthenticated
	}
	if s.fixed != nil {
		c, err := s.connection(p)
		if err != nil {
			return p, nil, err
		}
		client, err := s.fixed.runtime(ctx, p, c, callback)
		return p, client, err
	}
	key := p.ID + "/" + jsonString(p.AuthRevision)
	s.mu.Lock()
	defer s.mu.Unlock()
	if client := s.cache[key]; client != nil {
		return p, client, nil
	}
	c, err := s.connection(p)
	if err != nil {
		return p, nil, err
	}
	var m oidcclient.Metadata
	if err := json.Unmarshal([]byte(p.DiscoveryJSON), &m); err != nil {
		return p, nil, access.ErrUnavailable
	}
	client, err := oidcclient.New(context.WithoutCancel(ctx), c, m, s.client, callback)
	if err != nil {
		return p, nil, err
	}
	if len(s.cache) >= 64 {
		for k := range s.cache {
			delete(s.cache, k)
			break
		}
	}
	s.cache[key] = client
	return p, client, nil
}

func public(p *identitystore.Provider) error {
	p.SecretConfigured = p.ClientSecretCipher != ""
	if json.Unmarshal([]byte(p.ScopesJSON), &p.Scopes) != nil || json.Unmarshal([]byte(p.SigningAlgsJSON), &p.SigningAlgs) != nil || json.Unmarshal([]byte(p.AuthParamsJSON), &p.AuthParams) != nil {
		return access.ErrUnavailable
	}
	return nil
}
