package identityadmin

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"unicode"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
)

func TestTenantSlugIsReadableAndValid(t *testing.T) {
	for in, want := range map[string]string{
		"星河工作室": "xing-he-gong-zuo-shi", "华东 销售部": "hua-dong-xiao-shou-bu", "Acme Studio": "acme-studio",
		"Café Ünïcode": "cafe-unicode", "ＡＢＣ 123": "abc-123", "R&D_团队": "r-d-tuan-dui", "  --!!": "tenant", "😀": "tenant",
	} {
		if got := TenantSlug(in); got != want || !access.ValidTenant(got) {
			t.Errorf("TenantSlug(%q) = %q, want %q", in, got, want)
		}
	}
	long := TenantSlug(strings.Repeat("长", 100))
	if len(long) > 90 || !access.ValidTenant(long) || strings.HasSuffix(long, "-") || !access.ValidTenant(long+"-abcdef") {
		t.Fatalf("long slug %q", long)
	}
}

func TestTemporaryPasswordStrength(t *testing.T) {
	seen := map[string]bool{}
	for i := range 200 {
		p, err := TemporaryPassword()
		must(t, err)
		if len(p) != 24 || seen[p] {
			t.Fatalf("length or repeat: %q", p)
		}
		seen[p] = true
		var upper, lower, digit, symbol bool
		for _, r := range p {
			upper, lower, digit = upper || unicode.IsUpper(r), lower || unicode.IsLower(r), digit || unicode.IsDigit(r)
			symbol = symbol || strings.ContainsRune(passwordClasses[3], r)
		}
		if !upper || !lower || !digit || !symbol {
			t.Fatalf("missing class: %q", p)
		}
		if i < 3 {
			_, err := PasswordHash(p)
			must(t, err)
		}
	}
}

func TestGeneratedPasswordsAreReturnedOnceAndNeverAudited(t *testing.T) {
	f := setup(t)
	created, err := f.s.CreateAccount(ctx(f.platform), "", AccountInput{Username: "generated", DisplayName: "Generated", Reason: "generated password"})
	must(t, err)
	reset, err := f.s.ResetPassword(ctx(f.platform), created.ID, ResetPasswordInput{Version: created.Version, Reason: "reset"})
	must(t, err)
	if created.TemporaryPassword == "" || reset.TemporaryPassword == "" || created.TemporaryPassword == reset.TemporaryPassword {
		t.Fatal("passwords not generated per operation")
	}
	var leaked int64
	must(t, f.db.Table("starter_identity_audit_events").Where("before_json LIKE ? OR after_json LIKE ? OR before_json LIKE ? OR after_json LIKE ?", "%"+created.TemporaryPassword+"%", "%"+created.TemporaryPassword+"%", "%"+reset.TemporaryPassword+"%", "%"+reset.TemporaryPassword+"%").Count(&leaked).Error)
	if leaked != 0 {
		t.Fatal("temporary password audited")
	}
}

func TestTenantIDGeneratedUniquelyAndFixtureIDsExplicit(t *testing.T) {
	f := setup(t)
	in := TenantInput{DisplayName: "星河工作室", InitialOwnerAccountID: f.target.ID, Reason: "generated"}
	a, err := f.s.CreateTenant(ctx(f.platform), in)
	must(t, err)
	b, err := f.s.CreateTenant(ctx(f.platform), in)
	must(t, err)
	if a.ID != "xing-he-gong-zuo-shi" || !strings.HasPrefix(b.ID, a.ID+"-") || len(b.ID) != len(a.ID)+7 {
		t.Fatalf("ids %q %q", a.ID, b.ID)
	}
	preview, err := f.s.PreviewTenantID(ctx(f.platform), "星河工作室")
	must(t, err)
	if preview.ID != a.ID || !preview.Suffixed {
		t.Fatalf("preview %+v", preview)
	}
	if _, err := f.s.PreviewTenantID(ctx(f.owner), "星河工作室"); !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("tenant owner previewed platform IDs: %v", err)
	}
	in.ID = "alpha"
	if _, err := f.s.CreateTenant(ctx(f.platform), in); access.ReasonCode(err) != "tenant_id_taken" {
		t.Fatalf("explicit fixture ID conflict: %v", err)
	}
}

func TestAuditAndAssignerLabelsFollowDirectoryVisibility(t *testing.T) {
	f := setup(t)
	platformRows, err := f.s.AuditEvents(ctx(f.platform), "", AuditFilter{Action: "tenant.create"}, 25, 0)
	must(t, err)
	if len(platformRows) != 1 || platformRows[0].ActorLabel == nil || platformRows[0].ActorLabel.Detail != "platform" || platformRows[0].ResourceLabel.Name != "星河工作室" || platformRows[0].ActorAccountID != f.platform.ID {
		t.Fatalf("platform labels: %+v", platformRows)
	}
	ownerRows, err := f.s.AuditEvents(ctx(f.owner), "alpha", AuditFilter{Actor: f.owner.ID}, 25, 0)
	must(t, err)
	if len(ownerRows) == 0 || ownerRows[0].ActorLabel == nil || ownerRows[0].ActorLabel.Name != "owner" || ownerRows[0].ActorLabel.Detail != "owner@fixture.test" {
		t.Fatalf("owner sees own member labels: %+v", ownerRows)
	}
	// An audit-only role sees member names but not emails, usernames or non-members.
	_, err = f.s.SaveRole(ctx(f.owner), "alpha", f.limitedRole.ID, RoleInput{Name: "审计只读", Enabled: true, Permissions: map[string]string{"audit.read": "tenant"}, Version: f.limitedRole.Version, Reason: "audit only"}, false)
	must(t, err)
	rows, err := f.s.AuditEvents(ctx(f.limited), "alpha", AuditFilter{}, 100, 0)
	must(t, err)
	for _, r := range rows {
		if r.ActorAccountID == f.platform.ID && r.ActorLabel != nil {
			t.Fatalf("non-member actor disclosed: %+v", r.ActorLabel)
		}
		if r.ActorLabel != nil && r.ActorLabel.Detail != "" {
			t.Fatalf("detail disclosed without members.read: %+v", r.ActorLabel)
		}
	}
	members, err := f.s.Members(ctx(f.owner), "alpha", 25, 0)
	must(t, err)
	for _, m := range members {
		if m.AccountID == f.owner.ID && (m.PlatformAppointedByLabel == nil || m.PlatformAppointedByLabel.Name != "Platform") {
			t.Fatalf("assigner label for directory holder: %+v", m.PlatformAppointedByLabel)
		}
	}
	if _, err := f.s.AuditEvents(ctx(f.platform), "", AuditFilter{Actor: "gva:not-a-uuid"}, 25, 0); !errors.Is(err, access.ErrInvalid) {
		t.Fatal("unvalidated actor filter")
	}
}

func TestRolePreviewFlagsKeysWithoutTheirDependencies(t *testing.T) {
	f := setup(t)
	impact, err := f.s.PreviewRole(ctx(f.owner), "alpha", "", RoleInput{Name: "只改不读", Enabled: true, Permissions: map[string]string{"projects.update": "tenant", "projects.delete": "tenant", "customers.read": "tenant"}, Reason: "preview"})
	must(t, err)
	if strings.Join(impact.UnusableKeys, ",") != "projects.update,projects.delete" {
		t.Fatalf("unusable keys %v", impact.UnusableKeys)
	}
}

func TestReasonCodesForConflictsAndSearch(t *testing.T) {
	f := setup(t)
	if _, err := f.s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.limited.ID, Reason: "again"}); access.ReasonCode(err) != "already_member" {
		t.Fatalf("already member: %v", err)
	}
	if _, err := f.s.SaveRole(ctx(f.owner), "alpha", f.limitedRole.ID, RoleInput{Name: f.limitedRole.Name, Enabled: true, Permissions: f.limitedRole.Permissions, Version: f.limitedRole.Version, Reason: "delete in use"}, true); access.ReasonCode(err) != "role_in_use" {
		t.Fatalf("role in use: %v", err)
	}
	if _, err := f.s.SearchAccounts(ctx(f.owner), "alpha", "o", 25, 0); access.ReasonCode(err) != "search_length" || !errors.Is(err, access.ErrInvalid) {
		t.Fatalf("search length: %v", err)
	}
	rows, err := f.s.Accounts(ctx(f.platform), "platfor", 25, 0)
	must(t, err)
	if len(rows) != 1 || rows[0].Username == nil || *rows[0].Username != "platform" {
		t.Fatalf("platform username search: %+v", rows)
	}
}

func TestSelfResetIsRefused(t *testing.T) {
	f := setup(t)
	_, err := f.s.ResetPassword(ctx(f.platform), f.platform.ID, ResetPasswordInput{Version: f.platform.Version, Reason: "self"})
	if access.ReasonCode(err) != "self_reset" || !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("self reset: %v", err)
	}
}

func TestSelfDisableIsRefused(t *testing.T) {
	f := setup(t)
	_, err := f.s.SetAccountEnabled(ctx(f.platform), f.platform.ID, AccountStateInput{Version: f.platform.Version, Enabled: false, Reason: "self"})
	if access.ReasonCode(err) != "self_disable" || !errors.Is(err, access.ErrForbidden) {
		t.Fatalf("self disable: %v", err)
	}
	// A stale version must not mask the guard.
	_, err = f.s.SetAccountEnabled(ctx(f.platform), f.platform.ID, AccountStateInput{Version: f.platform.Version + 9, Enabled: false, Reason: "self"})
	if access.ReasonCode(err) != "self_disable" {
		t.Fatalf("stale self disable: %v", err)
	}
	// Keeping yourself enabled and disabling someone else are unchanged.
	if _, err = f.s.SetAccountEnabled(ctx(f.platform), f.platform.ID, AccountStateInput{Version: f.platform.Version, Enabled: true, Reason: "keep"}); err != nil {
		t.Fatalf("self enable: %v", err)
	}
	if _, err = f.s.SetAccountEnabled(ctx(f.platform), f.limited.ID, AccountStateInput{Version: f.limited.Version, Enabled: false, Reason: "other"}); err != nil {
		t.Fatalf("disable other: %v", err)
	}
}

func TestAuditSnapshotsFollowRoleVisibility(t *testing.T) {
	f := setup(t)
	// Pause the limited member, then appoint it owner: the restored custom role is recorded.
	m := f.member(f.limited)
	_, err := f.s.SetMember(ctx(f.owner), "alpha", m.ID, MemberStateInput{Version: m.Version, AssignmentVersion: m.AssignmentVersion, Enabled: false, Reason: "pause"}, false)
	must(t, err)
	var tenant TenantView
	must(t, f.db.Table("starter_tenants").Where("id='alpha'").Take(&tenant.Tenant).Error)
	_, err = f.s.PlatformAppoint(ctx(f.platform), "alpha", true, AppointmentInput{AccountID: f.limited.ID, TenantVersion: tenant.Version, Reason: "restore"})
	must(t, err)
	whole := func(rows []AuditView) string { raw, _ := json.Marshal(rows); return string(raw) }
	platformRows, err := f.s.AuditEvents(ctx(f.platform), "", AuditFilter{Action: "tenant.owner.platform.assign"}, 25, 0)
	must(t, err)
	if len(platformRows) != 1 || strings.Contains(whole(platformRows), f.limitedRole.Name) || !strings.Contains(platformRows[0].AfterJSON, `"restoredRoleCount":1`) {
		t.Fatalf("platform saw tenant role names: %s", whole(platformRows))
	}
	ownerRows, err := f.s.AuditEvents(ctx(f.owner), "alpha", AuditFilter{Action: "tenant.owner.platform.assign"}, 25, 0)
	must(t, err)
	if len(ownerRows) != 1 || !strings.Contains(ownerRows[0].AfterJSON, f.limitedRole.Name) {
		t.Fatalf("role reader lost evidence: %s", whole(ownerRows))
	}
	_, err = f.s.SaveRole(ctx(f.owner), "alpha", "", RoleInput{Name: "审计只读", Enabled: true, Permissions: map[string]string{"audit.read": "tenant"}, Reason: "audit only"}, false)
	must(t, err)
	var role identitystore.Role
	must(t, f.db.Where("tenant_id='alpha' AND name='审计只读'").Take(&role).Error)
	_, err = f.s.AddMember(ctx(f.owner), "alpha", AddMemberInput{AccountID: f.target.ID, RoleIDs: []string{role.ID}, Reason: "auditor"})
	must(t, err)
	rows, err := f.s.AuditEvents(ctx(f.target), "alpha", AuditFilter{}, 100, 0)
	must(t, err)
	if text := whole(rows); strings.Contains(text, f.limitedRole.Name) || strings.Contains(text, "projects.read") {
		t.Fatalf("audit-only caller saw role definitions: %s", text)
	}
}
