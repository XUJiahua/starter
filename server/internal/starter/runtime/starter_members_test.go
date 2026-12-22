package runtime

import (
	"context"
	"encoding/json"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
	"gorm.io/gorm"
	"strings"
	"testing"
)

func TestOnlineMemberHTTPBoundaries(t *testing.T) {
	for _, scenario := range []string{"self", "last_owner", "foreign_tenant", "pause_and_remove", "audit_rollback", "strict_json"} {
		t.Run(scenario, func(t *testing.T) {
			f := attachmentSetup(t)
			var owner identitystore.Member
			mustAdmin(t, f.db.Raw(`SELECT m.* FROM starter_tenant_members m JOIN starter_tenant_assignments x ON x.member_id=m.id AND x.tenant_id=m.tenant_id JOIN starter_roles r ON r.id=x.role_id AND r.builtin_key='tenant_owner' WHERE m.tenant_id='alpha'`).Scan(&owner).Error)
			token, e := testfixture.Token(context.Background(), f.db, "gva:"+owner.AccountID)
			mustAdmin(t, e)
			f.tokens = append(f.tokens, token)
			index := len(f.tokens) - 1
			var target identitystore.Member
			mustAdmin(t, f.db.Where("tenant_id='alpha' AND account_id=?", strings.TrimPrefix(f.subjects[4], "gva:")).Take(&target).Error)
			state := func(m identitystore.Member, enabled bool) string {
				raw, _ := json.Marshal(identityadmin.MemberStateInput{Enabled: enabled, Version: m.Version, AssignmentVersion: m.AssignmentVersion, Reason: "test mutation"})
				return string(raw)
			}
			base := "/starter/tenants/alpha/members/"
			switch scenario {
			case "self":
				f.call(t, index, "PATCH", base+owner.ID, state(owner, false), 403)
				f.call(t, index, "DELETE", base+owner.ID, state(owner, false), 403)
				f.call(t, index, "PUT", base+owner.ID+"/assignments", `{"roleIds":[],"memberVersion":1,"assignmentVersion":1,"reason":"self attempt"}`, 403)
			case "last_owner":
				service := identityadmin.New(f.db, modules.Catalog(), "local", true)
				role, e := service.SaveRole(testfixture.Actor("gva:"+owner.AccountID), "alpha", "", identityadmin.RoleInput{Name: "Limited manager", Enabled: true, Permissions: map[string]string{"members.read": "tenant", "members.manage": "tenant", "roles.read": "tenant", "assignments.read": "tenant", "assignments.manage": "tenant"}, Reason: "fixture manager"}, false)
				mustAdmin(t, e)
				_, e = service.SetAssignments(testfixture.Actor("gva:"+owner.AccountID), "alpha", target.ID, identityadmin.AssignmentsInput{RoleIDs: []string{role.After.ID}, MemberVersion: target.Version, AssignmentVersion: target.AssignmentVersion, Reason: "fixture manager"})
				mustAdmin(t, e)
				// A bounded manager cannot revoke the full owner role, independently of count protection.
				f.call(t, 4, "PATCH", base+owner.ID, state(owner, false), 403)
			case "foreign_tenant":
				f.call(t, index, "PATCH", "/starter/tenants/beta/members/"+target.ID, state(target, false), 403)
				f.call(t, 0, "GET", "/starter/tenants/alpha/members", "", 403)
			case "pause_and_remove":
				f.call(t, index, "PATCH", base+target.ID, state(target, false), 200)
				mustAdmin(t, f.db.Where("id=?", target.ID).Take(&target).Error)
				f.call(t, index, "PATCH", base+target.ID, state(target, true), 200)
				mustAdmin(t, f.db.Where("id=?", target.ID).Take(&target).Error)
				f.call(t, index, "DELETE", base+target.ID, state(target, false), 200)
				var n int64
				mustAdmin(t, f.db.Table("starter_tenant_assignments").Where("member_id=?", target.ID).Count(&n).Error)
				if n != 0 {
					t.Fatal("removed member retained assignments")
				}
			case "audit_rollback":
				mustAdmin(t, f.db.Callback().Create().Before("gorm:create").Register("member:audit-fail", func(tx *gorm.DB) {
					if tx.Statement.Table == "starter_identity_audit_events" {
						tx.AddError(gorm.ErrInvalidTransaction)
					}
				}))
				f.call(t, index, "PATCH", base+target.ID, state(target, false), 503)
				mustAdmin(t, f.db.Where("id=?", target.ID).Take(&target).Error)
				if !target.Enabled {
					t.Fatal("audit failure committed member state")
				}
			case "strict_json":
				for _, body := range []string{`{"enabled":false,"enabled":true,"version":1,"assignmentVersion":1,"reason":"duplicate"}`, `{"enabled":false,"version":1,"assignmentVersion":1,"reason":"unknown","ownerId":"forged"}`, `{"enabled":false} {}`} {
					f.call(t, index, "PATCH", base+target.ID, body, 400)
				}
			}
		})
	}
}
