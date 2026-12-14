package access_test

import (
	"errors"
	"testing"

	. "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestAuthorityVersionFencesRealGovernanceRevokeRegrantAndMemberPause(t *testing.T) {
	f := setup(t)
	guard := NewGuard(f.db, CRUDSpec("projects"))
	actor := testfixture.Actor(f.other)
	read := func() string {
		t.Helper()
		d, err := guard.AuthorizeAll(actor, "alpha", []string{"projects.read"})
		must(t, err)
		if d.Range() != "own" {
			t.Fatal("scope changed unexpectedly")
		}
		v, err := d.AuthorityVersion()
		must(t, err)
		return v
	}
	before := read()
	s := identityadmin.New(f.db, CoreCatalog(), "local", true)
	admin := testfixture.Actor(f.admin)
	var member identitystore.Member
	must(t, f.db.Where("tenant_id = ? AND account_id = ?", "alpha", f.other[4:]).Take(&member).Error)
	old, err := s.MemberAssignments(admin, "alpha", member.ID)
	must(t, err)
	revoked, err := s.SetAssignments(admin, "alpha", member.ID, identityadmin.AssignmentsInput{RoleIDs: []string{}, MemberVersion: member.Version, AssignmentVersion: member.AssignmentVersion, Reason: "controlled real authority ABA revocation"})
	must(t, err)
	if _, err = guard.AuthorizeAll(actor, "alpha", []string{"projects.read"}); !errors.Is(err, ErrForbidden) {
		t.Fatal("real revocation did not revoke")
	}
	regranted, err := s.SetAssignments(admin, "alpha", member.ID, identityadmin.AssignmentsInput{RoleIDs: old.RoleIDs, MemberVersion: revoked.Member.Version, AssignmentVersion: revoked.Member.AssignmentVersion, Reason: "controlled real authority ABA regrant"})
	must(t, err)
	after := read()
	if after == before {
		t.Fatal("regrant restored old authority stamp")
	}
	paused, err := s.SetMember(admin, "alpha", member.ID, identityadmin.MemberStateInput{Enabled: false, Version: regranted.Member.Version, AssignmentVersion: regranted.Member.AssignmentVersion, Reason: "controlled real member pause"}, false)
	must(t, err)
	if _, err = guard.AuthorizeAll(actor, "alpha", []string{"projects.read"}); !errors.Is(err, ErrForbidden) {
		t.Fatal("paused member retained authority")
	}
	_, err = s.SetMember(admin, "alpha", member.ID, identityadmin.MemberStateInput{Enabled: true, Version: paused.Version, AssignmentVersion: paused.AssignmentVersion, Reason: "controlled real member reactivation"}, false)
	must(t, err)
	if read() == after {
		t.Fatal("member reactivation restored old authority stamp")
	}
}

func TestAuthorityVersionChangesWhenEffectivePermissionsReturnToSameRange(t *testing.T) {
	f := setup(t)
	ctx := testfixture.Actor(f.other)
	guard := NewGuard(f.db, CRUDSpec("projects"))
	read := func(keys ...string) string {
		t.Helper()
		d, err := guard.AuthorizeAll(ctx, "alpha", keys)
		must(t, err)
		if d.Range() != "own" {
			t.Fatal("test requires unchanged effective own scope")
		}
		version, err := d.AuthorityVersion()
		must(t, err)
		if len(version) != 64 {
			t.Fatal("missing bounded authority version")
		}
		return version
	}
	before := read("projects.read", "projects.update")
	if read("projects.update", "projects.read") != before {
		t.Fatal("key ordering changed authority version")
	}
	for _, change := range []func() error{
		func() error {
			return f.db.Model(&identitystore.Account{}).Where("id=?", f.other[4:]).Update("version", gorm.Expr("version+1")).Error
		},
		func() error {
			return f.db.Model(&identitystore.Role{}).Where("id=?", f.businessRole).Update("version", gorm.Expr("version+1")).Error
		},
		func() error {
			return f.db.Model(&identitystore.Member{}).Where("tenant_id=? AND account_id=?", "alpha", f.other[4:]).Update("assignment_version", gorm.Expr("assignment_version+1")).Error
		},
		func() error {
			return f.db.Model(&identitystore.Tenant{}).Where("id=?", "alpha").Update("version", gorm.Expr("version+1")).Error
		},
	} {
		must(t, change())
		after := read("projects.read", "projects.update")
		if after == before {
			t.Fatal("unchanged permissions hid a changed authority version")
		}
		before = after
	}
	var member identitystore.Member
	must(t, f.db.Where("tenant_id=? AND account_id=?", "alpha", f.other[4:]).Take(&member).Error)
	oldID := member.ID
	must(t, f.db.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("member_id=?", oldID).Delete(&identitystore.TenantAssignment{}).Error; err != nil {
			return err
		}
		if err := tx.Delete(&member).Error; err != nil {
			return err
		}
		member.ID, member.Version, member.AssignmentVersion = uuid.NewString(), 1, 1
		if err := tx.Create(&member).Error; err != nil {
			return err
		}
		return tx.Create(&identitystore.TenantAssignment{TenantID: "alpha", MemberID: member.ID, RoleID: f.businessRole, Source: "tenant", GrantedBy: f.other, Reason: "controlled membership replacement"}).Error
	}))
	if read("projects.read", "projects.update") == before {
		t.Fatal("new membership reused the old authority version")
	}
}

func TestAuthorityVersionOverflowRefusesCaptureWithoutChangingOrdinaryAuthorization(t *testing.T) {
	f := setup(t)
	var member identitystore.Member
	must(t, f.db.Where("tenant_id=? AND account_id=?", "alpha", f.other[4:]).Take(&member).Error)
	tenant := "alpha"
	for i := 0; i < 129; i++ {
		id := uuid.NewString()
		must(t, f.db.Create(&identitystore.Role{ID: id, Kind: "tenant", TenantID: &tenant, Name: id, CanonicalName: id, Enabled: true, Version: 1}).Error)
		must(t, f.db.Create(&identitystore.TenantAssignment{TenantID: tenant, MemberID: member.ID, RoleID: id, Source: "tenant", GrantedBy: f.other, Reason: "bounded capture fixture"}).Error)
	}
	d, err := NewGuard(f.db, CRUDSpec("projects")).AuthorizeAll(testfixture.Actor(f.other), tenant, []string{"projects.read"})
	must(t, err)
	if d.Range() != "own" {
		t.Fatal("ordinary authorization was changed by capture budget")
	}
	if _, err = d.AuthorityVersion(); !errors.Is(err, ErrAuthorityVersionLimit) {
		t.Fatal("oversized role projection silently truncated")
	}
}

func TestAuthorityVersionIncludesAssignedDisabledRoleVersion(t *testing.T) {
	f := setup(t)
	var member identitystore.Member
	must(t, f.db.Where("tenant_id=? AND account_id=?", "alpha", f.other[4:]).Take(&member).Error)
	tenant, id := "alpha", uuid.NewString()
	must(t, f.db.Create(&identitystore.Role{ID: id, Kind: "tenant", TenantID: &tenant, Name: id, CanonicalName: id, Enabled: false, Version: 1}).Error)
	must(t, f.db.Create(&identitystore.TenantAssignment{TenantID: tenant, MemberID: member.ID, RoleID: id, Source: "tenant", GrantedBy: f.other, Reason: "disabled role projection"}).Error)
	guard := NewGuard(f.db, CRUDSpec("projects"))
	d, err := guard.AuthorizeAll(testfixture.Actor(f.other), tenant, []string{"projects.read"})
	must(t, err)
	before, err := d.AuthorityVersion()
	must(t, err)
	must(t, f.db.Model(&identitystore.Role{}).Where("id=?", id).Update("version", 2).Error)
	d, err = guard.AuthorizeAll(testfixture.Actor(f.other), tenant, []string{"projects.read"})
	must(t, err)
	after, err := d.AuthorityVersion()
	must(t, err)
	if before == after || d.Range() != "own" {
		t.Fatal("assigned disabled role version was omitted or granted permissions")
	}
}
