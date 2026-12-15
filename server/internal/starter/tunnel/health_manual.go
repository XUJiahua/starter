package tunnel

import (
	"context"
	"errors"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/healthprofile"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type HealthCheckInput struct {
	ProfileVersion  int64 `json:"profileVersion"`
	RoutingRevision int64 `json:"routingRevision"`
}

type manualHealthAttempt struct {
	app       Application
	profile   HealthProfile
	authority string
}

func (s *Service) captureManualHealth(ctx context.Context, tenant, id string, input HealthCheckInput) (manualHealthAttempt, error) {
	if input.ProfileVersion < 1 || input.RoutingRevision < 1 {
		return manualHealthAttempt{}, ErrInvalid
	}
	var out manualHealthAttempt
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if err := s.checkCatalog(ctx, tx); err != nil {
			return err
		}
		app, d, err := s.lockHealthApplication(ctx, tx, tenant, id, "health.check")
		if err != nil {
			return err
		}
		if !app.Enabled || app.RoutingRevision != input.RoutingRevision {
			return ErrConflict
		}
		if err = entryAdmitted(tx, app); err != nil {
			return err
		}
		var site Site
		if err = tx.Where("id=? AND enabled=TRUE AND deleted=FALSE", app.SiteID).Take(&site).Error; err != nil {
			return notFound(err)
		}
		var profile HealthProfile
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("application_id=? AND tenant_id=?", app.ID, tenant).Take(&profile).Error; err != nil {
			return notFound(err)
		}
		if !profile.Enabled || profile.OwnerID != app.OwnerID || profile.Version != input.ProfileVersion || profile.RoutingRevision != app.RoutingRevision {
			return ErrConflict
		}
		if _, err = healthprofile.Normalize(healthprofile.Profile{Method: profile.Method, Path: profile.Path, ExpectedStatus: profile.ExpectedStatus}); err != nil {
			return ErrInvalid
		}
		authority, err := d.AuthorityVersion()
		if err != nil {
			return err
		}
		out = manualHealthAttempt{app: app, profile: profile, authority: authority}
		return nil
	})
	return out, err
}

// Under governance and the site lock; device ownership need not equal the
// app's reader (health.check grants no agent read/credential permission).
func lockHealthAgent(tx *gorm.DB, pinned connectionSnapshot) error {
	id := pinned.Binding.Identity
	var agent Agent
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND tenant_id=? AND site_id=? AND generation=? AND enabled=TRUE AND deleted=FALSE AND credential_hash<>''", id.AgentID, id.TenantID, id.SiteID, id.Generation).Take(&agent).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAdmissionChanged
		}
		return err
	}
	return nil
}

// After the app lock, before profile/capacity. No connection mutex is held
// while acquiring these locks or doing SQL. The caller checks memory separately.
func (s *Service) lockHealthApproval(tx *gorm.DB, pinned connectionSnapshot, site Site) error {
	if s.catalog != nil && (!s.catalog.accepts(pinned.Binding.Hello) || pinned.Binding.CatalogRevision != s.catalog.revision) {
		return ErrAdmissionChanged
	}
	var row agentApproval
	if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("agent_id=?", pinned.Binding.Identity.AgentID).Take(&row).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrAdmissionChanged
		}
		return err
	}
	id, hello := pinned.Binding.Identity, pinned.Binding.Hello
	if !row.Approved || row.CatalogRevision != pinned.Binding.CatalogRevision || row.TenantID != id.TenantID || row.SiteID != id.SiteID || row.Generation != id.Generation || row.SiteRevision != site.SafetyRevision || approvalProof(row) != pinned.Proof || row.ConfigHash != hello.ConfigHash || row.BuildID != hello.BuildID || row.SourceHash != hello.SourceHash || row.SourceRevision != hello.Revision || row.Capability != hello.Capability {
		return ErrAdmissionChanged
	}
	return nil
}

// The final memory predicate is short and contains no DB/network/teardown.
// Storage failure is distinct from failure to revalidate authority or proof.
func (s *Service) commitManualHealth(ctx context.Context, start manualHealthAttempt, pinned connectionSnapshot, row HealthSample, stillCurrent func() bool) (stored bool, storageFailed bool, err error) {
	if stillCurrent == nil {
		return false, false, ErrInvalid
	}
	validated := false
	err = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if err := s.checkCatalog(ctx, tx); err != nil {
			return err
		}
		d, e := permission(ctx, tx, start.app.TenantID, "applications", "health.check")
		if e != nil {
			return e
		}
		authority, e := d.AuthorityVersion()
		if e != nil {
			return e
		}
		if authority != start.authority {
			return ErrConflict
		}
		site, e := lockParent(tx, d, start.app.SiteID, 0, true)
		if e != nil {
			return e
		}
		if e = lockHealthAgent(tx, pinned); e != nil {
			return e
		}
		var app Application
		if e = scopedResource(tx, d, "applications").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=? AND enabled=TRUE", start.app.ID).Take(&app).Error; e != nil {
			return notFound(e)
		}
		if app.RoutingRevision != start.app.RoutingRevision || app.OwnerID != start.app.OwnerID || app.SiteID != pinned.Binding.Identity.SiteID {
			return ErrConflict
		}
		if e = entryAdmitted(tx, app); e != nil {
			return e
		}
		if e = s.lockHealthApproval(tx, pinned, site); e != nil {
			return e
		}
		var profile HealthProfile
		if e = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("application_id=?", app.ID).Take(&profile).Error; e != nil {
			return e
		}
		if !profile.Enabled || profile.Version != start.profile.Version || profile.OwnerID != app.OwnerID || profile.RoutingRevision != app.RoutingRevision {
			return ErrConflict
		}
		if !stillCurrent() {
			return ErrAdmissionChanged
		}
		row.ApplicationID = app.ID
		row.TenantID = app.TenantID
		row.SiteID = app.SiteID
		row.ProfileVersion = profile.Version
		row.RoutingRevision = app.RoutingRevision
		validated = true
		stored, e = storeHealthSample(tx, row, time.Now().UTC())
		storageFailed = e != nil && !errors.Is(e, ErrInvalid)
		if !stillCurrent() {
			storageFailed = false
			return ErrAdmissionChanged
		}
		return e
	})
	if err != nil {
		stored = false
		if validated && !errors.Is(err, ErrAdmissionChanged) && !errors.Is(err, ErrInvalid) {
			storageFailed = true
		}
	}
	return
}
