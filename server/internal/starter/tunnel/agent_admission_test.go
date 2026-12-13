package tunnel

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func registeredApprovalFixture(t *testing.T) (*serviceFixture, Site, Agent, Application) {
	t.Helper()
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	app := createApp(t, f, f.alice, site, "edge.example")
	material, err := f.s.RotateAgent(f.alice, "alpha", agent.ID, agent.Version)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, material.Token); err != nil {
		t.Fatal(err)
	}
	agent, err = f.s.GetAgent(f.alice, "alpha", agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	return f, site, agent, app
}

func TestAgentApprovalCommitsOnceAndDoesNotLeaseVerifierEmployment(t *testing.T) {
	f, site, agent, _ := registeredApprovalFixture(t)
	start, err := f.s.captureApproval(f.alice, "alpha", agent.ID, VerifyInput{agent.Version, 0})
	if err != nil {
		t.Fatal(err)
	}
	hello := testConnectionHello()
	approved, err := f.s.commitApproval(f.alice, start, hello, func() bool { return true })
	if err != nil || approved.Version != 1 || !approved.Approved || approved.TargetsHash != start.TargetsHash {
		t.Fatal("approval did not atomically commit", err)
	}
	if _, err = f.s.commitApproval(f.alice, start, hello, func() bool { return true }); !errors.Is(err, ErrConflict) {
		t.Fatal("unknown committed mutation replayed")
	}
	var audits int64
	if err = f.db.Model(&audit.Event{}).Where("action = ? AND resource_id = ?", "tunnel.agents.verify", agent.ID).Count(&audits).Error; err != nil || audits != 1 {
		t.Fatal("approval audit duplicated or missing")
	}
	p, _ := identity.FromContext(f.alice)
	if err = f.db.Model(&identitystore.Account{}).Where("id = ?", strings.TrimPrefix(p.Subject, "gva:")).Updates(map[string]any{"enabled": false, "version": gorm.Expr("version+1")}).Error; err != nil {
		t.Fatal(err)
	}
	id := AgentIdentity{TenantID: "alpha", SiteID: site.ID, AgentID: agent.ID, Generation: agent.Generation}
	if _, err = f.s.approvedConfig(context.Background(), id, hello); err != nil {
		t.Fatal("verifier departure revoked other visitors' approved configuration")
	}
	wrong := hello
	wrong.ConfigHash = strings.Repeat("e", 64)
	if _, err = f.s.approvedConfig(context.Background(), id, wrong); !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("changed config reused approval")
	}
}

func TestAgentApprovalRejectsAuthorityAndTargetABA(t *testing.T) {
	f, site, agent, app := registeredApprovalFixture(t)
	read := func() approvalCapture {
		t.Helper()
		c, e := f.s.captureApproval(f.alice, "alpha", agent.ID, VerifyInput{agent.Version, 0})
		if e != nil {
			t.Fatal(e)
		}
		return c
	}
	start := read()
	if err := f.db.Model(&identitystore.Role{}).Where("id = ?", f.roles["alpha"]).Update("version", gorm.Expr("version+2")).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.commitApproval(f.alice, start, testConnectionHello(), func() bool { return true }); !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("same effective authority hid ABA")
	}
	start = read()
	in := appInput(site, "edge.example")
	in.TargetURL = "http://private.example:9090"
	changed, err := f.s.UpdateApplication(f.alice, "alpha", app.ID, in, app.Version)
	if err != nil {
		t.Fatal(err)
	}
	in.TargetURL = app.TargetURL
	if _, err = f.s.UpdateApplication(f.alice, "alpha", app.ID, in, changed.Version); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.commitApproval(f.alice, start, testConnectionHello(), func() bool { return true }); !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("same final target hid safety ABA")
	}
	var count int64
	f.db.Model(&agentApproval{}).Count(&count)
	if count != 0 {
		t.Fatal("failed verification left durable approval")
	}
}

func TestAgentApprovalFullSetAndIndependentPermissions(t *testing.T) {
	f, site, agent, app := registeredApprovalFixture(t)
	input := VerifyInput{agent.Version, 0}
	if _, err := f.s.captureApproval(f.bob, "alpha", agent.ID, input); !errors.Is(err, ErrNotFound) {
		t.Fatal("same tenant foreign owner verified agent")
	}
	if _, err := f.s.captureApproval(f.alice, "beta", agent.ID, input); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign tenant verified agent")
	}
	if _, err := f.s.captureApproval(context.Background(), "alpha", agent.ID, input); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatal("anonymous verification accepted")
	}
	for _, key := range []string{"tunnel.agents.verify", "tunnel.applications.probe"} {
		var permission identitystore.Permission
		if err := f.db.Where("role_id = ? AND permission_key = ?", f.roles["alpha"], key).Take(&permission).Error; err != nil {
			t.Fatal(err)
		}
		if err := f.db.Delete(&permission).Error; err != nil {
			t.Fatal(err)
		}
		if _, err := f.s.captureApproval(f.alice, "alpha", agent.ID, input); !errors.Is(err, ErrForbidden) {
			t.Fatal("missing independent permission accepted")
		}
		if err := f.db.Create(&permission).Error; err != nil {
			t.Fatal(err)
		}
	}
	// A controlled explicit legacy/import fixture with another owner under the
	// same site must refuse the whole set, never verify just the visible rows.
	foreign := app
	foreign.ID = uuid.NewString()
	foreign.PublicHost = "other.example"
	foreign.PublicHostname = "other.example"
	p, _ := identity.FromContext(f.bob)
	foreign.OwnerID = p.Subject
	if err := f.db.Create(&foreign).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.captureApproval(f.alice, "alpha", agent.ID, input); !errors.Is(err, ErrForbidden) {
		t.Fatal("partial visible target set approved")
	}
	if err := f.db.Model(&Application{}).Where("site_id = ?", site.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.captureApproval(f.alice, "alpha", agent.ID, input); !errors.Is(err, ErrNoTargets) {
		t.Fatal("empty set created fake usable proof")
	}
}

func TestAgentApprovalAuditRollbackAndConnectionFence(t *testing.T) {
	f, _, agent, _ := registeredApprovalFixture(t)
	start, err := f.s.captureApproval(f.alice, "alpha", agent.ID, VerifyInput{agent.Version, 0})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.commitApproval(f.alice, start, testConnectionHello(), func() bool { return false }); !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("detached connection committed old network result")
	}
	if err = f.db.Migrator().DropTable(&audit.Event{}); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.commitApproval(f.alice, start, testConnectionHello(), func() bool { return true }); err == nil {
		t.Fatal("unaudited approval committed")
	}
	var count int64
	f.db.Model(&agentApproval{}).Count(&count)
	if count != 0 {
		t.Fatal("audit failure persisted approval")
	}
}

func TestAgentApprovalVersionedWithdrawalAndOfflineResets(t *testing.T) {
	f, site, agent, _ := registeredApprovalFixture(t)
	start, err := f.s.captureApproval(f.alice, "alpha", agent.ID, VerifyInput{agent.Version, 0})
	if err != nil {
		t.Fatal(err)
	}
	hello := testConnectionHello()
	approval, err := f.s.commitApproval(f.alice, start, hello, func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	if err = f.s.revokeApproval(f.alice, "alpha", agent.ID, approval.Version); err != nil {
		t.Fatal(err)
	}
	change := f.changes[len(f.changes)-1]
	if change.Resource != "approvals" || change.ID != agent.ID || change.SiteID != site.ID || change.Generation != agent.Generation || change.ApprovalRevision != approval.Version+1 {
		t.Fatal("withdrawal event not bound to committed agent generation and approval revision")
	}
	id := AgentIdentity{TenantID: "alpha", SiteID: site.ID, AgentID: agent.ID, Generation: agent.Generation}
	if _, err = f.s.approvedConfig(context.Background(), id, hello); err == nil {
		t.Fatal("withdrawn approval usable")
	}
	if err = f.s.revokeApproval(f.alice, "alpha", agent.ID, approval.Version); !errors.Is(err, ErrConflict) {
		t.Fatal("stale revocation accepted")
	}
	start, err = f.s.captureApproval(f.alice, "alpha", agent.ID, VerifyInput{agent.Version, 2})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.commitApproval(f.alice, start, hello, func() bool { return true }); err != nil {
		t.Fatal(err)
	}
	reset, err := ResetGatewaySessions(context.Background(), f.db, true)
	if err != nil || reset.Approvals != 1 {
		t.Fatal("profile reset did not invalidate approval", err)
	}
	if _, err = f.s.approvedConfig(context.Background(), id, hello); err == nil {
		t.Fatal("profile reset retained machine approval")
	}
	// A profile reset preserves the valid credential, enabling a fresh human
	// approval rather than unnecessary registration/rotation on ordinary upgrade.
	retained, err := f.s.GetAgent(f.alice, "alpha", agent.ID)
	if err != nil || retained.CredentialHash == "" || retained.Generation != agent.Generation {
		t.Fatal("profile reset destroyed unrelated registration")
	}
}

func TestAgentApprovalWithdrawalAuditRollbackDoesNotPublishChange(t *testing.T) {
	f, _, agent, _ := registeredApprovalFixture(t)
	start, err := f.s.captureApproval(f.alice, "alpha", agent.ID, VerifyInput{agent.Version, 0})
	if err != nil {
		t.Fatal(err)
	}
	approved, err := f.s.commitApproval(f.alice, start, testConnectionHello(), func() bool { return true })
	if err != nil {
		t.Fatal(err)
	}
	baseline := len(f.changes)
	if err = f.db.Migrator().DropTable(&audit.Event{}); err != nil {
		t.Fatal(err)
	}
	if err = f.s.revokeApproval(f.alice, "alpha", agent.ID, approved.Version); err == nil {
		t.Fatal("unaudited withdrawal committed")
	}
	var current agentApproval
	if err = f.db.Where("agent_id = ?", agent.ID).Take(&current).Error; err != nil || !current.Approved || current.Version != approved.Version {
		t.Fatal("failed withdrawal did not roll back")
	}
	if len(f.changes) != baseline {
		t.Fatal("rollback published withdrawal event")
	}
}
