package tunnel

import (
	"context"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type GatewayResetReport struct {
	Tickets           int64  `json:"revokedTickets"`
	Sessions          int64  `json:"revokedGatewaySessions"`
	LogoutPending     int64  `json:"revokedLogoutPending"`
	AuditID           string `json:"auditId"`
	Approvals         int64  `json:"invalidatedApprovals"`
	HealthDelegations int64  `json:"revokedHealthDelegations"`
}

// ResetGatewaySessions is an explicit offline operator operation. All HTTP
// processes must be stopped before changing a control profile or restoring DB
// state; it is never an enabled/disabled startup hook. Device data is retained.
func ResetGatewaySessions(ctx context.Context, db *gorm.DB, ackStopped bool) (GatewayResetReport, error) {
	if db == nil || !ackStopped {
		return GatewayResetReport{}, ErrInvalid
	}
	var report GatewayResetReport
	e := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if e := tx.Exec("LOCK TABLE starter_tunnel_tickets, starter_tunnel_logout_pending, starter_tunnel_sessions, starter_tunnel_agent_approvals, starter_tunnel_health_delegations IN ACCESS EXCLUSIVE MODE").Error; e != nil {
				return e
			}
		}
		tickets := tx.Where("1=1").Delete(&ticket{})
		if tickets.Error != nil {
			return tickets.Error
		}
		pending := tx.Where("1=1").Delete(&gatewayLogoutPending{})
		if pending.Error != nil {
			return pending.Error
		}
		sessions := tx.Where("1=1").Delete(&gatewaySession{})
		if sessions.Error != nil {
			return sessions.Error
		}
		approvals, err := resetApprovals(tx)
		if err != nil {
			return err
		}
		health, err := resetHealthDelegations(tx)
		if err != nil {
			return err
		}
		report = GatewayResetReport{Tickets: tickets.RowsAffected, Sessions: sessions.RowsAffected, LogoutPending: pending.RowsAffected, AuditID: uuid.NewString(), Approvals: approvals, HealthDelegations: health}
		return tx.Create(&audit.Event{ID: report.AuditID, Actor: "operator:starterctl", Action: "tunnel.sessions.reset", ResourceID: "gateway-tickets-and-sessions", CreatedAt: time.Now().UTC()}).Error
	})
	if e != nil {
		return GatewayResetReport{}, e
	}
	return report, nil
}
