package tunnel

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrDeviceAuthentication = errors.New("device authentication rejected")

// EnrollmentMaterial and DeviceCredential are one-time responses. Never log
// them; a lost response requires a versioned human rotation, never reissuance.
type EnrollmentMaterial struct {
	ControlOrigin string    `json:"controlOrigin"`
	TenantID      string    `json:"tenantId"`
	SiteID        string    `json:"siteId"`
	AgentID       string    `json:"agentId"`
	Generation    int64     `json:"generation"`
	Version       int64     `json:"version"`
	Token         string    `json:"token"`
	ExpiresAt     time.Time `json:"expiresAt"`
}
type DeviceCredential struct {
	AgentID    string `json:"agentId"`
	Generation int64  `json:"generation"`
	Secret     string `json:"secret"`
}

func randomToken() (string, error) {
	var b [32]byte
	if _, e := rand.Read(b[:]); e != nil {
		return "", errors.New("credential entropy unavailable")
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}
func tokenHash(kind, token string) string {
	h := sha256.Sum256([]byte("starter-tunnel/1\x00" + kind + "\x00" + token))
	return hex.EncodeToString(h[:])
}
func validToken(token string) bool {
	b, e := base64.RawURLEncoding.DecodeString(token)
	return e == nil && len(b) == 32 && base64.RawURLEncoding.EncodeToString(b) == token
}
func (s *Service) RotateAgent(ctx context.Context, tenant, id string, version int64) (EnrollmentMaterial, error) {
	secret, e := randomToken()
	if e != nil {
		return EnrollmentMaterial{}, e
	}
	var material EnrollmentMaterial
	e = s.mutate(ctx, tenant, "agents", id, "credential", version, func(tx *gorm.DB, d access.Decision, row Record, siteID string) (Change, error) {
		if !row.Enabled {
			return Change{}, ErrConflict
		}
		site, e := lockParent(tx, d, siteID, 0, true)
		if e != nil {
			return Change{}, e
		}
		var agent Agent
		if e = tx.Where("id = ?", id).Take(&agent).Error; e != nil {
			return Change{}, e
		}
		if e = tx.Where("agent_id = ?", id).Delete(&enrollment{}).Error; e != nil {
			return Change{}, e
		}
		now := time.Now().UTC()
		generation := agent.Generation + 1
		material = EnrollmentMaterial{ControlOrigin: s.options.ConsoleURL, TenantID: tenant, SiteID: site.ID, AgentID: id, Generation: generation, Version: row.Version + 1, Token: secret, ExpiresAt: now.Add(2 * time.Minute)}
		en := enrollment{TokenHash: tokenHash("enrollment", secret), TenantID: tenant, OwnerID: d.Principal().Subject, SiteID: site.ID, AgentID: id, Generation: generation, ExpiresAt: material.ExpiresAt, CreatedAt: now}
		if e = tx.Create(&en).Error; e != nil {
			return Change{}, e
		}
		e = updateRecord(tx, d, "agents", row, map[string]any{"generation": generation, "credential_hash": ""})
		return Change{Resource: "agents", ID: id, SiteID: siteID, Generation: agent.Generation, Version: row.Version}, e
	})
	if e != nil {
		return EnrollmentMaterial{}, e
	}
	return material, nil
}
func (s *Service) RevokeAgent(ctx context.Context, tenant, id string, version int64) error {
	return s.mutate(ctx, tenant, "agents", id, "credential", version, func(tx *gorm.DB, d access.Decision, row Record, siteID string) (Change, error) {
		var agent Agent
		if e := tx.Where("id = ?", id).Take(&agent).Error; e != nil {
			return Change{}, e
		}
		if e := tx.Where("agent_id = ?", id).Delete(&enrollment{}).Error; e != nil {
			return Change{}, e
		}
		e := updateRecord(tx, d, "agents", row, map[string]any{"generation": agent.Generation + 1, "credential_hash": ""})
		return Change{Resource: "agents", ID: id, SiteID: siteID, Generation: agent.Generation, Version: row.Version}, e
	})
}

// RegisterAgent is a separate machine operation. Its selectors only restrict
// an already-hashed single-use enrollment; they never create a Principal.
func (s *Service) RegisterAgent(ctx context.Context, tenant, siteID, agentID, token string) (DeviceCredential, error) {
	if !validToken(token) || !access.ValidTenant(tenant) {
		return DeviceCredential{}, ErrDeviceAuthentication
	}
	secret, e := randomToken()
	if e != nil {
		return DeviceCredential{}, e
	}
	var credential DeviceCredential
	e = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		// Same lock order as human mutations: site, agent, then enrollment.
		var site Site
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ? AND enabled = ? AND deleted = ?", siteID, tenant, true, false).Take(&site).Error; e != nil {
			return deviceError(e)
		}
		var agent Agent
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ? AND site_id = ? AND enabled = ? AND deleted = ?", agentID, tenant, siteID, true, false).Take(&agent).Error; e != nil {
			return deviceError(e)
		}
		if agent.CredentialHash != "" {
			return ErrDeviceAuthentication
		}
		var en enrollment
		if e := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("token_hash = ? AND tenant_id = ? AND site_id = ? AND agent_id = ? AND generation = ? AND consumed = ? AND expires_at > ?", tokenHash("enrollment", token), tenant, siteID, agentID, agent.Generation, false, time.Now().UTC()).Take(&en).Error; e != nil {
			return deviceError(e)
		}
		r := tx.Model(&enrollment{}).Where("token_hash = ? AND consumed = ? AND expires_at > ?", en.TokenHash, false, time.Now().UTC()).Update("consumed", true)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrDeviceAuthentication
		}
		r = tx.Model(&Agent{}).Where("id = ? AND version = ? AND generation = ? AND credential_hash = ?", agent.ID, agent.Version, agent.Generation, "").Updates(map[string]any{"credential_hash": tokenHash("device", secret), "version": agent.Version + 1, "updated_at": time.Now().UTC()})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrDeviceAuthentication
		}
		credential = DeviceCredential{AgentID: agent.ID, Generation: agent.Generation, Secret: secret}
		return writeAudit(tx, tenant, "agent:"+agent.ID, "agents.register", agent.ID)
	})
	if e != nil {
		return DeviceCredential{}, e
	}
	return credential, nil
}
func deviceError(e error) error {
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return ErrDeviceAuthentication
	}
	return e
}
func (s *Service) AuthenticateAgent(ctx context.Context, secret string) (AgentIdentity, error) {
	agent, _, err := s.authenticateRevision(ctx, secret)
	return agent, err
}

func (s *Service) authenticateRevision(ctx context.Context, secret string) (AgentIdentity, int64, error) {
	if !validToken(secret) {
		return AgentIdentity{}, 0, ErrDeviceAuthentication
	}
	var row struct {
		TenantID, SiteID, AgentID  string
		Generation, SafetyRevision int64
	}
	e := s.db.WithContext(ctx).Raw(`SELECT a.tenant_id,a.site_id,a.id AS agent_id,a.generation,s.safety_revision FROM starter_tunnel_agents a JOIN starter_tunnel_sites s ON s.id=a.site_id AND s.tenant_id=a.tenant_id WHERE a.credential_hash=? AND a.enabled=TRUE AND a.deleted=FALSE AND s.enabled=TRUE AND s.deleted=FALSE`, tokenHash("device", secret)).Take(&row).Error
	if e != nil {
		return AgentIdentity{}, 0, deviceError(e)
	}
	return AgentIdentity{TenantID: row.TenantID, SiteID: row.SiteID, AgentID: row.AgentID, Generation: row.Generation}, row.SafetyRevision, nil
}
