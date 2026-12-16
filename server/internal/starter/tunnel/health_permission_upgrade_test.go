package tunnel

import (
	"context"
	"errors"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"gorm.io/gorm"
)

func TestHealthOwnerPermissionUpgradeIsSeparateExplicitAndAudited(t *testing.T) {
	f := setupService(t)
	var owner identitystore.Role
	if err := f.db.Where("tenant_id='alpha' AND builtin_key='tenant_owner'").Take(&owner).Error; err != nil {
		t.Fatal(err)
	}
	keys := []string{"tunnel.applications.health.configure", "tunnel.applications.health.check", "tunnel.applications.health.history", "tunnel.applications.health.schedule"}
	if err := f.db.Where("role_id IN ? AND permission_key IN ?", []string{owner.ID, f.roles["alpha"]}, keys).Delete(&identitystore.Permission{}).Error; err != nil {
		t.Fatal(err)
	}
	old, err := PlanOwnerPermissions(context.Background(), f.db, "alpha")
	if err != nil || len(old.Missing) != 0 {
		t.Fatal("old three-key P2 plan changed", err)
	}
	plan, err := PlanHealthOwnerPermissions(context.Background(), f.db, "alpha")
	if err != nil || len(plan.Missing) != 4 || plan.Format == old.Format {
		t.Fatal("health requires separate explicit fixed-key plan", err)
	}
	if _, err = ApplyHealthOwnerPermissions(context.Background(), f.db, "alpha", plan.SHA256, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("health grant omitted stopped acknowledgement")
	}
	if _, err = ApplyOwnerPermissions(context.Background(), f.db, "alpha", plan.SHA256, true); !errors.Is(err, ErrConflict) {
		t.Fatal("health plan crossed old P2 command")
	}
	if _, err = ApplyHealthOwnerPermissions(context.Background(), f.db, "beta", plan.SHA256, true); !errors.Is(err, ErrConflict) {
		t.Fatal("health plan crossed tenant")
	}
	if _, err = ApplyHealthOwnerPermissions(context.Background(), f.db, "alpha", plan.SHA256, true); err != nil {
		t.Fatal(err)
	}
	var current identitystore.Role
	if err = f.db.Where("id=?", owner.ID).Take(&current).Error; err != nil || current.Version != owner.Version+1 {
		t.Fatal("owner health grant lacked role version", err)
	}
	var count int64
	if err = f.db.Model(&identitystore.Permission{}).Where("role_id=? AND permission_key IN ?", f.roles["alpha"], keys).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("health was automatically assigned to custom role", err)
	}
	if err = f.db.Model(&audit.Event{}).Where("resource_id=? AND action='tunnel.permissions.health.upgrade'", owner.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("health grant not audited exactly once", err)
	}
	if _, err = ApplyHealthOwnerPermissions(context.Background(), f.db, "alpha", plan.SHA256, true); !errors.Is(err, ErrConflict) {
		t.Fatal("stale health plan replayed")
	}
}

func TestHealthOwnerPermissionAuditRollbackAndExplicitLowerRange(t *testing.T) {
	f := setupService(t)
	var owner identitystore.Role
	if err := f.db.Where("tenant_id='alpha' AND builtin_key='tenant_owner'").Take(&owner).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Where("role_id=? AND permission_key=?", owner.ID, "tunnel.applications.health.schedule").Delete(&identitystore.Permission{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&identitystore.Permission{}).Where("role_id=? AND permission_key=?", owner.ID, "tunnel.applications.health.check").Update("data_range", "own").Error; err != nil {
		t.Fatal(err)
	}
	plan, err := PlanHealthOwnerPermissions(context.Background(), f.db, "alpha")
	if err != nil || len(plan.Missing) != 1 {
		t.Fatal("existing explicit lower range would be replaced", err)
	}
	const hook = "health-owner-audit-fault"
	if err = f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == (audit.Event{}).TableName() {
			tx.AddError(errors.New("synthetic audit failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.db.Callback().Create().Remove(hook) })
	if _, err = ApplyHealthOwnerPermissions(context.Background(), f.db, "alpha", plan.SHA256, true); err == nil {
		t.Fatal("unaudited health upgrade committed")
	}
	var current identitystore.Role
	if err = f.db.Where("id=?", owner.ID).Take(&current).Error; err != nil || current.Version != owner.Version {
		t.Fatal("role version survived rollback", err)
	}
	var count int64
	if err = f.db.Model(&identitystore.Permission{}).Where("role_id=? AND permission_key=?", owner.ID, "tunnel.applications.health.schedule").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("grant survived audit rollback", err)
	}
}
