package tunnel

import (
	"context"
	"errors"
	"math"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/healthprofile"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type HealthProfile struct {
	ApplicationID   string    `json:"applicationId" gorm:"primaryKey"`
	TenantID        string    `json:"-"`
	SiteID          string    `json:"-"`
	OwnerID         string    `json:"-"`
	Enabled         bool      `json:"enabled"`
	Method          string    `json:"method"`
	Path            string    `json:"path"`
	ExpectedStatus  int       `json:"expectedStatus"`
	RoutingRevision int64     `json:"routingRevision"`
	Version         int64     `json:"version"`
	UpdatedAt       time.Time `json:"updatedAt"`
}

func (HealthProfile) TableName() string { return "starter_tunnel_health_profiles" }

type healthDelegation struct {
	ID                                                       string `gorm:"primaryKey"`
	ApplicationID, TenantID, SiteID, OwnerID, ActorAccountID string
	ProfileVersion, RoutingRevision                          int64
	RequiredKeysVersion                                      int
	AuthorityVersion, State                                  string
	Version                                                  int64
	CreatedAt, UpdatedAt                                     time.Time
	LastRunAt, LastSampleAt                                  *time.Time
	LastRunState                                             string `gorm:"default:never"`
	LastRunCode                                              string
	LastHistoryStored                                        *bool
}

func (healthDelegation) TableName() string { return "starter_tunnel_health_delegations" }

type HealthProfileInput struct {
	Enabled            bool   `json:"enabled"`
	Method             string `json:"method"`
	Path               string `json:"path"`
	ExpectedStatus     int    `json:"expectedStatus"`
	Version            int64  `json:"version"`
	ApplicationVersion int64  `json:"applicationVersion"`
}

type HealthScheduleInput struct {
	Enabled            bool  `json:"enabled"`
	ProfileVersion     int64 `json:"profileVersion"`
	ApplicationVersion int64 `json:"applicationVersion"`
}

type HealthSchedule struct {
	Reference         string     `json:"reference,omitempty"`
	State             string     `json:"state"`
	Version           int64      `json:"version"`
	ProfileVersion    int64      `json:"profileVersion"`
	LastRunAt         *time.Time `json:"lastRunAt"`
	LastRunState      string     `json:"lastRunState"`
	LastRunCode       string     `json:"lastRunCode"`
	LastSampleAt      *time.Time `json:"lastSampleAt"`
	LastHistoryStored *bool      `json:"lastHistoryStored"`
	NextEligibleAt    *time.Time `json:"nextEligibleAt"`
}

func (s *Service) HealthSchedule(ctx context.Context, tenant, id string) (HealthSchedule, error) {
	d, err := permission(ctx, s.db, tenant, "applications", "health.schedule")
	if err != nil {
		return HealthSchedule{}, err
	}
	var app Application
	if err = scopedResource(s.db.WithContext(ctx), d, "applications").Where("id=?", id).Take(&app).Error; err != nil {
		return HealthSchedule{}, notFound(err)
	}
	var profile HealthProfile
	if err = s.db.WithContext(ctx).Where("application_id=? AND tenant_id=? AND owner_id=?", app.ID, tenant, app.OwnerID).Take(&profile).Error; errors.Is(err, gorm.ErrRecordNotFound) {
		return HealthSchedule{State: "not-configured", LastRunState: "never"}, nil
	} else if err != nil {
		return HealthSchedule{}, err
	}
	var grant healthDelegation
	err = s.db.WithContext(ctx).Where("application_id=? AND profile_version=?", app.ID, profile.Version).Order("created_at DESC,id DESC").Take(&grant).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return HealthSchedule{State: "not-configured", ProfileVersion: profile.Version, LastRunState: "never"}, nil
	}
	if err != nil {
		return HealthSchedule{}, err
	}
	state := grant.State
	if state == "active" {
		if _, err = access.NewGuard(s.db, Spec).AuthorizeHealthDelegation(ctx, grant.ID); errors.Is(err, access.ErrForbidden) {
			state = "suspended"
		} else if err != nil {
			return HealthSchedule{}, err
		}
	}
	base := grant.CreatedAt
	if grant.LastRunAt != nil {
		base = *grant.LastRunAt
	}
	next := base.Add(healthInterval)
	var eligible *time.Time
	if state == "active" {
		eligible = &next
	}
	return HealthSchedule{Reference: grant.ID, State: state, Version: grant.Version, ProfileVersion: profile.Version, LastRunAt: grant.LastRunAt, LastRunState: grant.LastRunState, LastRunCode: grant.LastRunCode, LastSampleAt: grant.LastSampleAt, LastHistoryStored: grant.LastHistoryStored, NextEligibleAt: eligible}, nil
}

// Every caller already holds governance. Lock only the existing subsequence
// site -> app -> profile; no connection lock or network work occurs here.
func (s *Service) lockHealthApplication(ctx context.Context, tx *gorm.DB, tenant, id, action string) (Application, access.Decision, error) {
	d, err := permission(ctx, tx, tenant, "applications", action)
	if err != nil {
		return Application{}, d, err
	}
	var ancestry struct{ SiteID string }
	if err = scopedResource(tx, d, "applications").Select("site_id").Where("id=?", id).Take(&ancestry).Error; err != nil {
		return Application{}, d, notFound(err)
	}
	if _, err = lockParent(tx, d, ancestry.SiteID, 0, false); err != nil {
		return Application{}, d, err
	}
	var app Application
	err = scopedResource(tx, d, "applications").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&app).Error
	return app, d, notFound(err)
}

func (s *Service) HealthProfile(ctx context.Context, tenant, id string) (*HealthProfile, error) {
	app, err := s.GetApplication(ctx, tenant, id)
	if err != nil {
		return nil, err
	}
	var row HealthProfile
	err = s.db.WithContext(ctx).Where("application_id=? AND tenant_id=? AND owner_id=?", app.ID, tenant, app.OwnerID).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, nil
	}
	return &row, err
}

func (s *Service) ConfigureHealth(ctx context.Context, tenant, id string, input HealthProfileInput) (HealthProfile, error) {
	p, err := healthprofile.Normalize(healthprofile.Profile{Method: input.Method, Path: input.Path, ExpectedStatus: input.ExpectedStatus})
	if err != nil || input.Version < 0 || input.ApplicationVersion < 1 {
		return HealthProfile{}, ErrInvalid
	}
	var out HealthProfile
	err = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		app, d, err := s.lockHealthApplication(ctx, tx, tenant, id, "health.configure")
		if err != nil {
			return err
		}
		if app.Version != input.ApplicationVersion {
			return ErrConflict
		}
		var old HealthProfile
		err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("application_id=?", app.ID).Take(&old).Error
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if old.Version != input.Version || old.Version == math.MaxInt64 {
			return ErrConflict
		}
		out = HealthProfile{ApplicationID: app.ID, TenantID: tenant, SiteID: app.SiteID, OwnerID: app.OwnerID, Enabled: input.Enabled, Method: p.Method, Path: p.Path, ExpectedStatus: p.ExpectedStatus, RoutingRevision: app.RoutingRevision, Version: old.Version + 1, UpdatedAt: time.Now().UTC()}
		if old.Version == 0 {
			err = tx.Create(&out).Error
		} else {
			r := tx.Model(&HealthProfile{}).Where("application_id=? AND version=?", app.ID, old.Version).Select("*").Updates(&out)
			err = r.Error
			if err == nil && r.RowsAffected != 1 {
				return ErrConflict
			}
		}
		if err != nil {
			return err
		}
		if err = revokeHealthDelegations(tx, app.ID); err != nil {
			return err
		}
		return writeAudit(tx, tenant, d.Principal().Subject, "applications.health.configure", app.ID)
	})
	return out, err
}

func revokeHealthDelegations(tx *gorm.DB, app string) error {
	_, err := revokeHealthAuthority(tx.Model(&healthDelegation{}).Where("application_id=? AND state=?", app, "active"))
	return err
}

// Used only under governance or stopped offline quarantine. Overflow cannot
// leave a delegation active or wrap its ABA revision.
func revokeHealthAuthority(selection *gorm.DB) (int64, error) {
	var exhausted int64
	if err := selection.Session(&gorm.Session{}).Where("version=?", int64(math.MaxInt64)).Count(&exhausted).Error; err != nil {
		return 0, err
	}
	if exhausted != 0 {
		return 0, ErrConflict
	}
	r := selection.Updates(map[string]any{"state": "revoked", "version": gorm.Expr("version+1"), "updated_at": time.Now().UTC()})
	return r.RowsAffected, r.Error
}

func resetHealthDelegations(tx *gorm.DB) (int64, error) {
	return revokeHealthAuthority(tx.Model(&healthDelegation{}).Where("state IN ?", []string{"active", "suspended"}))
}

func (s *Service) SetHealthSchedule(ctx context.Context, tenant, id string, input HealthScheduleInput) (HealthSchedule, error) {
	if input.ProfileVersion < 1 || input.ApplicationVersion < 1 {
		return HealthSchedule{}, ErrInvalid
	}
	var out HealthSchedule
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		app, d, err := s.lockHealthApplication(ctx, tx, tenant, id, "health.schedule")
		if err != nil {
			return err
		}
		if app.Version != input.ApplicationVersion {
			return ErrConflict
		}
		var profile HealthProfile
		if err = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("application_id=?", app.ID).Take(&profile).Error; err != nil {
			return notFound(err)
		}
		if profile.Version != input.ProfileVersion || profile.OwnerID != app.OwnerID || profile.RoutingRevision != app.RoutingRevision {
			return ErrConflict
		}
		if profile.Version == math.MaxInt64 {
			return ErrConflict
		}
		// Schedule mutations share the profile's optimistic revision. Two
		// dialogs based on the same read cannot silently replace/revoke each
		// other's opt-in, including an off -> on -> off ABA. No routing/proof
		// revision changes, and no new revision or grant survives audit failure.
		updated := tx.Model(&HealthProfile{}).Where("application_id=? AND version=?", app.ID, profile.Version).Updates(map[string]any{"version": profile.Version + 1, "updated_at": time.Now().UTC()})
		if updated.Error != nil {
			return updated.Error
		}
		if updated.RowsAffected != 1 {
			return ErrConflict
		}
		profile.Version++
		if err = revokeHealthDelegations(tx, app.ID); err != nil {
			return err
		}
		out = HealthSchedule{State: "revoked", ProfileVersion: profile.Version, LastRunState: "never"}
		if input.Enabled {
			if !profile.Enabled || !app.Enabled {
				return ErrConflict
			}
			var enabled int64
			if err = tx.Model(&Site{}).Where("id=? AND enabled=? AND deleted=?", app.SiteID, true, false).Count(&enabled).Error; err != nil {
				return err
			}
			if enabled != 1 {
				return ErrConflict
			}
			version, err := d.AuthorityVersion()
			if err != nil {
				return err
			}
			actor, err := access.SubjectUUID(d.Principal().Subject)
			if err != nil {
				return err
			}
			now := time.Now().UTC()
			row := healthDelegation{ID: uuid.NewString(), ApplicationID: app.ID, TenantID: tenant, SiteID: app.SiteID, OwnerID: app.OwnerID, ActorAccountID: actor, ProfileVersion: profile.Version, RoutingRevision: app.RoutingRevision, RequiredKeysVersion: identitystore.HealthRequiredKeysVersion, AuthorityVersion: version, State: "active", Version: 1, CreatedAt: now, UpdatedAt: now}
			if err = tx.Create(&row).Error; err != nil {
				return err
			}
			next := now.Add(healthInterval)
			out = HealthSchedule{Reference: row.ID, State: "active", Version: row.Version, ProfileVersion: row.ProfileVersion, LastRunState: "never", NextEligibleAt: &next}
		}
		return writeAudit(tx, tenant, d.Principal().Subject, "applications.health.schedule", app.ID)
	})
	return out, err
}
