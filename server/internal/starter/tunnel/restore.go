package tunnel

import (
	"context"
	"math"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type MachineResetReport struct {
	Agents            int64  `json:"invalidatedAgents"`
	Credentials       int64  `json:"revokedDeviceCredentials"`
	Enrollments       int64  `json:"revokedEnrollments"`
	AuditID           string `json:"auditId"`
	Approvals         int64  `json:"invalidatedApprovals"`
	HealthDelegations int64  `json:"revokedHealthDelegations"`
}

// ResetMachineCredentials is an offline restore quarantine, never an HTTP or
// startup hook. The deployment's HTTP instances must already be stopped. The
// CLI combines it with identity/gateway resets in one transaction; the existing
// profile-switch reset deliberately continues to retain machine credentials.
func ResetMachineCredentials(ctx context.Context, db *gorm.DB, ackStopped bool) (MachineResetReport, error) {
	if db == nil || !ackStopped {
		return MachineResetReport{}, ErrInvalid
	}
	var report MachineResetReport
	err := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if e := tx.Exec("LOCK TABLE starter_tunnel_agents, starter_tunnel_enrollments, starter_tunnel_agent_approvals, starter_tunnel_health_delegations IN ACCESS EXCLUSIVE MODE").Error; e != nil {
				return e
			}
		}
		// Restored ingress proof cannot authorize a different deployment.
		if err := identityadmin.ResetTunnelProof(ctx, tx); err != nil {
			return err
		}
		active := func() *gorm.DB { return tx.Model(&Agent{}).Where("deleted=FALSE") }
		var count, credentials int64
		if e := active().Count(&count).Error; e != nil {
			return e
		}
		if e := active().Where("credential_hash <> ''").Count(&credentials).Error; e != nil {
			return e
		}
		changed := active().Where("generation < ? AND version < ?", int64(math.MaxInt64), int64(math.MaxInt64)).Updates(map[string]any{"credential_hash": "", "generation": gorm.Expr("generation+1"), "version": gorm.Expr("version+1"), "updated_at": time.Now().UTC()})
		if changed.Error != nil {
			return changed.Error
		}
		if changed.RowsAffected != count {
			return ErrConflict
		}
		enrollment := tx.Where("1=1").Delete(&enrollment{})
		if enrollment.Error != nil {
			return enrollment.Error
		}
		approvals, e := resetApprovals(tx)
		if e != nil {
			return e
		}
		health, err := resetHealthDelegations(tx)
		if err != nil {
			return err
		}
		report = MachineResetReport{Agents: changed.RowsAffected, Credentials: credentials, Enrollments: enrollment.RowsAffected, AuditID: uuid.NewString(), Approvals: approvals, HealthDelegations: health}
		return tx.Create(&audit.Event{ID: report.AuditID, Actor: "operator:starterctl", Action: "tunnel.credentials.reset", ResourceID: "restored-device-trust", CreatedAt: time.Now().UTC()}).Error
	})
	if err != nil {
		return MachineResetReport{}, err
	}
	return report, nil
}
