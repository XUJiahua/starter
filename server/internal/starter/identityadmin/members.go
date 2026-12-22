package identityadmin

import (
	"context"
	"errors"
	"sort"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type AddMemberInput struct {
	AccountID string   `json:"accountId"`
	RoleIDs   []string `json:"roleIds"`
	Reason    string   `json:"reason"`
}
type MemberStateInput struct {
	Enabled           bool   `json:"enabled"`
	Version           int64  `json:"version"`
	AssignmentVersion int64  `json:"assignmentVersion"`
	Reason            string `json:"reason"`
}
type AssignmentsInput struct {
	RoleIDs           []string `json:"roleIds"`
	AssignmentVersion int64    `json:"assignmentVersion"`
	MemberVersion     int64    `json:"memberVersion"`
	Reason            string   `json:"reason"`
}

func member(tx *gorm.DB, tenant, id string) (identitystore.Member, error) {
	var m identitystore.Member
	if !access.ValidTenant(tenant) || !isUUID(id) {
		return m, access.ErrInvalid
	}
	if err := tx.Where("id=? AND tenant_id=?", id, tenant).Take(&m).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return m, access.ErrNotFound
		}
		return m, err
	}
	return m, nil
}
func roleIDs(tx *gorm.DB, m identitystore.Member) ([]string, error) {
	ids := []string{}
	err := tx.Model(&identitystore.TenantAssignment{}).Where("member_id=? AND tenant_id=?", m.ID, m.TenantID).Order("role_id").Pluck("role_id", &ids).Error
	return ids, err
}
func uniqueRoles(ids []string) bool {
	seen := map[string]bool{}
	if len(ids) > 100 {
		return false
	}
	for _, id := range ids {
		if !isUUID(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
func (s *Service) checkRoles(tx *gorm.DB, tenant string, ids []string, effective map[string]string, adding bool) error {
	for _, id := range ids {
		r, err := s.role(tx, tenant, id)
		if err != nil {
			return err
		}
		if adding && !r.Enabled {
			return access.Because("role_disabled", access.ErrConflict)
		}
		if err := s.bounded(r.Permissions, effective, tenant); err != nil {
			return err
		}
	}
	return nil
}
func assignmentKeys() []string {
	return []string{"assignments.read", "assignments.manage", "members.read", "roles.read"}
}
func (s *Service) AddMember(ctx context.Context, tenant string, in AddMemberInput) (identitystore.Member, error) {
	var out identitystore.Member
	if !access.ValidTenant(tenant) || !isUUID(in.AccountID) || !uniqueRoles(in.RoleIDs) || !reasonOK(in.Reason) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		effective, err := s.require(ctx, tx, tenant, "members.read", "members.manage")
		if err != nil {
			return err
		}
		actor, err := accountID(ctx)
		if err != nil {
			return err
		}
		if actor == in.AccountID {
			return access.ErrForbidden
		}
		if _, err := s.enabledAccount(tx, in.AccountID); err != nil {
			return err
		}
		var n int64
		if err := tx.Model(&identitystore.Member{}).Where("tenant_id=? AND account_id=?", tenant, in.AccountID).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return access.Because("already_member", access.ErrConflict)
		}
		if len(in.RoleIDs) > 0 {
			if _, err := s.require(ctx, tx, tenant, assignmentKeys()...); err != nil {
				return err
			}
			if err := s.checkRoles(tx, tenant, in.RoleIDs, effective, true); err != nil {
				return err
			}
		}
		now := identitystore.Now()
		out = identitystore.Member{ID: uuid.NewString(), TenantID: tenant, AccountID: in.AccountID, Enabled: true, Version: 1, AssignmentVersion: 1, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&out).Error; err != nil {
			return err
		}
		for _, id := range in.RoleIDs {
			if err := tx.Create(&identitystore.TenantAssignment{TenantID: tenant, MemberID: out.ID, RoleID: id, Source: "tenant", GrantedBy: identity.GVA(actor).Subject, GrantedAt: now}).Error; err != nil {
				return err
			}
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		return Audit(ctx, tx, tenant, "member.add", out.ID, "tenant", in.Reason, nil, map[string]any{"accountId": in.AccountID, "roleIds": in.RoleIDs})
	})
	if err != nil {
		return identitystore.Member{}, err
	}
	return out, nil
}
func (s *Service) SetMember(ctx context.Context, tenant, id string, in MemberStateInput, remove bool) (identitystore.Member, error) {
	var out identitystore.Member
	if in.Version < 1 || in.AssignmentVersion < 1 || !reasonOK(in.Reason) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		effective, err := s.require(ctx, tx, tenant, "members.read", "members.manage")
		if err != nil {
			return err
		}
		m, err := member(tx, tenant, id)
		if err != nil {
			return err
		}
		actor, _ := accountID(ctx)
		if m.AccountID == actor {
			return access.ErrForbidden
		}
		if m.Version != in.Version || m.AssignmentVersion != in.AssignmentVersion {
			return access.ErrConflict
		}
		ids, err := roleIDs(tx, m)
		if err != nil {
			return err
		}
		if err := s.checkRoles(tx, tenant, ids, effective, false); err != nil {
			return err
		}
		if remove || in.Enabled {
			if len(ids) > 0 {
				if _, err := s.require(ctx, tx, tenant, assignmentKeys()...); err != nil {
					return err
				}
			}
		}
		before := map[string]any{"enabled": m.Enabled, "roleIds": ids}
		action := "member.state"
		if remove {
			if err := tx.Where("member_id=? AND tenant_id=?", id, tenant).Delete(&identitystore.TenantAssignment{}).Error; err != nil {
				return err
			}
			if err := tx.Where("id=? AND tenant_id=?", id, tenant).Delete(&identitystore.Member{}).Error; err != nil {
				return err
			}
			action = "member.remove"
		} else {
			if in.Enabled {
				if _, err := s.enabledAccount(tx, m.AccountID); err != nil {
					return err
				}
			}
			if err := tx.Model(&m).Updates(map[string]any{"enabled": in.Enabled, "version": m.Version + 1, "assignment_version": m.AssignmentVersion + 1, "updated_at": identitystore.Now()}).Error; err != nil {
				return err
			}
			if err := tx.Where("id=?", id).Take(&out).Error; err != nil {
				return err
			}
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		return Audit(ctx, tx, tenant, action, id, "tenant", in.Reason, before, map[string]any{"enabled": in.Enabled, "removed": remove})
	})
	if err != nil {
		return identitystore.Member{}, err
	}
	return out, nil
}

type AssignmentSet struct {
	Member  identitystore.Member `json:"member"`
	RoleIDs []string             `json:"roleIds"`
}

func (s *Service) MemberAssignments(ctx context.Context, tenant, id string) (AssignmentSet, error) {
	out := AssignmentSet{}
	if _, err := s.require(ctx, s.db, tenant, "assignments.read", "members.read", "roles.read"); err != nil {
		return out, err
	}
	m, err := member(s.db, tenant, id)
	if err != nil {
		return out, err
	}
	out.Member = m
	out.RoleIDs, err = roleIDs(s.db, m)
	return out, err
}
func (s *Service) SetAssignments(ctx context.Context, tenant, id string, in AssignmentsInput) (AssignmentSet, error) {
	out := AssignmentSet{}
	if !uniqueRoles(in.RoleIDs) || in.AssignmentVersion < 1 || in.MemberVersion < 1 || !reasonOK(in.Reason) {
		return out, access.ErrInvalid
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		e, err := s.require(ctx, tx, tenant, assignmentKeys()...)
		if err != nil {
			return err
		}
		m, err := member(tx, tenant, id)
		if err != nil {
			return err
		}
		actor, _ := accountID(ctx)
		if m.AccountID == actor {
			return access.ErrForbidden
		}
		if m.Version != in.MemberVersion || m.AssignmentVersion != in.AssignmentVersion {
			return access.ErrConflict
		}
		old, err := roleIDs(tx, m)
		if err != nil {
			return err
		}
		before, after := map[string]bool{}, map[string]bool{}
		for _, v := range old {
			before[v] = true
		}
		for _, v := range in.RoleIDs {
			after[v] = true
		}
		changed := []string{}
		for v := range before {
			if !after[v] {
				changed = append(changed, v)
			}
		}
		for v := range after {
			if !before[v] {
				// Revocation remains possible for a disabled account; new grants
				// require a live account even when membership is paused.
				if _, err := s.enabledAccount(tx, m.AccountID); err != nil {
					return err
				}
				changed = append(changed, v)
			}
		}
		// Only changed assignments require authority over the complete role; an
		// unrelated retained high role must neither block nor expand this mutation.
		for _, rid := range changed {
			if err := s.checkRoles(tx, tenant, []string{rid}, e, after[rid]); err != nil {
				return err
			}
		}
		now := identitystore.Now()
		for _, rid := range changed {
			if after[rid] {
				if err := tx.Create(&identitystore.TenantAssignment{TenantID: tenant, MemberID: id, RoleID: rid, Source: "tenant", GrantedBy: identity.GVA(actor).Subject, GrantedAt: now}).Error; err != nil {
					return err
				}
			} else {
				if err := tx.Where("member_id=? AND tenant_id=? AND role_id=?", id, tenant, rid).Delete(&identitystore.TenantAssignment{}).Error; err != nil {
					return err
				}
			}
		}
		if err := tx.Model(&m).Updates(map[string]any{"assignment_version": m.AssignmentVersion + 1, "updated_at": now}).Error; err != nil {
			return err
		}
		if err := s.Protect(tx); err != nil {
			return err
		}
		if err := Audit(ctx, tx, tenant, "assignment.replace", id, "tenant", in.Reason, map[string]any{"roleIds": old}, map[string]any{"roleIds": in.RoleIDs}); err != nil {
			return err
		}
		if err := tx.Where("id=?", id).Take(&out.Member).Error; err != nil {
			return err
		}
		out.RoleIDs = append([]string{}, in.RoleIDs...)
		sort.Strings(out.RoleIDs)
		return nil
	})
	if err != nil {
		return AssignmentSet{}, err
	}
	return out, nil
}
