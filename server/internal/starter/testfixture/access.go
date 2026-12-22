// Package testfixture creates explicit disposable rows and assignments using the
// current governance service. Production code must not import this package.
package testfixture

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type Access struct{ AdminSubject, AdminRole, DataRole string }

// RoleRead/RoleWrite are only a fixture shorthand for concrete per-key ROLE
// permissions. Membership stores no scopes and supplies no permission ceiling.
type MemberInput struct {
	Subject             string
	Enabled             bool
	RoleRead, RoleWrite string
}

func Account(ctx context.Context, db *gorm.DB, subject string) error {
	id, err := access.SubjectUUID(subject)
	if err != nil {
		return err
	}
	var settings identitystore.Settings
	if err = db.Where("singleton=1").Take(&settings).Error; err != nil {
		return err
	}
	if settings.InitializedAt == nil {
		if _, err = identityadmin.New(db, access.CoreCatalog(), "local", true).Init(ctx, identityadmin.AccountInput{Username: "fixture.platform", DisplayName: "Fixture platform", TemporaryPassword: "disposable-fixture-password-123!", Reason: "explicit disposable fixture"}); err != nil {
			return err
		}
	}
	name := "Disposable fixture"
	now := identitystore.Now()
	return db.WithContext(ctx).Create(&identitystore.Account{ID: id, DisplayName: &name, Enabled: true, Version: 1, PlatformAssignmentVersion: 1, CreatedAt: now, UpdatedAt: now}).Error
}
func Actor(subject string) context.Context {
	return identity.WithPrincipal(context.Background(), identity.Principal{Subject: subject})
}
func CRUD(catalog access.Catalog, read, write string) map[string]string {
	out := map[string]string{}
	for _, module := range catalog.Modules {
		for _, p := range module.Permissions {
			if p.Mode == "manage" {
				continue
			}
			scope := read
			if p.Mode == "write" {
				scope = write
			}
			if scope == "none" || scope == "" {
				continue
			}
			if strings.HasSuffix(p.Key, ".create") {
				scope = "own"
			}
			out[p.Key] = scope
		}
	}
	return out
}
func Bootstrap(ctx context.Context, db *gorm.DB, catalog access.Catalog, tenant string, members []MemberInput, dataSubjects []string) (Access, error) {
	f := Access{}
	s := identityadmin.New(db, catalog, "local", true)
	var settings identitystore.Settings
	if err := db.WithContext(ctx).Where("singleton=1").Take(&settings).Error; err != nil {
		return f, err
	}
	var platform string
	if settings.InitializedAt == nil {
		a, err := s.Init(ctx, identityadmin.AccountInput{Username: "fixture.platform", DisplayName: "Fixture platform", TemporaryPassword: "disposable-fixture-password-123!", Reason: "explicit disposable fixture"})
		if err != nil {
			return f, err
		}
		platform = a.ID
	} else {
		if err := db.Table("starter_platform_assignments").Select("account_id").Order("account_id").Limit(1).Scan(&platform).Error; err != nil {
			return f, err
		}
	}
	if tenant == "" {
		var role identitystore.Role
		if err := db.Where("builtin_key='platform_admin'").Take(&role).Error; err != nil {
			return f, err
		}
		return Access{AdminSubject: "gva:" + platform, AdminRole: role.ID}, nil
	}
	owner := uuid.NewString()
	if err := Account(ctx, db, "gva:"+owner); err != nil {
		return f, err
	}
	if _, err := s.CreateTenant(Actor("gva:"+platform), identityadmin.TenantInput{ID: tenant, DisplayName: tenant, InitialOwnerAccountID: owner, Reason: "explicit disposable fixture tenant"}); err != nil {
		return f, err
	}
	var role identitystore.Role
	if err := db.Where("tenant_id=? AND builtin_key='tenant_owner'", tenant).Take(&role).Error; err != nil {
		return f, err
	}
	f.AdminSubject = "gva:" + owner
	f.AdminRole = role.ID
	for _, input := range members {
		id, err := access.SubjectUUID(input.Subject)
		if err != nil {
			return f, err
		}
		m, err := s.AddMember(Actor(f.AdminSubject), tenant, identityadmin.AddMemberInput{AccountID: id, RoleIDs: []string{}, Reason: "explicit fixture membership"})
		if err != nil {
			return f, err
		}
		selected := false
		for _, subject := range dataSubjects {
			selected = selected || subject == input.Subject
		}
		if selected {
			r, err := SetPermissions(ctx, db, catalog, tenant, input.Subject, CRUD(catalog, input.RoleRead, input.RoleWrite))
			if err != nil {
				return f, err
			}
			if f.DataRole == "" {
				f.DataRole = r.ID
			}
		}
		if !input.Enabled {
			if err := db.Where("id=?", m.ID).Take(&m).Error; err != nil {
				return f, err
			}
			if _, err := s.SetMember(Actor(f.AdminSubject), tenant, m.ID, identityadmin.MemberStateInput{Enabled: false, Version: m.Version, AssignmentVersion: m.AssignmentVersion, Reason: "paused fixture membership"}, false); err != nil {
				return f, err
			}
		}
	}
	return f, nil
}
func tenantOwner(db *gorm.DB, tenant string) (string, error) {
	var id string
	err := db.Raw(`SELECT m.account_id FROM starter_tenant_members m JOIN starter_tenant_assignments x ON x.member_id=m.id AND x.tenant_id=m.tenant_id JOIN starter_roles r ON r.id=x.role_id AND r.builtin_key='tenant_owner' WHERE m.tenant_id=? ORDER BY m.id LIMIT 1`, tenant).Scan(&id).Error
	if err == nil && id == "" {
		err = fmt.Errorf("fixture owner missing")
	}
	return "gva:" + id, err
}
func SetPermissions(ctx context.Context, db *gorm.DB, catalog access.Catalog, tenant, subject string, permissions map[string]string) (identitystore.Role, error) {
	s := identityadmin.New(db, catalog, "local", true)
	owner, err := tenantOwner(db, tenant)
	if err != nil {
		return identitystore.Role{}, err
	}
	r, err := s.SaveRole(Actor(owner), tenant, "", identityadmin.RoleInput{Name: "Fixture role " + uuid.NewString(), Enabled: true, Permissions: permissions, Reason: "explicit per-key fixture role"}, false)
	if err != nil {
		return identitystore.Role{}, err
	}
	id, err := access.SubjectUUID(subject)
	if err != nil {
		return identitystore.Role{}, err
	}
	var m identitystore.Member
	if err = db.Where("tenant_id=? AND account_id=?", tenant, id).Take(&m).Error; err != nil {
		return identitystore.Role{}, err
	}
	_, err = s.SetAssignments(Actor(owner), tenant, m.ID, identityadmin.AssignmentsInput{RoleIDs: []string{r.After.ID}, MemberVersion: m.Version, AssignmentVersion: m.AssignmentVersion, Reason: "replace fixture assignments"})
	return r.After, err
}
func BindRole(ctx context.Context, db *gorm.DB, catalog access.Catalog, tenant, subject, role string, enabled bool) error {
	s := identityadmin.New(db, catalog, "local", true)
	id, err := access.SubjectUUID(subject)
	if err != nil {
		return err
	}
	if tenant == "" {
		var platform string
		if err = db.Table("starter_platform_assignments").Select("account_id").Where("account_id<>?", id).Order("account_id").Limit(1).Scan(&platform).Error; err != nil {
			return err
		}
		v, err := s.PlatformAssignments(Actor("gva:"+platform), id)
		if err != nil {
			return err
		}
		ids := []string{}
		if enabled {
			ids = []string{role}
		}
		_, err = s.SetPlatformAssignments(Actor("gva:"+platform), id, identityadmin.PlatformSetInput{RoleIDs: ids, AssignmentVersion: v.AssignmentVersion, Reason: "fixture platform assignment"})
		return err
	}
	owner, err := tenantOwner(db, tenant)
	if err != nil {
		return err
	}
	var m identitystore.Member
	if err = db.Where("tenant_id=? AND account_id=?", tenant, id).Take(&m).Error; err != nil {
		return err
	}
	v, err := s.MemberAssignments(Actor(owner), tenant, m.ID)
	if err != nil {
		return err
	}
	ids := []string{}
	found := false
	for _, rid := range v.RoleIDs {
		if rid == role {
			found = true
			if !enabled {
				continue
			}
		}
		ids = append(ids, rid)
	}
	if enabled && !found {
		ids = append(ids, role)
	}
	_, err = s.SetAssignments(Actor(owner), tenant, m.ID, identityadmin.AssignmentsInput{RoleIDs: ids, MemberVersion: m.Version, AssignmentVersion: m.AssignmentVersion, Reason: "fixture assignment"})
	return err
}

// Token supplies a high-entropy session to a disposable account. The production
// adapter still verifies the opaque hash, session expiry and live account in DB.
func Token(ctx context.Context, db *gorm.DB, subject string) (string, error) {
	id, err := access.SubjectUUID(subject)
	if err != nil {
		return "", err
	}
	raw, err := passwordauth.Random()
	if err != nil {
		return "", err
	}
	now := identitystore.Now()
	return raw, db.WithContext(ctx).Create(&identitystore.Session{TokenHash: passwordauth.Hash(raw), AccountID: id, Kind: "local", ExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(time.Hour), Version: 1, CreatedAt: now}).Error
}
func FailAuditWrites(db *gorm.DB) error {
	return db.Callback().Create().Before("gorm:create").Register("fixture:audit-failure", func(tx *gorm.DB) {
		if tx.Statement.Table == "starter_audit_events" {
			tx.AddError(fmt.Errorf("fixture audit storage unavailable"))
		}
	})
}

func SetCRUD(ctx context.Context, db *gorm.DB, catalog access.Catalog, tenant, subject, read, write string) error {
	_, e := SetPermissions(ctx, db, catalog, tenant, subject, CRUD(catalog, read, write))
	return e
}
