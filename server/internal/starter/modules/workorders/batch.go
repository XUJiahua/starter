package workorders

import (
	"context"
	"slices"
	"time"

	authz "github.com/XUJiahua/starter/server/internal/starter/access"
	"gorm.io/gorm"
)

// A batch is a bounded list of exact revisions, never a saved query or a
// server-side grant. Preview and execution each authorize the caller anew.
const maxBatchItems = 100

type Revision struct {
	ID      string `json:"id"`
	Version int64  `json:"version"`
}

type StatusPreview struct {
	Revision
	TenantID string `json:"tenantId"`
	OwnerID  string `json:"ownerId"`
	Title    string `json:"title"`
	Status   string `json:"status"`
}

type Progress struct {
	Updated   int `json:"updated"`
	Skipped   int `json:"skipped"`
	Remaining int `json:"remaining"` // unattempted suffix; excludes a failed item
}

func checkItems(items []Revision) error {
	if len(items) == 0 || len(items) > maxBatchItems {
		return ErrInvalid
	}
	seen := make(map[string]bool, len(items))
	for _, item := range items {
		if !validID(item.ID) || seen[item.ID] || item.Version < 1 || item.Version >= 1<<53 {
			return ErrInvalid
		}
		seen[item.ID] = true
	}
	return nil
}

// PreviewStatus reads the selection under one read/update intersection.
// Never return a partial list if a revision is stale or a row is out of scope.
func (s *Service) PreviewStatus(ctx context.Context, tenant string, items []Revision) ([]StatusPreview, error) {
	if err := checkItems(items); err != nil {
		return nil, err
	}
	p, decision, err := access(ctx, s.db, tenant, "update")
	if err != nil {
		return nil, err
	}
	ids := make([]string, len(items))
	for i, item := range items {
		ids[i] = item.ID
	}
	var rows []StatusPreview
	err = scoped(s.db.WithContext(ctx), tenant, p, decision).Model(&Record{}).
		Select("id, version, tenant_id, owner_id, title, status").Where("id IN ?", ids).Find(&rows).Error
	if err != nil {
		return nil, err
	}
	if len(rows) != len(items) {
		return nil, ErrNotFound
	}
	byID := make(map[string]StatusPreview, len(rows))
	for _, row := range rows {
		byID[row.ID] = row
	}
	for i, item := range items {
		row, ok := byID[item.ID]
		if !ok {
			return nil, ErrNotFound
		}
		if row.Version != item.Version {
			return nil, ErrConflict
		}
		rows[i] = row
	}
	return rows, nil
}

// ChangeStatus checks the entire DTO before starting. Each item uses the same
// transaction, fresh Decision, locked pre-read and optimistic version contract
// as a single update. A failed commit may be indeterminate; never retry it.
func (s *Service) ChangeStatus(ctx context.Context, tenant string, items []Revision, status string) (Progress, error) {
	var progress Progress
	if checkItems(items) != nil || !slices.Contains(querySpec.Filters["status"].Values, status) {
		return progress, ErrInvalid
	}
	for i, item := range items {
		skip := false
		err := s.mutate(ctx, tenant, item.ID, item.Version, "update", func(tx *gorm.DB, row Record, decision authz.Decision) error {
			if row.Status == status {
				skip = true
				return nil
			}
			result := decision.Constrain(tx).Model(&Record{}).
				Where("id = ? AND version = ?", item.ID, item.Version).
				Updates(map[string]any{"status": status, "version": item.Version + 1, "updated_at": time.Now().UTC().Truncate(time.Microsecond)})
			if result.Error != nil {
				return result.Error
			}
			if result.RowsAffected != 1 {
				return ErrConflict
			}
			return audit(tx, tenant, currentActor(ctx), "workorders.update", item.ID)
		})
		if err != nil {
			progress.Remaining = len(items) - i - 1
			return progress, err
		}
		if skip {
			progress.Skipped++
		} else {
			progress.Updated++
		}
	}
	return progress, nil
}
