package tunnel

import (
	"context"
	"errors"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
)

func TestOwnerPermissionUpgradeIsExplicitVersionedAndNeverGrantsCustomRoles(t *testing.T) {
	f := setupService(t)
	var owner identitystore.Role
	if err := f.db.Where("tenant_id = ? AND builtin_key = ?", "alpha", "tenant_owner").Take(&owner).Error; err != nil {
		t.Fatal(err)
	}
	keys := []string{"tunnel.agents.artifact", "tunnel.agents.verify", "tunnel.applications.diagnostics"}
	if err := f.db.Where("role_id IN ? AND permission_key IN ?", []string{owner.ID, f.roles["alpha"]}, keys).Delete(&identitystore.Permission{}).Error; err != nil {
		t.Fatal(err)
	}
	plan, err := PlanOwnerPermissions(context.Background(), f.db, "alpha")
	if err != nil || len(plan.Missing) != 3 || plan.RoleID != owner.ID {
		t.Fatal("explicit upgrade plan did not identify exact missing owner keys")
	}
	if _, err = ApplyOwnerPermissions(context.Background(), f.db, "alpha", plan.SHA256, false); !errors.Is(err, ErrInvalid) {
		t.Fatal("upgrade did not require stopped deployment")
	}
	if _, err = ApplyOwnerPermissions(context.Background(), f.db, "beta", plan.SHA256, true); !errors.Is(err, ErrConflict) {
		t.Fatal("plan crossed tenant")
	}
	if _, err = ApplyOwnerPermissions(context.Background(), f.db, "alpha", plan.SHA256, true); err != nil {
		t.Fatal(err)
	}
	var current identitystore.Role
	if err = f.db.Where("id = ?", owner.ID).Take(&current).Error; err != nil || current.Version != owner.Version+1 {
		t.Fatal("owner permission version did not advance")
	}
	var count int64
	if err = f.db.Model(&identitystore.Permission{}).Where("role_id = ? AND permission_key IN ?", f.roles["alpha"], keys).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("custom role was automatically granted new permissions")
	}
	if _, err = ApplyOwnerPermissions(context.Background(), f.db, "alpha", plan.SHA256, true); !errors.Is(err, ErrConflict) {
		t.Fatal("old upgrade plan replayed")
	}
	ready, err := PlanOwnerPermissions(context.Background(), f.db, "alpha")
	if err != nil || len(ready.Missing) != 0 {
		t.Fatal("upgrade confirmation not authoritative")
	}
	if err = f.db.Model(&audit.Event{}).Where("tenant_id = ? AND action = ? AND resource_id = ?", "alpha", "tunnel.permissions.upgrade", owner.ID).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("permission upgrade not atomically audited exactly once")
	}
}

func TestOwnerPermissionUpgradeAuditRollbackPreservesRoleAndExplicitLowerRange(t *testing.T) {
	f := setupService(t)
	var role identitystore.Role
	if err := f.db.Where("tenant_id = ? AND builtin_key = ?", "alpha", "tenant_owner").Take(&role).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&identitystore.Permission{}).Where("role_id = ? AND permission_key = ?", role.ID, "tunnel.agents.artifact").Update("data_range", "own").Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Where("role_id = ? AND permission_key = ?", role.ID, "tunnel.agents.verify").Delete(&identitystore.Permission{}).Error; err != nil {
		t.Fatal(err)
	}
	plan, err := PlanOwnerPermissions(context.Background(), f.db, "alpha")
	if err != nil || len(plan.Missing) != 1 || plan.Missing[0] != "tunnel.agents.verify" {
		t.Fatal("plan widened an existing explicit lower range")
	}
	if err = f.db.Migrator().DropTable(&audit.Event{}); err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyOwnerPermissions(context.Background(), f.db, "alpha", plan.SHA256, true); err == nil {
		t.Fatal("unaudited permission upgrade accepted")
	}
	var retained identitystore.Role
	if err = f.db.Where("id = ?", role.ID).Take(&retained).Error; err != nil || retained.Version != role.Version {
		t.Fatal("failed upgrade changed role version")
	}
	var count int64
	if err = f.db.Model(&identitystore.Permission{}).Where("role_id = ? AND permission_key = ?", role.ID, "tunnel.agents.verify").Count(&count).Error; err != nil || count != 0 {
		t.Fatal("failed upgrade granted permission")
	}
	var p identitystore.Permission
	if err = f.db.Where("role_id = ? AND permission_key = ?", role.ID, "tunnel.agents.artifact").Take(&p).Error; err != nil || p.DataRange != "own" {
		t.Fatal("explicit lower range changed")
	}
}
