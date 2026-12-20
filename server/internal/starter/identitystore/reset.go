package identitystore

import (
	"context"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"time"
)

type ResetReport struct {
	Sessions       int64  `json:"revokedSessions"`
	Flows          int64  `json:"revokedFlows"`
	LogoutStates   int64  `json:"revokedLogoutStates"`
	ProviderChecks int64  `json:"revokedProviderChecks"`
	AuditID        string `json:"auditId"`
}

// ResetSessions is offline only. All deployment processes must be stopped;
// table locks cannot fence an already validated exchange after this transaction.
// Provider records/secret keys and account/role bindings are deliberately retained.
func ResetSessions(ctx context.Context, db *gorm.DB, ackStopped bool) (ResetReport, error) {
	if db == nil || !ackStopped {
		return ResetReport{}, ErrInvalid
	}
	var result ResetReport
	e := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if e := tx.Exec("LOCK TABLE starter_sessions, starter_oidc_flows, starter_oidc_logout_states, starter_oidc_provider_checks IN ACCESS EXCLUSIVE MODE").Error; e != nil {
				return e
			}
		}
		// Link flows reference sessions with ON DELETE CASCADE; count and delete
		// them first so the structured report includes every invalidated flow.
		flows := tx.Where("1=1").Delete(&Flow{})
		if flows.Error != nil {
			return flows.Error
		}
		logoutStates := tx.Where("1=1").Delete(&LogoutState{})
		if logoutStates.Error != nil {
			return logoutStates.Error
		}
		sessions := tx.Where("1=1").Delete(&Session{})
		if sessions.Error != nil {
			return sessions.Error
		}
		checks := tx.Where("1=1").Delete(&ProviderCheck{})
		if checks.Error != nil {
			return checks.Error
		}
		result = ResetReport{Sessions: sessions.RowsAffected, Flows: flows.RowsAffected, LogoutStates: logoutStates.RowsAffected, ProviderChecks: checks.RowsAffected, AuditID: uuid.NewString()}
		return tx.Create(&audit.Event{ID: result.AuditID, Actor: "operator:starterctl", Action: "identity.sessions.reset", ResourceID: "deployment-sessions", CreatedAt: time.Now().UTC()}).Error
	})
	if e != nil {
		return ResetReport{}, e
	}
	return result, nil
}
