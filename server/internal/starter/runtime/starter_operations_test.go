package runtime

import (
	starteraudit "github.com/XUJiahua/starter/server/internal/starter/audit"

	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"gorm.io/gorm"
	"strings"
	"testing"
)

func TestProductionLocalLogoutAndAuditRollback(t *testing.T) {
	for _, fault := range []bool{false, true} {
		t.Run(map[bool]string{false: "revoke", true: "audit_rollback"}[fault], func(t *testing.T) {
			f := attachmentSetup(t)
			// Blacklist schema is explicitly prepared by the fixture.
			suiteConfig.Starter.HeaderOnly = true
			suiteConfig.Starter.Operations = true
			suiteConfig.Starter.ObserveTokenEnv = "STARTER_TEST_OBSERVER"
			t.Setenv("STARTER_TEST_OBSERVER", strings.Repeat("s", 40))
			f.engine = Routers()
			if fault {
				mustAdmin(t, f.db.Callback().Create().Before("gorm:create").Register("reject_logout_audit", func(tx *gorm.DB) {
					if tx.Statement.Table == "starter_identity_audit_events" {
						tx.AddError(gorm.ErrInvalidTransaction)
					}
				}))
			}
			status := 200
			if fault {
				status = 503
			}
			w := f.call(t, 0, "POST", "/starter/auth/logout", "", status)
			if w.Header().Get("X-Request-ID") == "" {
				t.Fatal("missing correlation")
			}
			var count int64
			mustAdmin(t, f.db.Table("starter_sessions").Where("token_hash=?", passwordauth.Hash(f.tokens[0])).Count(&count).Error)
			if fault {
				if count != 1 {
					t.Fatal("partial blacklist write")
				}
				f.call(t, 0, "GET", "/starter/me", "", 200)
			} else {
				if count != 0 {
					t.Fatal("logout did not persist")
				}
				// Drop the local cache to prove revocation is persisted and independent of process cache.
				// No process cache: next request reads persisted revocation.
				f.call(t, 0, "GET", "/starter/me", "", 401)
				var a starteraudit.Event
				mustAdmin(t, f.db.Table("starter_identity_audit_events").Where("action = ?", "session.logout").Take(&a).Error)
				if a.RequestID != w.Header().Get("X-Request-ID") || a.TraceID == "" {
					t.Fatal(a)
				}
			}
		})
	}
}

func TestGeneratedWorkorderSharesRequestAuditContext(t *testing.T) {
	f := attachmentSetup(t)
	suiteConfig.Starter.Modules = []string{"workorders"}
	suiteConfig.Starter.Operations = true
	suiteConfig.Starter.ObserveTokenEnv = "STARTER_TEST_OBSERVER"
	t.Setenv("STARTER_TEST_OBSERVER", strings.Repeat("s", 40))
	f.engine = Routers()
	w := f.call(t, 0, "POST", "/starter/tenants/alpha/workorders", `{"title":"Correlation","status":"open","priority":1,"urgent":false}`, 200)
	var a starteraudit.Event
	mustAdmin(t, f.db.Where("action = ?", "workorders.create").Take(&a).Error)
	if a.RequestID == "" || a.RequestID != w.Header().Get("X-Request-ID") || a.TraceID == "" || a.SpanID == "" {
		t.Fatal(a)
	}
}
