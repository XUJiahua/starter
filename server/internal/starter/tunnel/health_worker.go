package tunnel

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const healthInterval = 5 * time.Minute

type healthCandidate struct {
	ID        string
	Version   int64
	CreatedAt time.Time
	LastRunAt *time.Time
}
type healthCursor struct {
	after   string
	pending []healthCandidate
	nextTTL time.Time
}

func (s *Service) healthCandidates(ctx context.Context, after string) ([]healthCandidate, error) {
	rows := []healthCandidate{}
	err := s.db.WithContext(ctx).Model(&healthDelegation{}).Select("id,version,created_at,last_run_at").Where("state='active' AND id>?", after).Order("id").Limit(100).Find(&rows).Error
	return rows, err
}

// No session is fabricated. Claim repeats the one-ref live authority check,
// then changes operational time only; it cannot create/extend a delegation.
func (s *Service) claimHealthRun(ctx context.Context, start scheduledHealthAttempt, now time.Time) (bool, error) {
	claimed := false
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		binding := start.decision.Binding()
		d, e := access.NewGuard(tx, Spec).AuthorizeHealthDelegation(ctx, binding.DelegationID)
		if e != nil {
			return e
		}
		before, e := start.decision.AuthorityVersion()
		if e != nil {
			return e
		}
		after, e := d.AuthorityVersion()
		if e != nil {
			return e
		}
		if d.Binding() != binding || before != after {
			return ErrConflict
		}
		var profile HealthProfile
		if e = d.ConstrainProfile(tx.Model(&HealthProfile{})).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&profile).Error; e != nil {
			return e
		}
		if !profile.Enabled || profile.Version != binding.ProfileVersion || profile.RoutingRevision != binding.RoutingRevision {
			return ErrConflict
		}
		// Conditional UPDATE is the delegation lock and cross-process claim.
		cutoff := now.UTC().Add(-healthInterval)
		r := tx.Model(&healthDelegation{}).Where("id=? AND version=? AND state='active' AND ((last_run_at IS NULL AND created_at<=?) OR last_run_at<=?)", binding.DelegationID, binding.DelegationVersion, cutoff, cutoff).Updates(map[string]any{"last_run_at": now.UTC(), "last_run_state": "unknown", "last_run_code": "not_confirmed"})
		claimed = r.RowsAffected == 1
		return r.Error
	})
	return claimed, err
}

func (s *Service) suspendInvalidHealth(ctx context.Context, candidate healthCandidate) error {
	return identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		_, err := access.NewGuard(tx, Spec).AuthorizeHealthDelegation(ctx, candidate.ID)
		if err == nil {
			return nil
		}
		if !errors.Is(err, access.ErrForbidden) {
			return err
		}
		var grant healthDelegation
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND version=? AND state='active'", candidate.ID, candidate.Version).Take(&grant).Error; errors.Is(err, gorm.ErrRecordNotFound) {
			return nil
		} else if err != nil {
			return err
		}
		if grant.Version == math.MaxInt64 {
			return ErrConflict
		}
		r := tx.Model(&healthDelegation{}).Where("id=? AND version=? AND state='active'", grant.ID, grant.Version).Updates(map[string]any{"state": "suspended", "version": grant.Version + 1, "updated_at": time.Now().UTC(), "last_run_state": "stale", "last_run_code": "authorization_changed"})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrConflict
		}
		return writeAudit(tx, grant.TenantID, "system:tunnel-health", "applications.health.suspend", grant.ApplicationID)
	})
}

func (s *Service) finishHealthRun(ctx context.Context, start scheduledHealthAttempt, result HealthCheckResult, runError error) error {
	return identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		binding := start.decision.Binding()
		d, err := access.NewGuard(tx, Spec).AuthorizeHealthDelegation(ctx, binding.DelegationID)
		if err != nil {
			return err
		}
		before, err := start.decision.AuthorityVersion()
		if err != nil {
			return err
		}
		after, err := d.AuthorityVersion()
		if err != nil {
			return err
		}
		if d.Binding() != binding || before != after {
			return ErrConflict
		}
		state, code := "unavailable", "unavailable"
		var sampled *time.Time
		var stored *bool
		if runError == nil {
			switch result.State + "/" + result.Code {
			case "deferred/agent_offline", "deferred/admission_required", "deferred/capacity":
				state, code = "deferred", result.Code
			case "complete/health_passed", "complete/health_failed", "complete/target_http_unavailable", "complete/target_unreachable", "complete/target_tls_rejected", "complete/target_configuration_invalid":
				state, code = "complete", result.Code
				t := result.ObservedAt.UTC()
				sampled = &t
				b := result.HistoryStored
				stored = &b
			}
		} else if errors.Is(runError, ErrConflict) || errors.Is(runError, ErrAdmissionChanged) || errors.Is(runError, ErrNotFound) {
			state, code = "stale", "changed"
		}
		// A deferred/unknown run is not a new sample and must not erase the
		// timestamp of the previous real observation. These facts are distinct.
		updates := map[string]any{"last_run_state": state, "last_run_code": code}
		if sampled != nil {
			updates["last_sample_at"], updates["last_history_stored"] = sampled, stored
		}
		r := tx.Model(&healthDelegation{}).Where("id=? AND version=? AND state='active'", binding.DelegationID, binding.DelegationVersion).Updates(updates)
		return r.Error
	})
}

func (m *Module) runScheduledHealth(parent context.Context, candidate healthCandidate, now time.Time) (HealthCheckResult, error) {
	ctx, finish, err := m.begin(parent)
	if err != nil {
		return HealthCheckResult{}, err
	}
	defer finish()
	ctx, cancel := context.WithTimeout(ctx, admissionWindow)
	defer cancel()
	start, err := m.service.captureScheduledHealth(ctx, candidate.ID)
	if err != nil {
		return HealthCheckResult{}, err
	}
	if start.decision.Binding().DelegationVersion != candidate.Version {
		return HealthCheckResult{}, ErrConflict
	}
	claimed, err := m.service.claimHealthRun(ctx, start, now)
	if err != nil {
		return HealthCheckResult{}, err
	}
	if !claimed {
		return HealthCheckResult{State: "deferred", HistoryCode: "not-recorded", HealthSample: HealthSample{Code: "not_due"}}, nil
	}
	result, runError := m.runHealthCheck(ctx, start.app, start.profile, func(pinned connectionSnapshot, row HealthSample, current func() bool) (bool, bool, error) {
		return m.service.commitScheduledHealth(ctx, start, pinned, row, current)
	})
	// Operational completion never alters the primary network/authorization
	// result. Failure leaves the truthful 'unknown' claim rather than a pass.
	_ = m.service.finishHealthRun(ctx, start, result, runError)
	return result, runError
}

// One synchronous worker; bounded buffer, no catch-up queue and no fan-out.
// TTL has an independent clock checked between every <=2s network action,
// including rounds with no candidates, no successful samples or full capacity.
func (m *Module) healthStep(ctx context.Context, cursor *healthCursor, now time.Time) {
	began := time.Now()
	clock := func() time.Time { return now.UTC().Add(time.Since(began)) }
	for n := 0; n < 100 && ctx.Err() == nil; n++ {
		at := clock()
		if !at.Before(cursor.nextTTL) {
			cursor.nextTTL = at.Add(time.Minute)
			bounded, cancel := context.WithTimeout(ctx, admissionWindow)
			_, _ = m.service.cleanupHealthHistory(bounded, at)
			cancel()
		}
		if len(cursor.pending) == 0 {
			bounded, cancel := context.WithTimeout(ctx, admissionWindow)
			rows, err := m.service.healthCandidates(bounded, cursor.after)
			cancel()
			if err != nil {
				return
			}
			if len(rows) == 0 {
				cursor.after = ""
				return
			}
			cursor.pending = rows
		}
		candidate := cursor.pending[0]
		cursor.pending = cursor.pending[1:]
		cursor.after = candidate.ID
		last := candidate.CreatedAt
		if candidate.LastRunAt != nil {
			last = *candidate.LastRunAt
		}
		if at.Before(last.UTC().Add(healthInterval)) {
			continue
		}
		_, err := m.runScheduledHealth(ctx, candidate, at)
		if errors.Is(err, access.ErrForbidden) {
			bounded, cancel := context.WithTimeout(ctx, admissionWindow)
			_ = m.service.suspendInvalidHealth(bounded, candidate)
			cancel()
		}
	}
}

func (m *Module) healthWorker() {
	defer m.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	cursor := healthCursor{}
	for {
		select {
		case <-m.root.Done():
			return
		case <-ticker.C:
			m.pages.expire(time.Now(), false)
			m.healthStep(m.root, &cursor, time.Now().UTC())
		}
	}
}
