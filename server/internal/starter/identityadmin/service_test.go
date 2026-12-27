package identityadmin

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type fixture struct {
	t                                *testing.T
	db                               *gorm.DB
	s                                *Service
	platform, owner, limited, target identitystore.Account
	tenant                           identitystore.Tenant
	ownerRole                        string
	limitedRole                      identitystore.Role
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
func ctx(a identitystore.Account) context.Context {
	return identity.WithAuthentication(identity.WithPrincipal(context.Background(), identity.GVA(a.ID)), identity.AuthenticationInfo{Kind: "local", SessionHash: "fixture"})
}
func setup(t *testing.T) *fixture {
	t.Helper()
	db := testutil.Open(t)
	must(t, migrate.Install(context.Background(), db))
	s := New(db, access.CoreCatalog(), "mixed", true)
	f := &fixture{t: t, db: db, s: s}
	in := AccountInput{Username: "platform", DisplayName: "Platform", TemporaryPassword: "fixture-password-123!", Reason: "disposable fixture"}
	var err error
	f.platform, err = s.Init(context.Background(), in)
	must(t, err)
	create := func(name string) identitystore.Account {
		in.Username = name
		in.DisplayName = name
		in.Email = name + "@fixture.test"
		a, e := s.CreateAccount(ctx(f.platform), "", in)
		must(t, e)
		return a.Account
	}
	f.owner = create("owner")
	f.limited = create("limited")
	f.target = create("target")
	f.tenant, err = s.CreateTenant(ctx(f.platform), TenantInput{ID: "alpha", DisplayName: "星河工作室", InitialOwnerAccountID: f.owner.ID, Reason: "fixture tenant"})
	must(t, err)
	var r identitystore.Role
	must(t, db.Where("tenant_id='alpha' AND builtin_key='tenant_owner'").Take(&r).Error)
	f.ownerRole = r.ID
	grants := map[string]string{"tenant.read": "tenant", "members.read": "tenant", "members.manage": "tenant", "accounts.search": "tenant", "accounts.create": "tenant", "roles.read": "tenant", "roles.manage": "tenant", "assignments.read": "tenant", "assignments.manage": "tenant", "projects.read": "own", "projects.create": "own", "projects.update": "own"}
	result, err := s.SaveRole(ctx(f.owner), "alpha", "", RoleInput{Name: "有限管理员", Enabled: true, Permissions: grants, Reason: "fixture bounded admin"}, false)
	must(t, err)
	f.limitedRole = result.After
	_, err = s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.limited.ID, RoleIDs: []string{result.After.ID}, Reason: "fixture member"})
	must(t, err)
	return f
}
func (f *fixture) member(a identitystore.Account) identitystore.Member {
	f.t.Helper()
	var m identitystore.Member
	must(f.t, f.db.Where("tenant_id='alpha' AND account_id=?", a.ID).Take(&m).Error)
	return m
}

func TestMembershipProjectionKeepsRoleNamesPrivate(t *testing.T) {
	f := setup(t)
	// RoleNames comes from the self-only query, never the membership scan.
	statement := &gorm.Statement{DB: f.db}
	must(t, statement.Parse(&Membership{}))
	view, err := f.s.Self(ctx(f.limited))
	must(t, err)
	if len(view.TenantRoles) != 1 || len(view.TenantRoles[0].RoleNames) != 1 || view.TenantRoles[0].RoleNames[0] != f.limitedRole.Name {
		t.Fatal("account must receive its own role names")
	}
	rows, err := f.s.AccountTenants(ctx(f.platform), f.limited.ID)
	must(t, err)
	if len(rows) != 1 || rows[0].CustomRoles != 1 || rows[0].RoleNames != nil {
		t.Fatal("platform readers must only receive the custom role count")
	}
}

func TestInitSingleUseAndPlatformNoTenantBypass(t *testing.T) {
	f := setup(t)
	_, err := f.s.Init(context.Background(), AccountInput{Username: "another", TemporaryPassword: "fixture-password-123!", Reason: "cannot take over"})
	if !errors.Is(err, access.ErrConflict) {
		t.Fatalf("reinit: %v", err)
	}
	if err := f.s.Require(ctx(f.platform), f.db, "alpha", "projects.read"); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("platform tenant bypass: %v", err)
	}
	if err := f.s.Require(ctx(f.owner), f.db, "", "platform.accounts.read"); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("owner platform bypass: %v", err)
	}
}

func TestMemberStateCapabilityDoesNotRequireAssignmentDisclosure(t *testing.T) {
	f := setup(t)
	_, err := f.s.SaveRole(ctx(f.owner), "alpha", f.limitedRole.ID, RoleInput{Name: "Members only", Enabled: true, Permissions: map[string]string{"members.read": "tenant", "members.manage": "tenant"}, Version: f.limitedRole.Version, Reason: "remove unrelated administrative keys"}, false)
	must(t, err)
	target, err := f.s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.target.ID, Reason: "no-role member"})
	must(t, err)
	rows, err := f.s.Members(ctx(f.limited), "alpha", 25, 0)
	must(t, err)
	for _, row := range rows {
		if len(row.RoleIDs) != 0 {
			t.Fatal("members.read exposed assignments")
		}
		if row.CanChangeState != (row.AccountID == f.target.ID) {
			t.Fatalf("wrong state capability for %s", row.AccountID)
		}
	}
	_, err = f.s.SetMember(ctx(f.limited), "alpha", target.ID, MemberStateInput{Version: target.Version, AssignmentVersion: target.AssignmentVersion, Enabled: false, Reason: "pause without reading assignments"}, false)
	must(t, err)
}
func TestCompleteGrantBoundsAndOwnAssignments(t *testing.T) {
	f := setup(t)
	_, err := f.s.SaveRole(ctx(f.limited), "alpha", "", RoleInput{Name: "Too broad", Enabled: true, Permissions: map[string]string{"projects.read": "tenant"}, Reason: "attempt"}, false)
	if !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("over-scope: %v", err)
	}
	_, err = f.s.SaveRole(ctx(f.limited), "alpha", "", RoleInput{Name: "Cross-layer", Enabled: true, Permissions: map[string]string{"platform.accounts.read": "platform"}, Reason: "attempt"}, false)
	if !errors.Is(err, access.ErrInvalid) {
		t.Fatalf("cross-layer: %v", err)
	}
	_, err = f.s.AddMember(ctx(f.limited), "alpha", AddMemberInput{AccountID: f.target.ID, RoleIDs: []string{f.ownerRole}, Reason: "attempt"})
	if !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("owner role grant: %v", err)
	}
	m := f.member(f.limited)
	_, err = f.s.SetAssignments(ctx(f.limited), "alpha", m.ID, AssignmentsInput{RoleIDs: []string{}, AssignmentVersion: m.AssignmentVersion, MemberVersion: m.Version, Reason: "remove own"})
	if !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("own allocation: %v", err)
	}
	_, err = f.s.SetMember(ctx(f.limited), "alpha", m.ID, MemberStateInput{Version: m.Version, AssignmentVersion: m.AssignmentVersion, Reason: "disable self"}, false)
	if !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("own member: %v", err)
	}
	in := RoleInput{Name: f.limitedRole.Name, Description: "metadata only", Enabled: true, Permissions: f.limitedRole.Permissions, Version: f.limitedRole.Version, Reason: "rename"}
	edited, err := f.s.SaveRole(ctx(f.limited), "alpha", f.limitedRole.ID, in, false)
	must(t, err)
	in.Version = edited.After.Version
	in.Permissions = map[string]string{"roles.read": "tenant"}
	_, err = f.s.SaveRole(ctx(f.limited), "alpha", f.limitedRole.ID, in, false)
	if !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("own shared role change: %v", err)
	}
}
func TestPauseRestoresAndRemoveDoesNotReviveAssignments(t *testing.T) {
	f := setup(t)
	m, err := f.s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.target.ID, RoleIDs: []string{f.limitedRole.ID}, Reason: "join"})
	must(t, err)
	_, err = f.s.SetMember(ctx(f.owner), "alpha", m.ID, MemberStateInput{Enabled: false, Version: m.Version, AssignmentVersion: m.AssignmentVersion, Reason: "pause"}, false)
	must(t, err)
	if err := f.s.Require(ctx(f.target), f.db, "alpha", "projects.read"); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("paused access: %v", err)
	}
	paused := f.member(f.target)
	ids, err := roleIDs(f.db, paused)
	must(t, err)
	if len(ids) != 1 {
		t.Fatal("pause deleted assignments")
	}
	enabled, err := f.s.SetMember(ctx(f.owner), "alpha", m.ID, MemberStateInput{Enabled: true, Version: paused.Version, AssignmentVersion: paused.AssignmentVersion, Reason: "resume"}, false)
	must(t, err)
	must(t, f.s.Require(ctx(f.target), f.db, "alpha", "projects.read"))
	_, err = f.s.SetMember(ctx(f.owner), "alpha", m.ID, MemberStateInput{Version: enabled.Version, AssignmentVersion: enabled.AssignmentVersion, Reason: "remove"}, true)
	must(t, err)
	rejoined, err := f.s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.target.ID, Reason: "rejoin"})
	must(t, err)
	ids, err = roleIDs(f.db, rejoined)
	must(t, err)
	if len(ids) != 0 || rejoined.ID == m.ID {
		t.Fatal("removed assignments or member ID revived")
	}
	if err := f.s.Require(ctx(f.target), f.db, "alpha", "projects.read"); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("unassigned member access: %v", err)
	}
}
func TestLastOwnerAccountProtectionAndExplicitPlatformAppointment(t *testing.T) {
	f := setup(t)
	_, err := f.s.SetAccountEnabled(ctx(f.platform), f.owner.ID, AccountStateInput{Version: f.owner.Version, Enabled: false, Reason: "departing"})
	var protection *ProtectionError
	if !errors.As(err, &protection) || len(protection.Tenants) != 1 || protection.Tenants[0].ID != "alpha" {
		t.Fatalf("last owner: %#v %v", protection, err)
	}
	var a identitystore.Account
	must(t, f.db.Where("id=?", f.owner.ID).Take(&a).Error)
	if !a.Enabled {
		t.Fatal("last owner disable committed")
	}
	appointed, err := f.s.PlatformAppoint(ctx(f.platform), "alpha", true, AppointmentInput{AccountID: f.platform.ID, TenantVersion: f.tenant.Version, Reason: "explicit recovery"})
	must(t, err)
	if appointed.PlatformAppointedBy == nil || *appointed.PlatformAppointedBy != f.platform.ID {
		t.Fatal("platform provenance missing")
	}
	must(t, f.s.Require(ctx(f.platform), f.db, "alpha", "projects.read"))
	_, err = f.s.SetAccountEnabled(ctx(f.platform), f.owner.ID, AccountStateInput{Version: f.owner.Version, Enabled: false, Reason: "handoff complete"})
	must(t, err)
}
func TestIdentityAuditFailureRollsBackWholeTenantCreation(t *testing.T) {
	f := setup(t)
	must(t, f.db.Callback().Create().Before("gorm:create").Register("fixture:identity-audit-failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "starter_identity_audit_events" {
			tx.AddError(errors.New("fixture audit failure"))
		}
	}))
	_, err := f.s.CreateTenant(ctx(f.platform), TenantInput{ID: "audit-fail", DisplayName: "Failure", InitialOwnerAccountID: f.target.ID, Reason: "rollback"})
	if err == nil {
		t.Fatal("audit failure succeeded")
	}
	for _, table := range []string{"starter_tenants", "starter_roles", "starter_tenant_members", "starter_tenant_assignments"} {
		var n int64
		column := "tenant_id"
		if table == "starter_tenants" {
			column = "id"
		}
		must(t, f.db.Table(table).Where(column+"=?", "audit-fail").Count(&n).Error)
		if n != 0 {
			t.Fatalf("%s partially committed", table)
		}
	}
}
func TestDirectoryLiteralSearchMinimalFieldsAndForeignTenant(t *testing.T) {
	f := setup(t)
	rows, err := f.s.SearchAccounts(ctx(f.limited), "alpha", "target", 20, 0)
	must(t, err)
	if len(rows) != 1 || rows[0].AccountID != f.target.ID || rows[0].InTenant {
		t.Fatalf("bare directory account %#v", rows)
	}
	rows, err = f.s.SearchAccounts(ctx(f.limited), "alpha", "%@", 20, 0)
	must(t, err)
	if len(rows) != 0 {
		t.Fatal("LIKE wildcard was not literal")
	}
	if _, err := f.s.SearchAccounts(ctx(f.target), "alpha", "target", 20, 0); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("bare directory access: %v", err)
	}
	if _, err := f.s.SearchAccounts(ctx(f.limited), "beta", "target", 20, 0); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("foreign tenant directory: %v", err)
	}
	// Composite FK must reject a platform role even if an adapter forgot its check.
	m := f.member(f.limited)
	var r identitystore.Role
	must(t, f.db.Where("kind='platform'").Take(&r).Error)
	err = f.db.Create(&identitystore.TenantAssignment{TenantID: "alpha", MemberID: m.ID, RoleID: r.ID, Source: "tenant", GrantedBy: "fixture", GrantedAt: identitystore.Now()}).Error
	if err == nil {
		t.Fatal("cross-layer role FK accepted")
	}
	// A valid-looking foreign member UUID must never select another tenant's row.
	if _, err := member(f.db, "beta", m.ID); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("foreign member lookup: %v", err)
	}
	if _, err := member(f.db, "alpha", uuid.NewString()); !errors.Is(err, access.ErrNotFound) {
		t.Fatalf("unknown member: %v", err)
	}
}

func TestPausedAssignmentsEditableAndDisabledAccountsOnlyRevoke(t *testing.T) {
	f := setup(t)
	m, e := f.s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.target.ID, RoleIDs: []string{f.limitedRole.ID}, Reason: "fixture target"})
	must(t, e)
	m, e = f.s.SetMember(ctx(f.owner), "alpha", m.ID, MemberStateInput{Enabled: false, Version: m.Version, AssignmentVersion: m.AssignmentVersion, Reason: "pause target"}, false)
	must(t, e)
	set, e := f.s.SetAssignments(ctx(f.owner), "alpha", m.ID, AssignmentsInput{RoleIDs: []string{}, MemberVersion: m.Version, AssignmentVersion: m.AssignmentVersion, Reason: "revoke paused"})
	must(t, e)
	if set.Member.Enabled || len(set.RoleIDs) != 0 {
		t.Fatal("paused assignment mutation activated member")
	}
	set, e = f.s.SetAssignments(ctx(f.owner), "alpha", m.ID, AssignmentsInput{RoleIDs: []string{f.limitedRole.ID}, MemberVersion: set.Member.Version, AssignmentVersion: set.Member.AssignmentVersion, Reason: "grant paused"})
	must(t, e)
	_, e = f.s.SetAccountEnabled(ctx(f.platform), f.target.ID, AccountStateInput{Enabled: false, Version: f.target.Version, Reason: "disable account"})
	must(t, e)
	set, e = f.s.SetAssignments(ctx(f.owner), "alpha", m.ID, AssignmentsInput{RoleIDs: []string{}, MemberVersion: set.Member.Version, AssignmentVersion: set.Member.AssignmentVersion, Reason: "revoke disabled"})
	must(t, e)
	_, e = f.s.SetAssignments(ctx(f.owner), "alpha", m.ID, AssignmentsInput{RoleIDs: []string{f.limitedRole.ID}, MemberVersion: set.Member.Version, AssignmentVersion: set.Member.AssignmentVersion, Reason: "grant disabled"})
	if e == nil {
		t.Fatal("new role grant to disabled account accepted")
	}
}
func TestConcurrentLastOwnerProtection(t *testing.T) {
	f := setup(t)
	if f.db.Dialector.Name() != "postgres" {
		t.Skip("two-connection PostgreSQL serialization assertion")
	}
	_, e := f.s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.target.ID, RoleIDs: []string{f.ownerRole}, Reason: "second owner"})
	must(t, e)
	ready := make(chan struct{}, 2)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, a := range []identitystore.Account{f.owner, f.target} {
		go func(a identitystore.Account) {
			ready <- struct{}{}
			<-start
			_, err := f.s.SetAccountEnabled(ctx(f.platform), a.ID, AccountStateInput{Enabled: false, Version: a.Version, Reason: "concurrent owner removal"})
			results <- err
		}(a)
	}
	<-ready
	<-ready
	close(start)
	succeeded, conflicted := 0, 0
	for range 2 {
		err := <-results
		if err == nil {
			succeeded++
		} else if errors.Is(err, access.ErrConflict) {
			conflicted++
		} else {
			t.Fatal(err)
		}
	}
	if succeeded != 1 || conflicted != 1 {
		t.Fatalf("owners removed concurrently: success=%d conflict=%d", succeeded, conflicted)
	}
	must(t, f.s.Protect(f.db))
	var count int64
	must(t, f.db.Table("starter_identity_audit_events").Where("action='account.update' AND resource_id IN ?", []string{f.owner.ID, f.target.ID}).Count(&count).Error)
	if count != 1 {
		t.Fatalf("audit rollback missing: %d", count)
	}
}

func TestRoleImpactSeparatesMemberAndAssignmentDisclosure(t *testing.T) {
	f := setup(t)
	grants := map[string]string{"roles.read": "tenant", "roles.manage": "tenant", "projects.read": "own"}
	_, err := f.s.SaveRole(ctx(f.owner), "alpha", f.limitedRole.ID, RoleInput{Name: "Role editor only", Enabled: true, Permissions: grants, Version: f.limitedRole.Version, Reason: "separate member disclosure"}, false)
	must(t, err)
	role, err := f.s.SaveRole(ctx(f.owner), "alpha", "", RoleInput{Name: "Target reader", Enabled: true, Permissions: map[string]string{"projects.read": "own"}, Reason: "target role"}, false)
	must(t, err)
	_, err = f.s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.target.ID, RoleIDs: []string{role.After.ID}, Reason: "target assignment"})
	must(t, err)
	in := RoleInput{Name: "Edited target reader", Enabled: true, Permissions: role.After.Permissions, Version: role.After.Version, Reason: "preview without member read"}
	for _, missing := range []string{"members.read", "assignments.read"} {
		// A grant of only the other read key must not disclose people either.
		limitedGrants := map[string]string{"roles.read": "tenant", "roles.manage": "tenant", "projects.read": "own"}
		if missing == "members.read" {
			limitedGrants["assignments.read"] = "tenant"
		} else {
			limitedGrants["members.read"] = "tenant"
		}
		var current identitystore.Role
		must(t, f.db.Where("id=?", f.limitedRole.ID).Take(&current).Error)
		_, err = f.s.SaveRole(ctx(f.owner), "alpha", current.ID, RoleInput{Name: "Role editor only", Enabled: true, Permissions: limitedGrants, Version: current.Version, Reason: "individual disclosure permission"}, false)
		must(t, err)
		impact, err := f.s.PreviewRole(ctx(f.limited), "alpha", role.After.ID, in)
		must(t, err)
		if impact.MemberCount != 1 || impact.MemberDetailsVisible || len(impact.Members) != 0 {
			t.Fatalf("%s leaked holders: %+v", missing, impact)
		}
	}
	saved, err := f.s.SaveRole(ctx(f.limited), "alpha", role.After.ID, in, false)
	must(t, err)
	if saved.MemberCount != 1 || saved.MemberDetailsVisible || len(saved.Members) != 0 {
		t.Fatalf("save leaked holders: %+v", saved)
	}
	in.Version = saved.After.Version
	visible, err := f.s.PreviewRole(ctx(f.owner), "alpha", role.After.ID, in)
	must(t, err)
	if visible.MemberCount != 1 || !visible.MemberDetailsVisible || len(visible.Members) != 1 || visible.Members[0].AccountID != f.target.ID {
		t.Fatalf("owner lost holder details: %+v", visible)
	}
}

func TestPlatformAuditIncludesExplicitTenantGovernanceOnly(t *testing.T) {
	f := setup(t)
	must(t, Audit(ctx(f.platform), f.db, "alpha", "platform.fixture", "target", "platform", "explicit platform governance", nil, nil))
	must(t, Audit(ctx(f.owner), f.db, "alpha", "tenant.fixture", "target", "tenant", "tenant private governance", nil, nil))
	must(t, Audit(ctx(f.owner), f.db, "alpha", "business.fixture", "target", "business", "business private event", nil, nil))
	rows, err := f.s.AuditEvents(ctx(f.platform), "", AuditFilter{Resource: "target"}, 100, 0)
	must(t, err)
	if len(rows) != 1 || rows[0].Action != "platform.fixture" {
		t.Fatalf("platform audit omitted governance or leaked tenant events: %+v", rows)
	}
	rows, err = f.s.AuditEvents(ctx(f.platform), "", AuditFilter{Resource: "unrelated-resource"}, 100, 0)
	must(t, err)
	if len(rows) != 0 {
		t.Fatalf("platform OR predicate bypassed resource filter: %+v", rows)
	}
	rows, err = f.s.AuditEvents(ctx(f.owner), "alpha", AuditFilter{Resource: "target"}, 100, 0)
	must(t, err)
	if len(rows) != 3 {
		t.Fatalf("tenant lost governance history: %+v", rows)
	}
}

func TestPlatformAppointmentAuditsRestoredCustomRoles(t *testing.T) {
	f := setup(t)
	m := f.member(f.limited)
	paused, e := f.s.SetMember(ctx(f.owner), "alpha", m.ID, MemberStateInput{Enabled: false, Version: m.Version, AssignmentVersion: m.AssignmentVersion, Reason: "pause custom roles"}, false)
	must(t, e)
	// Audit failure must leave the member paused with no new owner assignment.
	must(t, f.db.Callback().Create().Before("gorm:create").Register("test:appointment-audit", func(tx *gorm.DB) {
		if tx.Statement.Table == "starter_identity_audit_events" {
			tx.AddError(errors.New("audit failure"))
		}
	}))
	_, e = f.s.PlatformAppoint(ctx(f.platform), "alpha", true, AppointmentInput{AccountID: f.limited.ID, TenantVersion: f.tenant.Version, Reason: "restore explicitly"})
	if e == nil {
		t.Fatal("audit failure committed appointment")
	}
	must(t, f.db.Callback().Create().Remove("test:appointment-audit"))
	if f.member(f.limited).Enabled {
		t.Fatal("audit rollback restored member")
	}
	restored, e := f.s.PlatformAppoint(ctx(f.platform), "alpha", true, AppointmentInput{AccountID: f.limited.ID, TenantVersion: f.tenant.Version, Reason: "restore explicitly"})
	must(t, e)
	if !restored.Enabled || restored.Version != paused.Version+1 {
		t.Fatal("not restored")
	}
	var event struct{ AfterJSON string }
	must(t, f.db.Table("starter_identity_audit_events").Where("action=? AND resource_id=?", "tenant.owner.platform.assign", m.ID).Take(&event).Error)
	var after struct {
		RestoredRoles []struct{ ID, Name string } `json:"restoredRoles"`
	}
	must(t, json.Unmarshal([]byte(event.AfterJSON), &after))
	if len(after.RestoredRoles) != 1 || after.RestoredRoles[0].ID != f.limitedRole.ID || after.RestoredRoles[0].Name != f.limitedRole.Name {
		t.Fatal("missing restored roles", event.AfterJSON)
	}
}
