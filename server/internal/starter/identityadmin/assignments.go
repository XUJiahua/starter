package identityadmin

import (
	"context"
	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"gorm.io/gorm"
)

type PlatformSet struct {
	RoleIDs           []string `json:"roleIds"`
	AssignmentVersion int64    `json:"assignmentVersion"`
}
type PlatformSetInput struct {
	RoleIDs           []string `json:"roleIds"`
	AssignmentVersion int64    `json:"assignmentVersion"`
	Reason            string   `json:"reason"`
}

func (s *Service) PlatformAssignments(ctx context.Context, id string) (PlatformSet, error) {
	out := PlatformSet{RoleIDs: []string{}}
	if !isUUID(id) {
		return out, access.ErrInvalid
	}
	if _, err := s.require(ctx, s.db, "", "platform.assignments.read"); err != nil {
		return out, err
	}
	var a identitystore.Account
	if err := s.db.WithContext(ctx).Where("id=?", id).Take(&a).Error; err != nil {
		return out, access.ErrNotFound
	}
	out.AssignmentVersion = a.PlatformAssignmentVersion
	err := s.db.Model(&identitystore.PlatformAssignment{}).Where("account_id=?", id).Order("role_id").Pluck("role_id", &out.RoleIDs).Error
	return out, err
}
func (s *Service) SetPlatformAssignments(ctx context.Context, id string, in PlatformSetInput) (PlatformSet, error) {
	out := PlatformSet{RoleIDs: []string{}}
	if !isUUID(id) || len(in.RoleIDs) > 1 || !uniqueRoles(in.RoleIDs) || in.AssignmentVersion < 1 || !reasonOK(in.Reason) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		e, err := s.require(ctx, tx, "", "platform.assignments.read", "platform.assignments.manage", "platform.accounts.read")
		if err != nil {
			return err
		}
		actor, _ := accountID(ctx)
		if actor == id {
			return access.ErrForbidden
		}
		var a identitystore.Account
		if err := tx.Where("id=? AND deleted_at IS NULL", id).Take(&a).Error; err != nil {
			return access.ErrNotFound
		}
		if a.PlatformAssignmentVersion != in.AssignmentVersion {
			return access.ErrConflict
		}
		old := []string{}
		if err := tx.Model(&identitystore.PlatformAssignment{}).Where("account_id=?", id).Pluck("role_id", &old).Error; err != nil {
			return err
		}
		if len(in.RoleIDs) > 0 {
			if !a.Enabled {
				return access.Because("account_disabled", access.ErrConflict)
			}
			r, err := s.role(tx, "", in.RoleIDs[0])
			if err != nil {
				return err
			}
			if r.BuiltinKey == nil || *r.BuiltinKey != "platform_admin" {
				return access.ErrInvalid
			}
			if err := s.bounded(r.Permissions, e, ""); err != nil {
				return err
			}
		}
		if err := tx.Where("account_id=?", id).Delete(&identitystore.PlatformAssignment{}).Error; err != nil {
			return err
		}
		for _, rid := range in.RoleIDs {
			if err := tx.Create(&identitystore.PlatformAssignment{AccountID: id, RoleID: rid, RoleKind: "platform", Source: "platform", GrantedBy: identity.GVA(actor).Subject, GrantedAt: identitystore.Now()}).Error; err != nil {
				return err
			}
		}
		if err := tx.Model(&a).Updates(map[string]any{"platform_assignment_version": a.PlatformAssignmentVersion + 1, "updated_at": identitystore.Now()}).Error; err != nil {
			return err
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		if err := Audit(ctx, tx, "", "platform.assignment.replace", id, "platform", in.Reason, map[string]any{"roleIds": old}, map[string]any{"roleIds": in.RoleIDs}); err != nil {
			return err
		}
		out.RoleIDs = append([]string{}, in.RoleIDs...)
		out.AssignmentVersion = a.PlatformAssignmentVersion + 1
		return nil
	})
	if err != nil {
		return PlatformSet{}, err
	}
	return out, nil
}
