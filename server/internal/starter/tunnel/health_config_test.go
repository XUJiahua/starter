package tunnel

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func configuredHealth(t *testing.T) (*serviceFixture, Application, HealthProfile) {
	t.Helper()
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	createAgent(t, f, f.alice, site)
	app := createApp(t, f, f.alice, site, "edge.example")
	p, err := f.s.ConfigureHealth(f.alice, "alpha", app.ID, HealthProfileInput{Enabled: true, Method: "GET", Path: "/ready", ExpectedStatus: 204, ApplicationVersion: app.Version})
	if err != nil {
		t.Fatal(err)
	}
	return f, app, p
}

func TestHealthConfigDoesNotRevokeBusinessProofOrImplicitlyDelegate(t *testing.T) {
	f, app, p := configuredHealth(t)
	current, err := f.s.GetApplication(f.alice, "alpha", app.ID)
	if err != nil || current.Version != app.Version || current.RoutingRevision != app.RoutingRevision {
		t.Fatal("health settings changed routing", err)
	}
	if p.Method != "GET" || p.Path != "/ready" || p.Version != 1 {
		t.Fatal("explicit profile lost", p)
	}
	var n int64
	if err = f.db.Model(&healthDelegation{}).Count(&n).Error; err != nil || n != 0 {
		t.Fatal("configure implicitly created monitoring authority", err)
	}
	_, err = f.s.ConfigureHealth(f.bob, "alpha", app.ID, HealthProfileInput{Enabled: true, Version: p.Version, ApplicationVersion: app.Version})
	requireError(t, err, ErrNotFound)
	_, err = f.s.ConfigureHealth(f.alice, "beta", app.ID, HealthProfileInput{Version: p.Version, ApplicationVersion: app.Version})
	requireError(t, err, ErrNotFound)
	_, err = f.s.ConfigureHealth(context.Background(), "alpha", app.ID, HealthProfileInput{Version: p.Version, ApplicationVersion: app.Version})
	if err == nil {
		t.Fatal("missing authenticated actor accepted")
	}
	_, err = f.s.ConfigureHealth(f.alice, "alpha", app.ID, HealthProfileInput{Version: 0, ApplicationVersion: app.Version})
	requireError(t, err, ErrConflict)
	f.removePermission(t, "tunnel.applications.health.configure")
	_, err = f.s.ConfigureHealth(f.alice, "alpha", app.ID, HealthProfileInput{Version: p.Version, ApplicationVersion: app.Version})
	requireError(t, err, ErrForbidden)
}

func TestHealthDelegationHasOneSQLSnapshotAndNoBrowserPrincipal(t *testing.T) {
	f, app, p := configuredHealth(t)
	site, err := f.s.GetSite(f.alice, "alpha", app.SiteID)
	if err != nil {
		t.Fatal(err)
	}
	createApp(t, f, f.alice, site, "other.example")
	grant, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
	if err != nil {
		t.Fatal(err)
	}
	var reads atomic.Int64
	const hook = "health-delegation-single-statement"
	if err = f.db.Callback().Row().Before("gorm:row").Register(hook, func(tx *gorm.DB) {
		if strings.HasPrefix(strings.TrimSpace(tx.Statement.SQL.String()), "SELECT") {
			reads.Add(1)
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.db.Callback().Row().Remove(hook) })
	d, err := access.NewGuard(f.db, Spec).AuthorizeHealthDelegation(context.Background(), grant.Reference)
	if err != nil || reads.Load() != 1 || d.ApplicationID != app.ID || d.ProfileVersion != grant.ProfileVersion {
		t.Fatal("delegation did not qualify scope in exactly one SQL", err, reads.Load())
	}
	var apps []Application
	if err = d.ConstrainApplication(f.db.Model(&Application{})).Find(&apps).Error; err != nil || len(apps) != 1 || apps[0].ID != app.ID {
		t.Fatal("qualified Decision did not constrain owner", err)
	}
	_, err = access.NewGuard(f.db, Spec).AuthorizeHealthDelegation(context.Background(), uuid.NewString())
	requireError(t, err, access.ErrForbidden)
}

func TestHealthDelegationRevocationRegrantABANeedsExplicitNewOptIn(t *testing.T) {
	f, app, p := configuredHealth(t)
	input := HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version}
	grant, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, input)
	if err != nil {
		t.Fatal(err)
	}
	g := access.NewGuard(f.db, Spec)
	if _, err = g.AuthorizeHealthDelegation(context.Background(), grant.Reference); err != nil {
		t.Fatal(err)
	}
	key := "tunnel.applications.health.check"
	f.removePermission(t, key)
	_, err = g.AuthorizeHealthDelegation(context.Background(), grant.Reference)
	requireError(t, err, access.ErrForbidden)
	if err = f.db.Create(&identitystore.Permission{RoleID: f.roles["alpha"], RoleKind: "tenant", PermissionKey: key, DataRange: "own"}).Error; err != nil {
		t.Fatal(err)
	}
	if err = f.db.Table("starter_roles").Where("id=?", f.roles["alpha"]).Update("version", gorm.Expr("version+2")).Error; err != nil {
		t.Fatal(err)
	}
	_, err = g.AuthorizeHealthDelegation(context.Background(), grant.Reference)
	requireError(t, err, access.ErrForbidden)
	input.ProfileVersion = grant.ProfileVersion
	newGrant, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, input)
	if err != nil || newGrant.Reference == grant.Reference {
		t.Fatal("explicit opt-in must create new authority", err)
	}
	if _, err = g.AuthorizeHealthDelegation(context.Background(), newGrant.Reference); err != nil {
		t.Fatal(err)
	}
	_, err = g.AuthorizeHealthDelegation(context.Background(), grant.Reference)
	requireError(t, err, access.ErrForbidden)
}

func TestHealthDelegationCannotSurviveOwnerProfileOrTargetChange(t *testing.T) {
	for _, change := range []string{"owner", "site-owner", "profile", "target", "account", "membership"} {
		t.Run(change, func(t *testing.T) {
			f, app, p := configuredHealth(t)
			grant, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
			if err != nil {
				t.Fatal(err)
			}
			var row healthDelegation
			if err = f.db.Where("id=?", grant.Reference).Take(&row).Error; err != nil {
				t.Fatal(err)
			}
			switch change {
			case "owner":
				err = f.db.Model(&Application{}).Where("id=?", app.ID).Update("owner_id", "gva:"+uuid.NewString()).Error
			case "site-owner":
				err = f.db.Model(&Site{}).Where("id=?", app.SiteID).Update("owner_id", "gva:"+uuid.NewString()).Error
			case "profile":
				_, err = f.s.ConfigureHealth(f.alice, "alpha", app.ID, HealthProfileInput{Enabled: true, Path: "/new", Version: grant.ProfileVersion, ApplicationVersion: app.Version})
			case "target":
				err = f.db.Model(&Application{}).Where("id=?", app.ID).Update("routing_revision", gorm.Expr("routing_revision+1")).Error
			case "account":
				err = f.db.Table("starter_accounts").Where("id=?", row.ActorAccountID).Update("enabled", false).Error
			case "membership":
				err = f.db.Table("starter_tenant_members").Where("tenant_id=? AND account_id=?", "alpha", row.ActorAccountID).Update("enabled", false).Error
			}
			if err != nil {
				t.Fatal(err)
			}
			_, err = access.NewGuard(f.db, Spec).AuthorizeHealthDelegation(context.Background(), grant.Reference)
			requireError(t, err, access.ErrForbidden)
		})
	}
}

func TestHealthConfigurationAndDelegationAuditFailureRollBackTogether(t *testing.T) {
	f, app, p := configuredHealth(t)
	const hook = "health-audit-failure"
	if err := f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == (audit.Event{}).TableName() {
			tx.AddError(errors.New("synthetic audit failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.db.Callback().Create().Remove(hook) })
	if _, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version}); err == nil {
		t.Fatal("unaudited delegation committed")
	}
	var count int64
	if err := f.db.Model(&healthDelegation{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("delegation survived audit rollback", err)
	}
	if _, err := f.s.ConfigureHealth(f.alice, "alpha", app.ID, HealthProfileInput{Enabled: false, Version: p.Version, ApplicationVersion: app.Version}); err == nil {
		t.Fatal("unaudited profile committed")
	}
	after, err := f.s.HealthProfile(f.alice, "alpha", app.ID)
	if err != nil || after.Version != p.Version || !after.Enabled {
		t.Fatal("profile survived audit rollback", err)
	}
}

func TestHealthSiteReenableRequiresExplicitNewDelegation(t *testing.T) {
	f, app, p := configuredHealth(t)
	grant, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
	if err != nil {
		t.Fatal(err)
	}
	site, err := f.s.GetSite(f.alice, "alpha", app.SiteID)
	if err != nil {
		t.Fatal(err)
	}
	disabled, err := f.s.UpdateSite(f.alice, "alpha", site.ID, SiteInput{Title: site.Title, Enabled: false}, site.Version)
	if err != nil {
		t.Fatal(err)
	}
	_, err = access.NewGuard(f.db, Spec).AuthorizeHealthDelegation(context.Background(), grant.Reference)
	requireError(t, err, access.ErrForbidden)
	if _, err = f.s.UpdateSite(f.alice, "alpha", site.ID, SiteInput{Title: site.Title, Enabled: true}, disabled.Version); err != nil {
		t.Fatal(err)
	}
	_, err = access.NewGuard(f.db, Spec).AuthorizeHealthDelegation(context.Background(), grant.Reference)
	requireError(t, err, access.ErrForbidden)
}

func TestHealthStaleScheduleCannotRevokeNewerOptIn(t *testing.T) {
	f, app, p := configuredHealth(t)
	grant, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
	if err != nil {
		t.Fatal(err)
	}
	_, err = f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{ProfileVersion: p.Version, ApplicationVersion: app.Version})
	requireError(t, err, ErrConflict)
	if _, err = access.NewGuard(f.db, Spec).AuthorizeHealthDelegation(context.Background(), grant.Reference); err != nil {
		t.Fatal("stale mutation revoked a newer grant", err)
	}
}
