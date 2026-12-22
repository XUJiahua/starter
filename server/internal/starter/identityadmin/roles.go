package identityadmin

import (
	"context"
	"reflect"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type RoleInput struct {
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Enabled     bool              `json:"enabled"`
	Permissions map[string]string `json:"permissions"`
	Version     int64             `json:"version"`
	Reason      string            `json:"reason"`
}
type RoleHolder struct {
	identitystore.Member
	DisplayName *string `json:"displayName"`
}
type RoleImpact struct {
	Before               identitystore.Role `json:"before"`
	After                identitystore.Role `json:"after"`
	Members              []RoleHolder       `json:"members"`
	MemberCount          int                `json:"memberCount"`
	MemberDetailsVisible bool               `json:"memberDetailsVisible"`
	// UnusableKeys are granted keys that enable no action on their own, because each
	// action using them also needs a key the role lacks (e.g. update without read).
	// Saving is still allowed; nothing is granted implicitly.
	UnusableKeys []string `json:"unusableKeys"`
}

func (s *Service) unusableKeys(permissions map[string]string) []string {
	out := []string{}
	for _, m := range s.catalog.Modules {
		for _, p := range m.Permissions {
			if permissions[p.Key] == "" {
				continue
			}
			usable := false
			for _, a := range m.Actions {
				all, uses := true, false
				for _, k := range a.Required {
					uses = uses || k == p.Key
					all = all && permissions[k] != ""
				}
				usable = usable || uses && all
			}
			if !usable {
				out = append(out, p.Key)
			}
		}
	}
	return out
}

func (s *Service) roleChange(ctx context.Context, tx *gorm.DB, tenant, id string, in RoleInput, remove bool) (RoleImpact, error) {
	out := RoleImpact{Members: []RoleHolder{}}
	if !access.ValidTenant(tenant) || !reasonOK(in.Reason) || !text(in.Name, 1, 100) || !text(in.Description, 0, 500) || len(in.Permissions) > 1000 {
		return out, access.ErrInvalid
	}
	e, err := s.require(ctx, tx, tenant, "roles.read", "roles.manage")
	if err != nil {
		return out, err
	}
	out.After = identitystore.Role{ID: uuid.NewString(), Kind: "tenant", TenantID: &tenant, Name: in.Name, CanonicalName: canonicalName(in.Name), Description: in.Description, Enabled: in.Enabled, Permissions: in.Permissions, Version: 1, CreatedAt: identitystore.Now(), UpdatedAt: identitystore.Now()}
	if id != "" {
		if !isUUID(id) || in.Version < 1 {
			return out, access.ErrInvalid
		}
		old, err := s.role(tx, tenant, id)
		if err != nil {
			return out, err
		}
		if old.Version != in.Version {
			return out, access.ErrConflict
		}
		if old.BuiltinKey != nil {
			return out, access.ErrForbidden
		}
		if err := s.bounded(old.Permissions, e, tenant); err != nil {
			return out, err
		}
		out.Before = old
		out.After.ID = id
		out.After.CreatedAt = old.CreatedAt
		out.After.Version = old.Version + 1
		if err := tx.Raw(`SELECT m.*,a.display_name FROM starter_tenant_members m JOIN starter_accounts a ON a.id=m.account_id JOIN starter_tenant_assignments x ON x.member_id=m.id AND x.tenant_id=m.tenant_id WHERE x.role_id=? AND m.tenant_id=? ORDER BY m.id`, id, tenant).Scan(&out.Members).Error; err != nil {
			return out, err
		}
		actor, _ := accountID(ctx)
		for _, m := range out.Members {
			if m.AccountID == actor && (remove || old.Enabled != in.Enabled || !reflect.DeepEqual(old.Permissions, in.Permissions)) {
				return out, access.ErrForbidden
			}
		}
		if remove && len(out.Members) > 0 {
			return out, access.Because("role_in_use", access.ErrConflict)
		}
	}
	if err := s.bounded(in.Permissions, e, tenant); err != nil {
		return out, err
	}
	// Holder queries above are required for self-change and deletion protection,
	// independently of whether the actor may read member/allocation details.
	out.UnusableKeys = s.unusableKeys(in.Permissions)
	out.MemberCount = len(out.Members)
	out.MemberDetailsVisible = e["members.read"] != "" && e["assignments.read"] != ""
	if !out.MemberDetailsVisible {
		out.Members = []RoleHolder{}
	}
	return out, nil
}
func (s *Service) PreviewRole(ctx context.Context, tenant, id string, in RoleInput) (RoleImpact, error) {
	var out RoleImpact
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error { v, err := s.roleChange(ctx, tx, tenant, id, in, false); out = v; return err })
	return out, err
}
func (s *Service) SaveRole(ctx context.Context, tenant, id string, in RoleInput, remove bool) (RoleImpact, error) {
	var out RoleImpact
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		v, err := s.roleChange(ctx, tx, tenant, id, in, remove)
		if err != nil {
			return err
		}
		out = v
		action := "role.create"
		if remove {
			if err := tx.Where("role_id=?", id).Delete(&identitystore.Permission{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id=? AND tenant_id=?", id, tenant).Delete(&identitystore.Role{}).Error; err != nil {
				return err
			}
			action = "role.delete"
		} else {
			if id == "" {
				if err := tx.Create(&out.After).Error; err != nil {
					return access.Because("role_name_taken", access.ErrConflict)
				}
			} else {
				if err := tx.Model(&identitystore.Role{}).Where("id=? AND tenant_id=? AND version=?", id, tenant, in.Version).Updates(map[string]any{"name": in.Name, "canonical_name": canonicalName(in.Name), "description": in.Description, "enabled": in.Enabled, "version": out.After.Version, "updated_at": out.After.UpdatedAt}).Error; err != nil {
					return access.Because("role_name_taken", access.ErrConflict)
				}
				action = "role.update"
			}
			if err := s.writePermissions(tx, out.After); err != nil {
				return err
			}
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		return Audit(ctx, tx, tenant, action, out.After.ID, "tenant", in.Reason, map[string]any{"name": out.Before.Name, "enabled": out.Before.Enabled, "permissions": out.Before.Permissions}, map[string]any{"name": in.Name, "enabled": in.Enabled, "permissions": in.Permissions, "removed": remove})
	})
	if err != nil {
		return RoleImpact{}, err
	}
	return out, nil
}
