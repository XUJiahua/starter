// Package auditread is an offline operator-only, bounded and read-only audit reader.
package auditread

import (
	"context"
	"errors"
	"fmt"
	starteraudit "github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/projects"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func Read(ctx context.Context, db *gorm.DB, tenant string, global bool, after string, limit int) ([]starteraudit.Event, error) {
	if (tenant == "") == !global || (tenant != "" && !projects.ValidTenant(tenant)) || limit < 1 || limit > 100 {
		return nil, fmt.Errorf("audit-read requires exactly one tenant or explicit global selection, limit 1..100")
	}
	q := db.WithContext(ctx).Model(&starteraudit.Event{})
	if !global {
		q = q.Where("tenant_id = ?", tenant)
	}
	if after != "" {
		if _, err := uuid.Parse(after); err != nil {
			return nil, fmt.Errorf("invalid audit cursor")
		}
		var cursor starteraudit.Event
		if err := q.Session(&gorm.Session{}).Where("id = ?", after).Take(&cursor).Error; err != nil {
			if errors.Is(err, gorm.ErrRecordNotFound) {
				return nil, fmt.Errorf("audit cursor not in selected scope")
			}
			return nil, fmt.Errorf("audit cursor unavailable")
		}
		q = q.Where("created_at > ? OR (created_at = ? AND id > ?)", cursor.CreatedAt, cursor.CreatedAt, cursor.ID)
	}
	rows := []starteraudit.Event{}
	if err := q.Order("created_at ASC, id ASC").Limit(limit).Find(&rows).Error; err != nil {
		return nil, fmt.Errorf("audit store unavailable")
	}
	return rows, nil
}
