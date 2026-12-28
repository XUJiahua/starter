package identityadmin

import (
	"context"
	"fmt"
	"testing"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Count database round trips without collecting SQL or credential values.
type statementCount struct {
	logger.Interface
	n int
}

func (c *statementCount) Trace(context.Context, time.Time, func() (string, int64), error) { c.n++ }

func (f *fixture) measured() (*Service, *statementCount) {
	c := &statementCount{Interface: logger.Discard}
	s := *f.s
	s.db = s.db.Session(&gorm.Session{Logger: c})
	return &s, c
}
func (c *statementCount) check(t *testing.T, name string, max int) {
	t.Helper()
	t.Logf("%s: %d statements", name, c.n)
	if c.n < 1 || c.n > max {
		t.Errorf("%s: expected 1..%d database statements, got %d", name, max, c.n)
	}
	c.n = 0
}

func TestTenantRoleListReadBudget(t *testing.T) {
	f := setup(t)
	owner := ctx(f.owner)
	s, c := f.measured()
	for i := 2; i <= 100; i++ {
		if i > 2 {
			_, err := f.s.SaveRole(owner, "alpha", "", RoleInput{Name: fmt.Sprintf("Trial-%03d", i), Enabled: i%2 == 0, Permissions: map[string]string{"projects.read": "own"}, Reason: "role list fixture"}, false)
			must(t, err)
		}
		if i != 2 && i != 20 && i != 100 {
			continue
		}
		rows, err := s.Roles(owner, "alpha")
		must(t, err)
		if len(rows) != i {
			t.Fatalf("expected %d roles, got %d", i, len(rows))
		}
		for j, row := range rows {
			if row.TenantID == nil || *row.TenantID != "alpha" || row.HeldByMe != (row.ID == f.ownerRole) || row.Permissions["projects.read"] == "" ||
				j > 0 && rows[j-1].CanonicalName > row.CanonicalName {
				t.Fatal("lost scope, order, assignment or role permissions")
			}
		}
		c.check(t, fmt.Sprintf("%d roles", i), 3)
	}
}

func TestMemberListBoundedReadsRespectPausedGrants(t *testing.T) {
	f := setup(t)
	owner := ctx(f.owner)
	high := RoleInput{Name: "Paused", Enabled: true, Permissions: map[string]string{"projects.read": "tenant"}, Reason: "grant fixture"}
	role, err := f.s.SaveRole(owner, "alpha", "", high, false)
	must(t, err)
	_, err = f.s.AddMember(owner, "alpha", AddMemberInput{AccountID: f.target.ID, RoleIDs: []string{role.After.ID, f.limitedRole.ID}, Reason: "grant fixture"})
	must(t, err)
	high.Enabled = false
	high.Version = role.After.Version
	_, err = f.s.SaveRole(owner, "alpha", role.After.ID, high, false)
	must(t, err)
	s, c := f.measured()
	rows, err := s.Members(ctx(f.limited), "alpha", 100, 0)
	must(t, err)
	c.check(t, "members with multiple assignments", 5)
	if len(rows) != 3 {
		t.Fatalf("expected three members, got %d", len(rows))
	}
	for _, m := range rows {
		if m.CanChangeState {
			t.Fatal("self, owner, and paused out-of-range grants cannot be managed")
		}
		if m.AccountID == f.target.ID && (len(m.RoleIDs) != 2 || m.RoleIDs[0] >= m.RoleIDs[1]) {
			t.Fatal("paused role missing or out of order")
		}
	}
	page, err := s.Members(owner, "alpha", 1, 1)
	must(t, err)
	if len(page) != 1 || page[0].ID != rows[1].ID || len(page[0].RoleIDs) != len(rows[1].RoleIDs) || page[0].CanChangeState != (page[0].AccountID != f.owner.ID) {
		t.Fatal("member projection changed pagination")
	}
}

func TestAccountSpaceReadBudget(t *testing.T) {
	f := setup(t)
	s, c := f.measured()
	for i := 1; i <= 20; i++ {
		if i > 1 {
			_, err := f.s.CreateTenant(ctx(f.platform), TenantInput{ID: fmt.Sprintf("space%02d", i), DisplayName: fmt.Sprintf("Space %d", i), InitialOwnerAccountID: f.owner.ID, Reason: "space fixture"})
			must(t, err)
		}
		if i != 1 && i != 5 && i != 20 {
			continue
		}
		self, err := s.Self(ctx(f.owner))
		must(t, err)
		c.check(t, fmt.Sprintf("profile, %d tenants", i), 6)
		caps, err := s.Capabilities(ctx(f.owner))
		must(t, err)
		c.check(t, fmt.Sprintf("capabilities, %d tenants", i), 3)
		if len(self.TenantRoles) != i || len(caps.Spaces) != i || caps.Fingerprint == "" {
			t.Fatal("incomplete account context")
		}
		for _, m := range self.TenantRoles {
			if !m.Owner || len(m.RoleNames) != 1 || m.RoleNames[0] != "租户所有者" {
				t.Fatal("unexpected owner profile")
			}
		}
		for j, space := range caps.Spaces {
			if space.Kind != "tenant" || space.Actions["projects"]["update"] != "tenant" || j > 0 && space.TenantID <= caps.Spaces[j-1].TenantID {
				t.Fatal("wrong space ordering or action scope")
			}
		}
	}
	// A zero-role member still has a space. A platform grant never fills it.
	_, err := f.s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.platform.ID, Reason: "zero roles"})
	must(t, err)
	caps, err := s.Capabilities(ctx(f.platform))
	must(t, err)
	if len(caps.Spaces) != 2 || caps.Spaces[0].Kind != "platform" || caps.Spaces[1].TenantID != "alpha" || len(caps.Spaces[1].Permissions) != 0 || len(caps.Spaces[1].Actions) != 0 {
		t.Fatal("platform privileges leaked or empty membership lost")
	}
}
