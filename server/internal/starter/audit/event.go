// Package audit owns the shared transactional audit record, independent of business modules.
package audit

import (
	"github.com/XUJiahua/starter/server/internal/starter/requestmeta"
	"gorm.io/gorm"
	"time"
)

type Event struct {
	RequestID  string    `json:"requestId"`
	TraceID    string    `json:"traceId"`
	SpanID     string    `json:"spanId"`
	ID         string    `json:"id" gorm:"primaryKey"`
	TenantID   string    `json:"tenantId"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	ResourceID string    `json:"resourceId"`
	CreatedAt  time.Time `json:"createdAt"`
}

func (Event) TableName() string { return "starter_audit_events" }
func (a *Event) BeforeCreate(tx *gorm.DB) error {
	ids := requestmeta.From(tx.Statement.Context)
	a.RequestID, a.TraceID, a.SpanID = ids.RequestID, ids.TraceID, ids.SpanID
	return nil
}
