package tunnel

import (
	"context"
	"math"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"gorm.io/gorm"
)

type OwnerPermissionPlan struct {
	Format      string   `json:"format"`
	TenantID    string   `json:"tenantId"`
	RoleID      string   `json:"roleId"`
	RoleVersion int64    `json:"roleVersion"`
	Missing     []string `json:"missing"`
	SHA256      string   `json:"sha256"`
}

type ownerPermissionFamily int

const (
	ownerP2 ownerPermissionFamily = iota
	ownerHealth
)

func ownerPermissionPlan(tx *gorm.DB, tenant string) (OwnerPermissionPlan, identitystore.Role, error) {
	return ownerPermissionFamilyPlan(tx, tenant, ownerP2)
}
func ownerPermissionFamilyPlan(tx *gorm.DB, tenant string, family ownerPermissionFamily) (OwnerPermissionPlan, identitystore.Role, error) {
	var role identitystore.Role
	if !access.ValidTenant(tenant) {
		return OwnerPermissionPlan{}, role, ErrInvalid
	}
	var t identitystore.Tenant
	if err := tx.Where("id = ?", tenant).Take(&t).Error; err != nil {
		return OwnerPermissionPlan{}, role, notFound(err)
	}
	if err := tx.Where("kind = ? AND tenant_id = ? AND builtin_key = ?", "tenant", tenant, "tenant_owner").Take(&role).Error; err != nil {
		return OwnerPermissionPlan{}, role, notFound(err)
	}
	keys := []string{"tunnel.agents.artifact", "tunnel.agents.verify", "tunnel.applications.diagnostics"}
	format := "starter-tunnel-owner-permissions/v1"
	if family == ownerHealth {
		keys = []string{"tunnel.applications.health.configure", "tunnel.applications.health.check", "tunnel.applications.health.history", "tunnel.applications.health.schedule"}
		format = "starter-tunnel-health-owner-permissions/v1"
	} else if family != ownerP2 {
		return OwnerPermissionPlan{}, role, ErrInvalid
	}
	var existing []identitystore.Permission
	if err := tx.Where("role_id = ? AND role_kind = ? AND permission_key IN ?", role.ID, "tenant", keys).Order("permission_key").Find(&existing).Error; err != nil {
		return OwnerPermissionPlan{}, role, err
	}
	plan := OwnerPermissionPlan{Format: format, TenantID: tenant, RoleID: role.ID, RoleVersion: role.Version, Missing: []string{}}
	for _, key := range keys {
		present := false
		for _, p := range existing {
			if p.PermissionKey == key {
				present = true
			}
		}
		if !present {
			plan.Missing = append(plan.Missing, key)
		}
	}
	plan.SHA256 = digestJSON(struct {
		Plan     OwnerPermissionPlan
		Tenant   identitystore.Tenant
		Enabled  bool
		Existing []identitystore.Permission
	}{plan, t, role.Enabled, existing})
	return plan, role, nil
}

// PlanOwnerPermissions is an operator-only offline read. It never creates a
// tenant, role or assignment and never synchronizes custom role permissions.
func PlanOwnerPermissions(ctx context.Context, db *gorm.DB, tenant string) (OwnerPermissionPlan, error) {
	var plan OwnerPermissionPlan
	err := identitystore.Locked(ctx, db, func(tx *gorm.DB) error { var err error; plan, _, err = ownerPermissionPlan(tx, tenant); return err })
	return plan, err
}

// ApplyOwnerPermissions adds only the three explicitly listed missing P2 keys
// to this existing builtin owner. A current lower range is preserved. There is
// no HTTP/startup hook; stopped deployment + exact plan hash is mandatory.
func ApplyOwnerPermissions(ctx context.Context, db *gorm.DB, tenant, expected string, ackStopped bool) (OwnerPermissionPlan, error) {
	return applyOwnerPermissionFamily(ctx, db, tenant, expected, ackStopped, ownerP2)
}

// Separate explicit operator opt-in; the existing P2 plan remains three keys.
func PlanHealthOwnerPermissions(ctx context.Context, db *gorm.DB, tenant string) (OwnerPermissionPlan, error) {
	var plan OwnerPermissionPlan
	err := identitystore.Locked(ctx, db, func(tx *gorm.DB) error {
		var e error
		plan, _, e = ownerPermissionFamilyPlan(tx, tenant, ownerHealth)
		return e
	})
	return plan, err
}
func ApplyHealthOwnerPermissions(ctx context.Context, db *gorm.DB, tenant, expected string, ackStopped bool) (OwnerPermissionPlan, error) {
	return applyOwnerPermissionFamily(ctx, db, tenant, expected, ackStopped, ownerHealth)
}
func applyOwnerPermissionFamily(ctx context.Context, db *gorm.DB, tenant, expected string, ackStopped bool, family ownerPermissionFamily) (OwnerPermissionPlan, error) {
	if !ackStopped || !agentmeta.Digest(expected, 32) {
		return OwnerPermissionPlan{}, ErrInvalid
	}
	var out OwnerPermissionPlan
	err := identitystore.Locked(ctx, db, func(tx *gorm.DB) error {
		plan, role, err := ownerPermissionFamilyPlan(tx, tenant, family)
		if err != nil {
			return err
		}
		if plan.SHA256 != expected {
			return ErrConflict
		}
		if len(plan.Missing) == 0 {
			out = plan
			return nil
		}
		if role.Version == math.MaxInt64 {
			return ErrConflict
		}
		for _, key := range plan.Missing {
			if err = tx.Create(&identitystore.Permission{RoleID: role.ID, RoleKind: "tenant", PermissionKey: key, DataRange: "tenant"}).Error; err != nil {
				return err
			}
		}
		r := tx.Model(&identitystore.Role{}).Where("id = ? AND version = ?", role.ID, role.Version).Updates(map[string]any{"version": role.Version + 1, "updated_at": time.Now().UTC()})
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrConflict
		}
		action := "permissions.upgrade"
		if family == ownerHealth {
			action = "permissions.health.upgrade"
		}
		if err = writeAudit(tx, tenant, "operator:starterctl", action, role.ID); err != nil {
			return err
		}
		out = plan
		return nil
	})
	if err != nil {
		return OwnerPermissionPlan{}, err
	}
	return out, nil
}
