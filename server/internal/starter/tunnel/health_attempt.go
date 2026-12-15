package tunnel

import (
	"context"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/healthprofile"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// This is only the DB portion of an attempt. It is private and not connected
// to a scheduler/HTTP route until Module also fences the actual connection
// nonce, generation and admission proof around its network operation.
type scheduledHealthAttempt struct {
	decision access.HealthDelegationDecision
	profile  HealthProfile
	app      Application
}

func (s *Service) captureScheduledHealth(ctx context.Context, ref string) (scheduledHealthAttempt, error) {
	d, err := access.NewGuard(s.db, Spec).AuthorizeHealthDelegation(ctx, ref)
	if err != nil {
		return scheduledHealthAttempt{}, err
	}
	var profile HealthProfile
	if err = d.ConstrainProfile(s.db.WithContext(ctx)).Where("application_id=? AND version=? AND routing_revision=? AND enabled=TRUE", d.ApplicationID, d.ProfileVersion, d.RoutingRevision).Take(&profile).Error; err != nil {
		return scheduledHealthAttempt{}, notFound(err)
	}
	if _, err = healthprofile.Normalize(healthprofile.Profile{Method: profile.Method, Path: profile.Path, ExpectedStatus: profile.ExpectedStatus}); err != nil {
		return scheduledHealthAttempt{}, ErrInvalid
	}
	var app Application
	if err = d.ConstrainApplication(s.db.WithContext(ctx).Model(&Application{})).Where("id=? AND routing_revision=? AND enabled=TRUE", d.ApplicationID, d.RoutingRevision).Take(&app).Error; err != nil {
		return scheduledHealthAttempt{}, notFound(err)
	}
	return scheduledHealthAttempt{decision: d, profile: profile, app: app}, nil
}

func (s *Service) commitScheduledHealth(ctx context.Context, start scheduledHealthAttempt, row HealthSample, now time.Time) (bool, error) {
	var stored bool
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		d, err := access.NewGuard(tx, Spec).AuthorizeHealthDelegation(ctx, start.decision.DelegationID)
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
		if before != after || d.DelegationVersion != start.decision.DelegationVersion || d.ProfileVersion != start.profile.Version || d.RoutingRevision != start.app.RoutingRevision || d.ApplicationID != start.app.ID {
			return ErrConflict
		}
		var site Site
		if err = d.ConstrainSite(tx.Model(&Site{})).Clauses(clause.Locking{Strength: "UPDATE"}).Where("enabled=TRUE").Take(&site).Error; err != nil {
			return err
		}
		var app Application
		if err = d.ConstrainApplication(tx.Model(&Application{})).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND enabled=TRUE", start.app.ID).Take(&app).Error; err != nil {
			return notFound(err)
		}
		if app.RoutingRevision != start.app.RoutingRevision || app.OwnerID != start.app.OwnerID {
			return ErrConflict
		}
		var profile HealthProfile
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("application_id=?", app.ID).Take(&profile).Error; err != nil {
			return err
		}
		if !profile.Enabled || profile.Version != start.profile.Version || profile.OwnerID != app.OwnerID || profile.RoutingRevision != app.RoutingRevision {
			return ErrConflict
		}
		if row.Reachable {
			contract := healthprofile.Profile{Method: profile.Method, Path: profile.Path, ExpectedStatus: profile.ExpectedStatus}
			if row.Healthy == nil || *row.Healthy != contract.Accepts(row.HTTPStatus) {
				return ErrInvalid
			}
		}
		var grant healthDelegation
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND state='active' AND version=?", d.DelegationID, d.DelegationVersion).Take(&grant).Error; err != nil {
			return notFound(err)
		}
		// Scope/revisions are always server-assigned from the qualified attempt.
		row.ApplicationID = app.ID
		row.TenantID = app.TenantID
		row.SiteID = app.SiteID
		row.ProfileVersion = profile.Version
		row.RoutingRevision = app.RoutingRevision
		stored, err = storeHealthSample(tx, row, now)
		return err
	})
	if err != nil {
		return false, err
	}
	return stored, nil
}
