package tunnel

import (
	"context"
	"errors"
	"math"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/audit"
)

// This restores one old row to expose the trust hazard. It is deliberately not
// evidence of whole pg_dump/restore, which has its own production delivery gate.
func TestOfflineRestoredMachineTrustQuarantinePreservesTopology(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	app := createApp(t, f, f.alice, site, "edge.example")
	material, e := f.s.RotateAgent(f.alice, "alpha", agent.ID, 1)
	if e != nil {
		t.Fatal("rotation failed")
	}
	credential, e := f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, material.Token)
	if e != nil {
		t.Fatal("registration failed")
	}
	var snapshot Agent
	if e = f.db.Where("id=?", agent.ID).Take(&snapshot).Error; e != nil {
		t.Fatal("snapshot failed")
	}
	if e = f.s.RevokeAgent(f.alice, "alpha", agent.ID, snapshot.Version); e != nil {
		t.Fatal("revoke failed")
	}
	if _, e = f.s.AuthenticateAgent(context.Background(), credential.Secret); e == nil {
		t.Fatal("revoked machine accepted")
	}
	if e = f.db.Save(&snapshot).Error; e != nil {
		t.Fatal("old row fixture restore failed")
	}
	if _, e = f.s.AuthenticateAgent(context.Background(), credential.Secret); e != nil {
		t.Fatal("fixture did not reproduce restored old trust")
	}
	other := createSite(t, f, f.alice, "alpha")
	pending := createAgent(t, f, f.alice, other)
	enrollment, e := f.s.RotateAgent(f.alice, "alpha", pending.ID, 1)
	if e != nil {
		t.Fatal("pending material failed")
	}
	var pendingCount int64
	if e = f.db.Table("starter_tunnel_enrollments").Count(&pendingCount).Error; e != nil {
		t.Fatal("fixture count failed")
	}
	if _, e = ResetMachineCredentials(context.Background(), f.db, false); !errors.Is(e, ErrInvalid) {
		t.Fatal("missing stopped acknowledgement accepted")
	}
	report, e := ResetMachineCredentials(context.Background(), f.db, true)
	if e != nil || report.Agents != 2 || report.Credentials != 1 || report.Enrollments != pendingCount || report.AuditID == "" {
		t.Fatal("machine trust reset incomplete")
	}
	if _, e = f.s.AuthenticateAgent(context.Background(), credential.Secret); e == nil {
		t.Fatal("restored old credential survived quarantine")
	}
	if _, e = f.s.RegisterAgent(context.Background(), "alpha", other.ID, pending.ID, enrollment.Token); e == nil {
		t.Fatal("restored enrollment survived quarantine")
	}
	var after Agent
	if e = f.db.Where("id=?", agent.ID).Take(&after).Error; e != nil {
		t.Fatal("persistent device missing")
	}
	if after.CredentialHash != "" || after.Generation != snapshot.Generation+1 || after.Version != snapshot.Version+1 || after.SiteID != snapshot.SiteID || after.TenantID != snapshot.TenantID || after.OwnerID != snapshot.OwnerID || after.Enabled != snapshot.Enabled || after.Deleted != snapshot.Deleted || after.Title != snapshot.Title {
		t.Fatal("persistent topology or invalidation generation changed incorrectly")
	}
	if _, e = f.s.GetSite(f.alice, "alpha", site.ID); e != nil {
		t.Fatal("persistent site unavailable")
	}
	afterApp, e := f.s.GetApplication(f.alice, "alpha", app.ID)
	if e != nil || afterApp.TargetURL != app.TargetURL || afterApp.PublicHost != app.PublicHost {
		t.Fatal("persistent application changed")
	}
	fresh, e := f.s.RotateAgent(f.alice, "alpha", agent.ID, after.Version)
	if e != nil {
		t.Fatal("explicit fresh approval failed")
	}
	if _, e = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, fresh.Token); e != nil {
		t.Fatal("fresh registration failed")
	}
}

func TestOfflineMachineQuarantineAuditAndCounterFailuresRollBack(t *testing.T) {
	for _, kind := range []string{"audit", "generation", "version"} {
		t.Run(kind, func(t *testing.T) {
			f := setupService(t)
			site := createSite(t, f, f.alice, "alpha")
			agent := createAgent(t, f, f.alice, site)
			material, e := f.s.RotateAgent(f.alice, "alpha", agent.ID, 1)
			if e != nil {
				t.Fatal("material failed")
			}
			if kind == "audit" {
				if e = f.db.Migrator().DropTable(&audit.Event{}); e != nil {
					t.Fatal("audit fault failed")
				}
			} else {
				if e = f.db.Table("starter_tunnel_agents").Where("id=?", agent.ID).Update(kind, int64(math.MaxInt64)).Error; e != nil {
					t.Fatal("counter fault failed")
				}
			}
			var before Agent
			if e = f.db.Where("id=?", agent.ID).Take(&before).Error; e != nil {
				t.Fatal("before state failed")
			}
			if _, e = ResetMachineCredentials(context.Background(), f.db, true); e == nil {
				t.Fatal("unaudited or overflowing reset committed")
			}
			var after Agent
			if e = f.db.Where("id=?", agent.ID).Take(&after).Error; e != nil || after.Generation != before.Generation || after.Version != before.Version || after.CredentialHash != before.CredentialHash {
				t.Fatal("failed reset mutated device")
			}
			var count int64
			if e = f.db.Table("starter_tunnel_enrollments").Where("token_hash=?", tokenHash("enrollment", material.Token)).Count(&count).Error; e != nil || count != 1 {
				t.Fatal("failed reset deleted enrollment")
			}
		})
	}
}
