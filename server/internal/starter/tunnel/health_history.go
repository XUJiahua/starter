package tunnel

import (
	"context"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const (
	healthRetention      = 7 * 24 * time.Hour
	healthPerApplication = 1440
	healthGlobal         = 100000
	healthCleanupBatch   = 256
)

// HealthSample contains only finite telemetry. It cannot identify an address,
// DNS result, cookie, token or arbitrary upstream error. RoutingRevision and
// ProfileVersion distinguish historical observations from current proof.
type HealthSample struct {
	ID              string    `json:"id" gorm:"primaryKey"`
	ApplicationID   string    `json:"applicationId"`
	TenantID        string    `json:"-"`
	SiteID          string    `json:"-"`
	ProfileVersion  int64     `json:"profileVersion"`
	RoutingRevision int64     `json:"routingRevision"`
	ObservedAt      time.Time `json:"observedAt"`
	Online          bool      `json:"online"`
	Reachable       bool      `json:"reachable"`
	Healthy         *bool     `json:"healthy"`
	HTTPStatus      int       `json:"httpStatus,omitempty"`
	LatencyMS       int       `json:"latencyMs"`
	Code            string    `json:"code"`
	Stage           string    `json:"stage"`
	RequestID       string    `json:"requestId"`
}

func (HealthSample) TableName() string { return "starter_tunnel_health_samples" }

func healthUUID(value string) bool {
	id, err := uuid.Parse(value)
	return err == nil && id != uuid.Nil && id.String() == value
}

func validHealthSample(row HealthSample, now time.Time) bool {
	if !healthUUID(row.ID) || !healthUUID(row.ApplicationID) || !healthUUID(row.SiteID) || !healthUUID(row.RequestID) || row.ProfileVersion < 1 || row.RoutingRevision < 1 || row.LatencyMS < 0 || row.LatencyMS > 2000 || row.ObservedAt.After(now) || !row.ObservedAt.After(now.Add(-healthRetention)) {
		return false
	}
	switch row.Code + "/" + row.Stage {
	case "agent_offline/agent_connection":
		return !row.Online && !row.Reachable && row.Healthy == nil && row.HTTPStatus == 0
	case "target_unreachable/target_http", "target_http_unavailable/target_http", "target_tls_rejected/target_tls", "target_configuration_invalid/configuration":
		return row.Online && !row.Reachable && row.Healthy == nil && row.HTTPStatus == 0
	case "health_passed/target_http":
		return row.Online && row.Reachable && row.Healthy != nil && *row.Healthy && row.HTTPStatus >= 200 && row.HTTPStatus <= 599
	case "health_failed/target_http":
		return row.Online && row.Reachable && row.Healthy != nil && !*row.Healthy && row.HTTPStatus >= 200 && row.HTTPStatus <= 599
	}
	// Deferred, stale and unknown are outcomes, not health-failure samples.
	return false
}

func lockHealthCapacity(tx *gorm.DB) error {
	var row struct{ ID int }
	if err := tx.Table("starter_tunnel_health_capacity").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=1").Take(&row).Error; err != nil {
		return err
	}
	if row.ID != 1 {
		return ErrSchema
	}
	return nil
}

// Call only after governance and the operation's profile/delegation/final
// authority fences. This final capacity lock is never held across network I/O.
// A finite cleanup is committed even when logical capacity denies insertion.
func storeHealthSample(tx *gorm.DB, row HealthSample, now time.Time) (bool, error) {
	now = now.UTC()
	if !validHealthSample(row, now) {
		return false, ErrInvalid
	}
	if err := lockHealthCapacity(tx); err != nil {
		return false, err
	}
	if _, err := cleanupHealthSamples(tx, now); err != nil {
		return false, err
	}
	var counts struct{ Total, Application int64 }
	if err := tx.Raw(`SELECT
 (SELECT COUNT(*) FROM (SELECT id FROM starter_tunnel_health_samples LIMIT ?) bounded_global) AS total,
 (SELECT COUNT(*) FROM (SELECT id FROM starter_tunnel_health_samples WHERE application_id=? LIMIT ?) bounded_app) AS application`, healthGlobal+1, row.ApplicationID, healthPerApplication+1).Scan(&counts).Error; err != nil {
		return false, err
	}
	if counts.Total >= healthGlobal || counts.Application >= healthPerApplication {
		return false, nil
	}
	row.ObservedAt = row.ObservedAt.UTC()
	if err := tx.Create(&row).Error; err != nil {
		return false, err
	}
	return true, nil
}

// Requires the capacity lock; no loop, no all-row load and no current actor
// impersonation. Expired rows are invisible independently of cleanup progress.
func cleanupHealthSamples(tx *gorm.DB, now time.Time) (int64, error) {
	r := tx.Where("id IN (SELECT id FROM starter_tunnel_health_samples WHERE observed_at<=? ORDER BY observed_at,id LIMIT ?)", now.UTC().Add(-healthRetention), healthCleanupBatch).Delete(&HealthSample{})
	return r.RowsAffected, r.Error
}

// Independent bounded maintenance makes TTL progress even when no new sample
// can be admitted. A later scheduler may call this; it grants no sampling power.
func (s *Service) cleanupHealthHistory(ctx context.Context, now time.Time) (int64, error) {
	var count int64
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if err := lockHealthCapacity(tx); err != nil {
			return err
		}
		var err error
		count, err = cleanupHealthSamples(tx, now)
		return err
	})
	return count, err
}

// Authorization joins CURRENT app/site ownership before pagination. The sample
// intentionally has no historical owner field that could leak after transfer.
func (s *Service) HealthHistory(ctx context.Context, tenant, id string, window time.Duration, limit, offset int) ([]HealthSample, error) {
	if window != time.Hour && window != 24*time.Hour && window != healthRetention || limit < 1 || limit > 100 || offset < 0 || offset > healthGlobal {
		return nil, ErrInvalid
	}
	d, err := permission(ctx, s.db, tenant, "applications", "health.history")
	if err != nil {
		return nil, err
	}
	var app Application
	if err = scopedResource(s.db.WithContext(ctx), d, "applications").Where("id=?", id).Take(&app).Error; err != nil {
		return nil, notFound(err)
	}
	rows := []HealthSample{}
	// Reuse the same Decision and current resource scope inside the result SQL,
	// so an ownership change between the existence read and this query is safe.
	allowed := scopedResource(s.db.WithContext(ctx), d, "applications").Select("starter_tunnel_applications.id").Where("starter_tunnel_applications.id=?", id)
	err = s.db.WithContext(ctx).Where("tenant_id=? AND application_id IN (?) AND observed_at>?", tenant, allowed, time.Now().UTC().Add(-window)).Order("observed_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, err
}
