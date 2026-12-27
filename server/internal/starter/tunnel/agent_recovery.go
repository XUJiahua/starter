package tunnel

import (
	"context"
	"errors"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type recoveryCapture struct {
	Approval agentApproval
	Targets  []Application
}

// This internal path can only recheck the exact already-approved bounded set.
// It has no URL/tenant selection input, does not mint authority or rotate a
// credential, and never depends on the original verifier's current employment.
func (s *Service) captureRecoveryTx(ctx context.Context, tx *gorm.DB, binding connectionBinding) (recoveryCapture, error) {
	var out recoveryCapture
	if err := s.checkCatalog(ctx, tx); err != nil {
		return out, err
	}
	if s.catalog != nil && (!s.catalog.accepts(binding.Hello) || binding.CatalogRevision != s.catalog.revision) {
		return out, ErrAdmissionChanged
	}
	id := binding.Identity
	var site Site
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ? AND enabled = ? AND deleted = ?", id.SiteID, id.TenantID, true, false).Take(&site).Error; err != nil {
		return out, ErrAdmissionChanged
	}
	var agent Agent
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND tenant_id = ? AND site_id = ? AND generation = ? AND enabled = ? AND deleted = ? AND credential_hash <> ?", id.AgentID, id.TenantID, id.SiteID, id.Generation, true, false, "").Take(&agent).Error; err != nil {
		return out, ErrAdmissionChanged
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("site_id = ? AND tenant_id = ? AND enabled = ? AND deleted = ?", id.SiteID, id.TenantID, true, false).Order("id").Limit(agentmeta.MaxTargets + 1).Find(&out.Targets).Error; err != nil {
		return out, err
	}
	if len(out.Targets) == 0 {
		return out, ErrNoTargets
	}
	if len(out.Targets) > agentmeta.MaxTargets {
		return out, ErrCapacity
	}
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("agent_id = ?", id.AgentID).Take(&out.Approval).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return out, ErrAdmissionChanged
		}
		return out, err
	}
	p := out.Approval
	h := binding.Hello
	if !h.Valid() || p.CatalogRevision != binding.CatalogRevision || !p.Approved || p.TenantID != id.TenantID || p.OwnerID != agent.OwnerID || p.SiteID != id.SiteID || p.Generation != id.Generation || binding.SiteRevision != site.SafetyRevision || p.SiteRevision != site.SafetyRevision || p.ConfigHash != h.ConfigHash || p.BuildID != h.BuildID || p.SourceHash != h.SourceHash || p.SourceRevision != h.Revision || p.Capability != h.Capability || p.TargetsHash != targetSetHash(out.Targets) {
		return out, ErrAdmissionChanged
	}
	for _, app := range out.Targets {
		if _, err := s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL}); err != nil {
			return out, err
		}
		if err := s.entryAdmitted(tx, app); err != nil {
			return out, err
		}
	}
	return out, nil
}

func (s *Service) captureRecovery(ctx context.Context, binding connectionBinding) (recoveryCapture, error) {
	var out recoveryCapture
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error { var err error; out, err = s.captureRecoveryTx(ctx, tx, binding); return err })
	return out, err
}

func (s *Service) commitRecovery(ctx context.Context, binding connectionBinding, start recoveryCapture, stillCurrent func() bool) error {
	return identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		current, err := s.captureRecoveryTx(ctx, tx, binding)
		if err != nil {
			return err
		}
		if current.Approval != start.Approval || !stillCurrent() {
			return ErrAdmissionChanged
		}
		return writeAudit(tx, binding.Identity.TenantID, "agent:"+binding.Identity.AgentID, "agents.recovered", binding.Identity.AgentID)
	})
}

// Called by the existing authenticated device lease tick. No timer/queue or
// unbounded worker is added. The global gate is acquired BEFORE starting the
// one owned task; capacity contention is simply deferred to a later lease tick.
func (m *Module) scheduleRecovery(binding connectionBinding) {
	start, ok := m.devices.snapshot(binding.Identity.AgentID)
	if !ok || !m.acceptsBinding(binding) || start.Binding != binding || start.Proof != (connectionProof{}) || !m.broker.HasSession(binding.brokerKey()) {
		return
	}
	release, err := m.reserveVerification(binding.Identity.SiteID)
	if err != nil {
		return
	}
	if !m.devices.claimRecovery(start, time.Now().UTC()) {
		release()
		return
	}
	ctx, finish, err := m.begin(m.root)
	if err != nil {
		release()
		return
	}
	go func() {
		defer finish()
		defer release()
		check, cancel := context.WithTimeout(ctx, admissionWindow)
		defer cancel()
		captured, err := m.service.captureRecovery(check, binding)
		if err != nil {
			return
		}
		stillCurrent := func() bool {
			current, present := m.devices.snapshot(binding.Identity.AgentID)
			return present && current == start && m.broker.HasSession(binding.brokerKey())
		}
		for _, app := range captured.Targets {
			if !stillCurrent() {
				return
			}
			code, _, _ := m.checkFixedTarget(check, binding, app)
			if code != "target_reachable" {
				return
			}
		}
		if check.Err() != nil {
			return
		}
		if m.service.commitRecovery(check, binding, captured, stillCurrent) != nil {
			return
		}
		m.publishApproval(check, start, captured.Approval)
	}()
}
