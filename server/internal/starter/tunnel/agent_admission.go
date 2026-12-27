package tunnel

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrAdmissionChanged = errors.New("agent verification changed; inspect current status")
var ErrNoTargets = errors.New("no enabled targets to verify")

type VerifyInput struct {
	AgentVersion    int64 `json:"agentVersion"`
	ApprovalVersion int64 `json:"approvalVersion"`
}

// All fields here are server-owned. No partial target collection, URL, owner,
// config hash or connection nonce is accepted from a verification request.
type approvalCapture struct {
	Agent                                  Agent
	SiteRevision                           int64
	Targets                                []Application
	TargetsHash, AuthorityVersion, ActorID string
	ApprovalVersion                        int64
	CatalogRevision                        int64
}

type safetyTarget struct {
	ID, TenantID, OwnerID, SiteID, TargetURL, PublicHost string
	EntryID                                              *string
	RoutingRevision                                      int64
}

func targetSetHash(apps []Application) string {
	rows := make([]safetyTarget, 0, len(apps))
	for _, a := range apps {
		rows = append(rows, safetyTarget{a.ID, a.TenantID, a.OwnerID, a.SiteID, a.TargetURL, a.PublicHost, a.EntryID, a.RoutingRevision})
	}
	return digestJSON(rows)
}

// Governance first, then parent, agent, complete ordered appset and approval.
// The transaction contains no network work or connection mutex callbacks.
func (s *Service) captureApprovalTx(ctx context.Context, tx *gorm.DB, tenant, id string, input VerifyInput) (approvalCapture, error) {
	var out approvalCapture
	d, err := permission(ctx, tx, tenant, "agents", "verify")
	if err != nil {
		return out, err
	}
	if err := s.checkCatalog(ctx, tx); err != nil {
		return out, err
	}
	out.CatalogRevision, _, _ = s.catalogPin()
	if input.AgentVersion < 1 || input.ApprovalVersion < 0 {
		return out, ErrInvalid
	}
	var ancestry struct{ SiteID string }
	if err = scopedResource(tx, d, "agents").Select("site_id").Where("id = ?", id).Take(&ancestry).Error; err != nil {
		return out, notFound(err)
	}
	site, err := lockParent(tx, d, ancestry.SiteID, 0, true)
	if err != nil {
		return out, err
	}
	if err = scopedResource(tx, d, "agents").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND enabled = ? AND credential_hash <> ?", id, true, "").Take(&out.Agent).Error; err != nil {
		return out, notFound(err)
	}
	if out.Agent.Version != input.AgentVersion {
		return out, ErrConflict
	}
	// Read the complete safety set, then require the SAME Decision to see every
	// row. Refusal never returns another owner's target or identity to the caller.
	if err = tx.Where("tenant_id = ? AND site_id = ? AND enabled = ? AND deleted = ?", tenant, site.ID, true, false).Order("id").Limit(agentmeta.MaxTargets + 1).Clauses(clause.Locking{Strength: "UPDATE"}).Find(&out.Targets).Error; err != nil {
		return out, err
	}
	if len(out.Targets) > agentmeta.MaxTargets {
		return out, ErrCapacity
	}
	if len(out.Targets) == 0 {
		return out, ErrNoTargets
	}
	var visible int64
	if err = scopedResource(tx, d, "applications").Where("site_id = ? AND enabled = ?", site.ID, true).Count(&visible).Error; err != nil {
		return out, err
	}
	if visible != int64(len(out.Targets)) {
		return approvalCapture{}, ErrForbidden
	}
	for _, app := range out.Targets {
		if _, err = s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL}); err != nil {
			return out, err
		}
		if err = s.entryAdmitted(tx, app); err != nil {
			return out, err
		}
	}
	var old agentApproval
	err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("agent_id = ?", id).Take(&old).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return out, err
	}
	if err == nil {
		out.ApprovalVersion = old.Version
	}
	if out.ApprovalVersion != input.ApprovalVersion {
		return out, ErrConflict
	}
	if out.AuthorityVersion, err = d.AuthorityVersion(); err != nil {
		return out, err
	}
	out.ActorID = d.Principal().Subject
	out.SiteRevision = site.SafetyRevision
	out.TargetsHash = targetSetHash(out.Targets)
	return out, nil
}

func (s *Service) captureApproval(ctx context.Context, tenant, id string, input VerifyInput) (approvalCapture, error) {
	var out approvalCapture
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		var err error
		out, err = s.captureApprovalTx(ctx, tx, tenant, id, input)
		return err
	})
	return out, err
}

// commitApproval repeats authorization and every persistent safety fence. The
// version summary is used only here, never as an ongoing verifier-role lease.
// stillCurrent is a short in-memory comparison; no network is allowed in it.
func (s *Service) commitApproval(ctx context.Context, start approvalCapture, hello agentmeta.Hello, stillCurrent func() bool) (agentApproval, error) {
	var result agentApproval
	if !hello.Valid() || stillCurrent == nil {
		return result, ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		current, err := s.captureApprovalTx(ctx, tx, start.Agent.TenantID, start.Agent.ID, VerifyInput{start.Agent.Version, start.ApprovalVersion})
		if err != nil {
			return err
		}
		if current.CatalogRevision != start.CatalogRevision || s.catalog != nil && !s.catalog.accepts(hello) || current.Agent.Generation != start.Agent.Generation || current.SiteRevision != start.SiteRevision || current.TargetsHash != start.TargetsHash || current.AuthorityVersion != start.AuthorityVersion || !stillCurrent() {
			return ErrAdmissionChanged
		}
		if start.ApprovalVersion == math.MaxInt64 {
			return ErrConflict
		}
		now := time.Now().UTC()
		result = agentApproval{AgentID: start.Agent.ID, TenantID: start.Agent.TenantID, OwnerID: start.Agent.OwnerID, SiteID: start.Agent.SiteID, Generation: start.Agent.Generation, CatalogRevision: start.CatalogRevision, SiteRevision: start.SiteRevision, ConfigHash: hello.ConfigHash, TargetsHash: start.TargetsHash, BuildID: hello.BuildID, SourceHash: hello.SourceHash, SourceRevision: hello.Revision, Capability: hello.Capability, Approved: true, ApprovedBy: current.ActorID, AuthorityVersion: start.AuthorityVersion, Version: start.ApprovalVersion + 1, ApprovedAt: now, UpdatedAt: now}
		if start.ApprovalVersion == 0 {
			err = tx.Create(&result).Error
		} else {
			r := tx.Model(&agentApproval{}).Where("agent_id = ? AND version = ?", start.Agent.ID, start.ApprovalVersion).Select("*").Updates(&result)
			err = r.Error
			if err == nil && r.RowsAffected != 1 {
				err = ErrConflict
			}
		}
		if err != nil {
			return err
		}
		return writeAudit(tx, start.Agent.TenantID, result.ApprovedBy, "agents.verify", start.Agent.ID)
	})
	if err != nil {
		return agentApproval{}, err
	}
	return result, nil
}

// approvedConfig deliberately has no verifier-account/role/session dependency.
// Each visitor still authorizes through the ordinary canonical gateway path.
func (s *Service) approvedConfig(ctx context.Context, id AgentIdentity, hello agentmeta.Hello) (agentApproval, error) {
	var out agentApproval
	if !hello.Valid() {
		return out, ErrAdmissionChanged
	}
	revision, digest, manifest := s.catalogPin()
	if s.catalog != nil && !s.catalog.accepts(hello) {
		return out, ErrAdmissionChanged
	}
	err := s.db.WithContext(ctx).Table("starter_tunnel_agent_approvals p").Select("p.*").
		Joins("JOIN starter_tunnel_agent_catalog catalog ON catalog.id=1 AND catalog.revision=? AND catalog.digest=? AND catalog.manifest=?", revision, digest, manifest).
		Where("p.catalog_revision=catalog.revision").
		Joins("JOIN starter_tunnel_agents a ON a.id=p.agent_id AND a.site_id=p.site_id AND a.tenant_id=p.tenant_id AND a.owner_id=p.owner_id AND a.generation=p.generation").
		Joins("JOIN starter_tunnel_sites s ON s.id=p.site_id AND s.tenant_id=p.tenant_id AND s.safety_revision=p.site_revision").
		Where("p.agent_id = ? AND p.tenant_id = ? AND p.site_id = ? AND p.generation = ? AND p.approved = ? AND a.enabled = ? AND a.deleted = ? AND a.credential_hash <> ? AND s.enabled = ? AND s.deleted = ?", id.AgentID, id.TenantID, id.SiteID, id.Generation, true, true, false, "", true, false).
		Where("p.config_hash = ? AND p.build_id = ? AND p.source_hash = ? AND p.source_revision = ? AND p.capability = ?", hello.ConfigHash, hello.BuildID, hello.SourceHash, hello.Revision, hello.Capability).Take(&out).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return agentApproval{}, ErrAdmissionChanged
	}
	return out, err
}

func approvalProof(p agentApproval) connectionProof {
	return connectionProof{ApprovalVersion: p.Version, SiteRevision: p.SiteRevision, CatalogRevision: p.CatalogRevision, ConfigHash: p.ConfigHash, TargetsHash: p.TargetsHash}
}

func (s *Service) revokeApproval(ctx context.Context, tenant, id string, version int64) error {
	var changed Change
	if version < 1 {
		return ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		d, err := permission(ctx, tx, tenant, "agents", "unapprove")
		if err != nil {
			return err
		}
		var child struct{ SiteID string }
		if err = scopedResource(tx, d, "agents").Select("site_id").Where("id = ?", id).Take(&child).Error; err != nil {
			return notFound(err)
		}
		if _, err = lockParent(tx, d, child.SiteID, 0, false); err != nil {
			return err
		}
		var agent Agent
		if err = scopedResource(tx, d, "agents").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&agent).Error; err != nil {
			return notFound(err)
		}
		if version == math.MaxInt64 {
			return ErrConflict
		}
		r := tx.Model(&agentApproval{}).Where("agent_id = ? AND version = ?", id, version).Updates(map[string]any{"approved": false, "version": version + 1, "updated_at": time.Now().UTC()})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrConflict
		}
		if err = writeAudit(tx, tenant, d.Principal().Subject, "agents.unapprove", id); err != nil {
			return err
		}
		changed = Change{Resource: "approvals", ID: id, SiteID: agent.SiteID, Generation: agent.Generation, ApprovalRevision: version + 1}
		return nil
	})
	if err == nil && s.options.OnChange != nil {
		s.options.OnChange(changed)
	}
	return err
}

// Called only by the explicit offline stopped-process reset transactions.
func resetApprovals(tx *gorm.DB) (int64, error) {
	var count int64
	if err := tx.Model(&agentApproval{}).Count(&count).Error; err != nil {
		return 0, err
	}
	r := tx.Model(&agentApproval{}).Where("version < ?", int64(math.MaxInt64)).Updates(map[string]any{"approved": false, "version": gorm.Expr("version+1"), "updated_at": time.Now().UTC()})
	if r.Error != nil {
		return 0, r.Error
	}
	if r.RowsAffected != count {
		return 0, ErrConflict
	}
	return count, nil
}

// connectionTargets binds the current credential generation, enabled parent,
// safety revision and complete active set in one SQL statement on both engines.
// The LEFT JOIN allows an empty scope without accidentally granting a wildcard.
func (s *Service) connectionTargets(ctx context.Context, id AgentIdentity) (int64, []string, error) {
	var rows []struct {
		SafetyRevision                       int64
		ApplicationID, PublicHost, TargetURL *string
	}
	err := s.db.WithContext(ctx).Raw(`SELECT s.safety_revision,p.id AS application_id,p.public_host,p.target_url
        FROM starter_tunnel_agents a
        JOIN starter_tunnel_sites s ON s.id=a.site_id AND s.tenant_id=a.tenant_id AND s.enabled=TRUE AND s.deleted=FALSE
        LEFT JOIN starter_tunnel_applications p ON p.tenant_id=s.tenant_id AND p.site_id=s.id AND p.enabled=TRUE AND p.deleted=FALSE
        WHERE a.id=? AND a.site_id=? AND a.tenant_id=? AND a.generation=? AND a.enabled=TRUE AND a.deleted=FALSE AND a.credential_hash<>''
        ORDER BY p.id LIMIT ?`, id.AgentID, id.SiteID, id.TenantID, id.Generation, agentmeta.MaxTargets+1).Scan(&rows).Error
	if err != nil {
		return 0, nil, err
	}
	if len(rows) == 0 || rows[0].SafetyRevision < 1 {
		return 0, nil, ErrDeviceAuthentication
	}
	if len(rows) > agentmeta.MaxTargets {
		return 0, nil, ErrCapacity
	}
	addresses := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.ApplicationID == nil && len(rows) == 1 && row.PublicHost == nil && row.TargetURL == nil {
			break
		}
		if row.SafetyRevision != rows[0].SafetyRevision || row.ApplicationID == nil || row.PublicHost == nil || row.TargetURL == nil {
			return 0, nil, ErrTarget
		}
		target, err := s.applicationTarget(ApplicationInput{PublicHost: *row.PublicHost, TargetURL: *row.TargetURL})
		if err != nil {
			return 0, nil, err
		}
		addresses = append(addresses, agentmeta.TargetAddress(target.UpstreamURL()))
	}
	return rows[0].SafetyRevision, addresses, nil
}
