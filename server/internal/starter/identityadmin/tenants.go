package identityadmin

import (
	"context"
	"errors"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// TenantInput is the HTTP DTO. ID is never decoded from clients (strict decoding
// rejects an "id" key); only in-process disposable fixtures may preset it.
type TenantInput struct {
	ID                    string `json:"-"`
	DisplayName           string `json:"displayName"`
	InitialOwnerAccountID string `json:"initialOwnerAccountId"`
	Reason                string `json:"reason"`
}

func tenantExists(tx *gorm.DB, id string) (bool, error) {
	var n int64
	err := tx.Model(&identitystore.Tenant{}).Where("id=?", id).Count(&n).Error
	return n > 0, err
}

// uniqueTenantID runs under the governance lock, so the chosen ID cannot be taken
// before the insert in the same transaction.
func uniqueTenantID(tx *gorm.DB, base string) (string, error) {
	if taken, err := tenantExists(tx, base); err != nil || !taken {
		return base, err
	}
	for range 8 {
		suffix, err := randomSuffix()
		if err != nil {
			return "", err
		}
		id := base + "-" + suffix
		if taken, err := tenantExists(tx, id); err != nil || !taken {
			return id, err
		}
	}
	return "", access.ErrUnavailable
}

// TenantIDPreview shows the base ID CreateTenant would try. It reserves nothing; a
// taken base gets a random suffix at creation.
type TenantIDPreview struct {
	ID       string `json:"id"`
	Suffixed bool   `json:"suffixed"`
}

func (s *Service) PreviewTenantID(ctx context.Context, name string) (TenantIDPreview, error) {
	if !text(name, 1, 100) {
		return TenantIDPreview{}, access.ErrInvalid
	}
	if _, err := s.require(ctx, s.db, "", "platform.tenants.read", "platform.tenants.create"); err != nil {
		return TenantIDPreview{}, err
	}
	id := TenantSlug(name)
	taken, err := tenantExists(s.db.WithContext(ctx), id)
	return TenantIDPreview{ID: id, Suffixed: taken}, err
}

func (s *Service) CreateTenant(ctx context.Context, in TenantInput) (identitystore.Tenant, error) {
	var out identitystore.Tenant
	if in.ID != "" && !access.ValidTenant(in.ID) || !text(in.DisplayName, 1, 100) || !isUUID(in.InitialOwnerAccountID) || !reasonOK(in.Reason) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		if _, err := s.require(ctx, tx, "", "platform.tenants.read", "platform.tenants.create", "platform.accounts.read"); err != nil {
			return err
		}
		if _, err := s.enabledAccount(tx, in.InitialOwnerAccountID); err != nil {
			return err
		}
		if in.ID == "" {
			id, err := uniqueTenantID(tx, TenantSlug(in.DisplayName))
			if err != nil {
				return err
			}
			in.ID = id
		} else if taken, err := tenantExists(tx, in.ID); err != nil || taken {
			if err == nil {
				err = access.Because("tenant_id_taken", access.ErrConflict)
			}
			return err
		}
		now := identitystore.Now()
		out = identitystore.Tenant{ID: in.ID, DisplayName: in.DisplayName, Enabled: true, Version: 1, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&out).Error; err != nil {
			return err
		}
		builtin := "tenant_owner"
		r := identitystore.Role{ID: uuid.NewString(), Kind: "tenant", TenantID: &in.ID, BuiltinKey: &builtin, Name: "租户所有者", CanonicalName: "租户所有者", Enabled: true, Version: 1, CreatedAt: now, UpdatedAt: now, Permissions: map[string]string{}}
		for _, k := range s.keys(in.ID) {
			p, _ := s.catalog.Permission(k)
			r.Permissions[k] = p.Ranges[len(p.Ranges)-1]
		}
		if err := tx.Create(&r).Error; err != nil {
			return err
		}
		if err := s.writePermissions(tx, r); err != nil {
			return err
		}
		actor, _ := accountID(ctx)
		m := identitystore.Member{ID: uuid.NewString(), TenantID: in.ID, AccountID: in.InitialOwnerAccountID, Enabled: true, Version: 1, AssignmentVersion: 1, PlatformAppointedBy: &actor, PlatformAppointedAt: &now, PlatformAppointmentReason: &in.Reason, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&m).Error; err != nil {
			return err
		}
		if err := tx.Create(&identitystore.TenantAssignment{TenantID: in.ID, MemberID: m.ID, RoleID: r.ID, Source: "platform", GrantedBy: identity.GVA(actor).Subject, Reason: in.Reason, GrantedAt: now}).Error; err != nil {
			return err
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		return Audit(ctx, tx, in.ID, "tenant.create", in.ID, "platform", in.Reason, nil, map[string]any{"displayName": in.DisplayName, "initialOwnerAccountId": m.AccountID})
	})
	if err != nil {
		return identitystore.Tenant{}, err
	}
	return out, nil
}

type TenantUpdate struct {
	DisplayName string `json:"displayName"`
	Enabled     *bool  `json:"enabled,omitempty"`
	Version     int64  `json:"version"`
	Reason      string `json:"reason"`
}

func (s *Service) UpdateTenant(ctx context.Context, id string, platform bool, in TenantUpdate) (identitystore.Tenant, error) {
	var out identitystore.Tenant
	if !access.ValidTenant(id) || !text(in.DisplayName, 1, 100) || in.Version < 1 || !reasonOK(in.Reason) || !platform && in.Enabled != nil {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		tenant := id
		keys := []string{"tenant.read", "tenant.update"}
		if platform {
			tenant = ""
			keys = []string{"platform.tenants.read", "platform.tenants.update"}
		}
		if _, err := s.require(ctx, tx, tenant, keys...); err != nil {
			return err
		}
		if err := tx.Where("id=?", id).Take(&out).Error; err != nil {
			return access.ErrNotFound
		}
		if out.Version != in.Version {
			return access.ErrConflict
		}
		before := map[string]any{"displayName": out.DisplayName, "enabled": out.Enabled}
		enabled := out.Enabled
		if in.Enabled != nil {
			enabled = *in.Enabled
		}
		if err := tx.Model(&identitystore.Tenant{}).Where("id=? AND version=?", id, in.Version).Updates(map[string]any{"display_name": in.DisplayName, "enabled": enabled, "version": in.Version + 1, "updated_at": identitystore.Now()}).Error; err != nil {
			return err
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		if err := Audit(ctx, tx, id, "tenant.update", id, scopeSource(tenant), in.Reason, before, map[string]any{"displayName": in.DisplayName, "enabled": enabled}); err != nil {
			return err
		}
		return tx.Where("id=?", id).Take(&out).Error
	})
	if err != nil {
		return identitystore.Tenant{}, err
	}
	return out, nil
}

type AppointmentInput struct {
	AccountID     string `json:"accountId"`
	TenantVersion int64  `json:"tenantVersion"`
	Reason        string `json:"reason"`
}

// PlatformAppoint is the explicit governance exception, NEVER a tenant Guard bypass.
// Ordinary platform joining only creates a new zero-role member. Owner appointment
// may enable an existing member because it expressly grants the fixed full owner role.
func (s *Service) PlatformAppoint(ctx context.Context, tenant string, owner bool, in AppointmentInput) (identitystore.Member, error) {
	var out identitystore.Member
	if !access.ValidTenant(tenant) || !isUUID(in.AccountID) || in.TenantVersion < 1 || !reasonOK(in.Reason) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		key := "platform.tenants.addMember"
		if owner {
			key = "platform.tenants.assignOwner"
		}
		if _, err := s.require(ctx, tx, "", "platform.tenants.read", "platform.accounts.read", key); err != nil {
			return err
		}
		var t identitystore.Tenant
		if err := tx.Where("id=?", tenant).Take(&t).Error; err != nil {
			return access.ErrNotFound
		}
		if t.Version != in.TenantVersion {
			return access.ErrConflict
		}
		if _, err := s.enabledAccount(tx, in.AccountID); err != nil {
			return err
		}
		now := identitystore.Now()
		actor, _ := accountID(ctx)
		restoredRoles := []struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		}{}
		err := tx.Where("tenant_id=? AND account_id=?", tenant, in.AccountID).Take(&out).Error
		if err == nil && !owner {
			return access.Because("already_member", access.ErrConflict)
		}
		if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
			return err
		}
		if errors.Is(err, gorm.ErrRecordNotFound) {
			out = identitystore.Member{ID: uuid.NewString(), TenantID: tenant, AccountID: in.AccountID, Enabled: true, Version: 1, AssignmentVersion: 1, PlatformAppointedBy: &actor, PlatformAppointedAt: &now, PlatformAppointmentReason: &in.Reason, CreatedAt: now, UpdatedAt: now}
			if err := tx.Create(&out).Error; err != nil {
				return err
			}
		} else {
			if !out.Enabled {
				if err := tx.Table("starter_tenant_assignments x").Select("r.id,r.name").Joins("JOIN starter_roles r ON r.id=x.role_id AND r.tenant_id=x.tenant_id").Where("x.member_id=? AND r.builtin_key IS NULL AND r.enabled=TRUE", out.ID).Order("r.id").Scan(&restoredRoles).Error; err != nil {
					return err
				}
			}
			if err := tx.Model(&out).Updates(map[string]any{"enabled": true, "platform_appointed_by": actor, "platform_appointed_at": now, "platform_appointment_reason": in.Reason, "version": out.Version + 1, "assignment_version": out.AssignmentVersion + 1, "updated_at": now}).Error; err != nil {
				return err
			}
		}
		action := "tenant.member.platform.add"
		if owner {
			var r identitystore.Role
			if err := tx.Where("tenant_id=? AND kind='tenant' AND builtin_key='tenant_owner'", tenant).Take(&r).Error; err != nil {
				return err
			}
			var n int64
			if err := tx.Model(&identitystore.TenantAssignment{}).Where("member_id=? AND role_id=?", out.ID, r.ID).Count(&n).Error; err != nil {
				return err
			}
			if n == 0 {
				if err := tx.Create(&identitystore.TenantAssignment{TenantID: tenant, MemberID: out.ID, RoleID: r.ID, Source: "platform", GrantedBy: identity.GVA(actor).Subject, Reason: in.Reason, GrantedAt: now}).Error; err != nil {
					return err
				}
			}
			action = "tenant.owner.platform.assign"
		}
		if err := tx.Model(&t).Updates(map[string]any{"version": t.Version + 1, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		if err := Audit(ctx, tx, tenant, action, out.ID, "platform", in.Reason, nil, map[string]any{"accountId": in.AccountID, "owner": owner, "restoredRoles": restoredRoles}); err != nil {
			return err
		}
		return tx.Where("id=?", out.ID).Take(&out).Error
	})
	if err != nil {
		return identitystore.Member{}, err
	}
	return out, nil
}

func canonicalName(name string) string { return strings.ToLower(name) }
