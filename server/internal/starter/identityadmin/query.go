package identityadmin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"gorm.io/gorm"
)

func validPage(limit, offset int) bool {
	return limit >= 1 && limit <= 100 && offset >= 0 && offset <= 100000
}
func searchLiteral(q string) string {
	return "%" + strings.NewReplacer("!", "!!", "%", "!%", "_", "!_").Replace(strings.ToLower(q)) + "%"
}

// Match ProjectProfile's deterministic latest bound snapshot. Local, administrator-
// supplied email remains searchable; an external email needs affirmative proof.
const emailUnverifiedSQL = `(a.profile_seen_at IS NOT NULL AND NOT COALESCE((SELECT i.external_email_verified FROM starter_external_identities i WHERE i.account_id=a.id AND i.link_state='bound' AND i.profile_seen_at IS NOT NULL ORDER BY i.profile_seen_at DESC,i.id DESC LIMIT 1),FALSE))`

func searchQuery(db *gorm.DB, q string) *gorm.DB {
	if q == "" {
		return db
	}
	pattern := searchLiteral(q)
	return db.Where("(LOWER(a.display_name) LIKE ? ESCAPE '!' OR (NOT "+emailUnverifiedSQL+" AND LOWER(a.email) LIKE ? ESCAPE '!'))", pattern, pattern)
}

type SearchAccount struct {
	EmailUnverified bool    `json:"emailUnverified"`
	AccountID       string  `json:"accountId"`
	DisplayName     *string `json:"displayName"`
	Email           *string `json:"email"`
	InTenant        bool    `json:"inTenant"`
}

// SearchAccounts deliberately exposes the global directory but never other tenant
// memberships, global state, login credentials or provider identity identifiers.
func (s *Service) SearchAccounts(ctx context.Context, tenant, q string, limit, offset int) ([]SearchAccount, error) {
	out := []SearchAccount{}
	if !access.ValidTenant(tenant) || !validPage(limit, offset) {
		return out, access.ErrInvalid
	}
	if !text(q, 2, 100) {
		return out, access.Because("search_length", access.ErrInvalid)
	}
	if _, err := s.require(ctx, s.db, tenant, "accounts.search", "members.read", "members.manage"); err != nil {
		return out, err
	}
	db := s.db.WithContext(ctx).Table("starter_accounts a").Select("a.id AS account_id,a.display_name,a.email,"+emailUnverifiedSQL+" AS email_unverified,EXISTS(SELECT 1 FROM starter_tenant_members m WHERE m.account_id=a.id AND m.tenant_id=?) AS in_tenant", tenant).Where("a.deleted_at IS NULL")
	err := searchQuery(db, q).Order("a.id").Limit(limit).Offset(offset).Scan(&out).Error
	return out, err
}

type AccountView struct {
	identitystore.Account
	// Username is the local credential name; only platform account readers see it.
	Username         *string `json:"username"`
	HasLocalPassword bool    `json:"hasLocalPassword"`
	Bare             bool    `json:"bare"`
}

const localUsernameSQL = `(SELECT c.username FROM starter_password_credentials c WHERE c.account_id=a.id AND c.username IS NOT NULL)`

func (s *Service) Accounts(ctx context.Context, q string, limit, offset int) ([]AccountView, error) {
	out := []AccountView{}
	if !validPage(limit, offset) {
		return out, access.ErrInvalid
	}
	if q != "" && !text(q, 2, 100) {
		return out, access.Because("search_length", access.ErrInvalid)
	}
	if _, err := s.require(ctx, s.db, "", "platform.accounts.read"); err != nil {
		return out, err
	}
	db := s.db.WithContext(ctx).Table("starter_accounts a").Select(`a.*,` + emailUnverifiedSQL + ` AS email_unverified,` + localUsernameSQL + ` AS username,EXISTS(SELECT 1 FROM starter_password_credentials c WHERE c.account_id=a.id AND c.username IS NOT NULL) AS has_local_password,
 NOT EXISTS(SELECT 1 FROM starter_tenant_members m WHERE m.account_id=a.id) AND NOT EXISTS(SELECT 1 FROM starter_platform_assignments x WHERE x.account_id=a.id) AS bare`)
	if q != "" {
		// Platform account readers administer local credentials, so the platform
		// directory (only) also matches the local username. Tenant search does not.
		pattern := searchLiteral(q)
		db = db.Where("(LOWER(a.display_name) LIKE ? ESCAPE '!' OR (NOT "+emailUnverifiedSQL+" AND LOWER(a.email) LIKE ? ESCAPE '!') OR LOWER("+localUsernameSQL+") LIKE ? ESCAPE '!')", pattern, pattern, pattern)
	}
	err := db.Order("a.id").Limit(limit).Offset(offset).Scan(&out).Error
	return out, err
}
func (s *Service) Account(ctx context.Context, id string) (AccountView, error) {
	var out AccountView
	if !isUUID(id) {
		return out, access.ErrInvalid
	}
	if _, err := s.require(ctx, s.db, "", "platform.accounts.read"); err != nil {
		return out, err
	}
	if err := s.db.WithContext(ctx).Table("starter_accounts a").Select("a.*,"+emailUnverifiedSQL+" AS email_unverified").Where("a.id=?", id).Take(&out.Account).Error; err != nil {
		return out, access.ErrNotFound
	}
	if err := s.db.WithContext(ctx).Raw("SELECT username FROM starter_password_credentials WHERE account_id=? AND username IS NOT NULL", id).Scan(&out.Username).Error; err != nil {
		return out, err
	}
	var n int64
	if err := s.db.Model(&identitystore.PasswordCredential{}).Where("account_id=? AND username IS NOT NULL", id).Count(&n).Error; err != nil {
		return out, err
	}
	out.HasLocalPassword = n > 0
	if err := s.db.Raw("SELECT (SELECT COUNT(*) FROM starter_tenant_members WHERE account_id=?) + (SELECT COUNT(*) FROM starter_platform_assignments WHERE account_id=?)", id, id).Scan(&n).Error; err != nil {
		return out, err
	}
	out.Bare = n == 0
	return out, nil
}

type TenantView struct {
	identitystore.Tenant
	MemberCount int64 `json:"memberCount"`
}

func (s *Service) Tenants(ctx context.Context, limit, offset int) ([]TenantView, error) {
	out := []TenantView{}
	if !validPage(limit, offset) {
		return out, access.ErrInvalid
	}
	if _, err := s.require(ctx, s.db, "", "platform.tenants.read"); err != nil {
		return out, err
	}
	err := s.db.WithContext(ctx).Raw("SELECT t.*, (SELECT COUNT(*) FROM starter_tenant_members m WHERE m.tenant_id=t.id) AS member_count FROM starter_tenants t ORDER BY t.display_name,t.id LIMIT ? OFFSET ?", limit, offset).Scan(&out).Error
	return out, err
}
func (s *Service) Tenant(ctx context.Context, id string, platform bool) (identitystore.Tenant, error) {
	var out identitystore.Tenant
	if !access.ValidTenant(id) {
		return out, access.ErrInvalid
	}
	tenant := id
	key := "tenant.read"
	if platform {
		tenant = ""
		key = "platform.tenants.read"
	}
	if _, err := s.require(ctx, s.db, tenant, key); err != nil {
		return out, err
	}
	err := s.db.WithContext(ctx).Where("id=?", id).Take(&out).Error
	if err == gorm.ErrRecordNotFound {
		err = access.ErrNotFound
	}
	return out, err
}

type MemberView struct {
	EmailUnverified bool `json:"emailUnverified"`
	identitystore.Member
	DisplayName    *string  `json:"displayName"`
	Email          *string  `json:"email"`
	RoleIDs        []string `json:"roleIds" gorm:"-"`
	CanChangeState bool     `json:"canChangeState" gorm:"-"`
	// Presentation of the platform assigner, under the tenant directory disclosure rules.
	PlatformAppointedByLabel *Label `json:"platformAppointedByLabel,omitempty" gorm:"-"`
}

func (s *Service) Members(ctx context.Context, tenant string, limit, offset int) ([]MemberView, error) {
	out := []MemberView{}
	if !access.ValidTenant(tenant) || !validPage(limit, offset) {
		return out, access.ErrInvalid
	}
	effective, err := s.require(ctx, s.db, tenant, "members.read")
	if err != nil {
		return out, err
	}
	err = s.db.WithContext(ctx).Table("starter_tenant_members m").Select("m.*,a.display_name,a.email,"+emailUnverifiedSQL+" AS email_unverified").Joins("JOIN starter_accounts a ON a.id=m.account_id").Where("m.tenant_id=?", tenant).Order("m.id").Limit(limit).Offset(offset).Scan(&out).Error
	if err != nil {
		return out, err
	}
	// Role IDs are local authorization data; members.read alone must not expose
	// allocation details. The assignments endpoint independently checks all keys.
	assigners := []string{}
	for _, m := range out {
		if m.PlatformAppointedBy != nil {
			assigners = append(assigners, *m.PlatformAppointedBy)
		}
	}
	labels, _, err := s.people(ctx, tenant, effective, assigners, nil)
	if err != nil {
		return nil, err
	}
	for i := range out {
		if by := out[i].PlatformAppointedBy; by != nil {
			if l, ok := labels[*by]; ok {
				out[i].PlatformAppointedByLabel = &l
			}
		}
	}
	if err := s.memberGrants(ctx, tenant, effective, out); err != nil {
		return nil, err
	}
	return out, nil
}

// Load only this page's assignments and each distinct matrix once. Access to
// change a member's state does not grant access to see their assignments.
// Mutations still recheck the complete roles under the governance lock.
func (s *Service) memberGrants(ctx context.Context, tenant string, effective map[string]string, page []MemberView) error {
	disclose := effective["members.read"] != "" && effective["roles.read"] != "" && effective["assignments.read"] != ""
	manage := effective["members.manage"] != ""
	ids := make([]string, len(page))
	for i := range page {
		ids[i] = page[i].ID
		page[i].RoleIDs = []string{}
	}
	if len(page) == 0 || !disclose && !manage {
		return nil
	}
	db := s.db.WithContext(ctx)
	var links []identitystore.TenantAssignment
	if err := db.Select("member_id, role_id").Where("tenant_id=? AND member_id IN ?", tenant, ids).Order("role_id").Find(&links).Error; err != nil {
		return err
	}
	byMember := map[string][]string{}
	roleIDs := []string{}
	for _, link := range links {
		byMember[link.MemberID] = append(byMember[link.MemberID], link.RoleID)
		if len(roleIDs) == 0 || roleIDs[len(roleIDs)-1] != link.RoleID {
			roleIDs = append(roleIDs, link.RoleID)
		}
	}
	bounded := map[string]bool{}
	if manage && len(roleIDs) > 0 {
		roles, err := s.listRoles(ctx, tenant, roleIDs)
		if err != nil {
			return err
		}
		for _, r := range roles {
			err := s.bounded(r.Permissions, effective, tenant)
			if err != nil && !errors.Is(err, access.ErrForbidden) {
				return err
			}
			bounded[r.ID] = err == nil
		}
	}
	actor, err := accountID(ctx)
	if err != nil {
		return err
	}
	for i := range page {
		m := &page[i]
		m.CanChangeState = manage && m.AccountID != actor
		for _, id := range byMember[m.ID] {
			if disclose {
				m.RoleIDs = append(m.RoleIDs, id)
			}
			m.CanChangeState = m.CanChangeState && bounded[id]
		}
	}
	return nil
}

func (s *Service) Roles(ctx context.Context, tenant string) ([]identitystore.Role, error) {
	out := []identitystore.Role{}
	if !access.ValidTenant(tenant) {
		return out, access.ErrInvalid
	}
	if _, err := s.require(ctx, s.db, tenant, "roles.read"); err != nil {
		return out, err
	}
	return s.listRoles(ctx, tenant, nil)
}

// Read versions and their entire matrices together, including paused roles
// and roles with no grants. A member manager may use the restricted projection only for internal range checks.
func (s *Service) listRoles(ctx context.Context, tenant string, ids []string) ([]identitystore.Role, error) {
	actor, err := accountID(ctx)
	if err != nil {
		return nil, err
	}
	var rows []struct {
		identitystore.Role
		Assigned      bool
		PermissionKey *string
		DataRange     string
	}
	q := s.db.WithContext(ctx).Table("starter_roles r").
		Joins("LEFT JOIN starter_role_permissions p ON p.role_id=r.id AND p.role_kind=r.kind")
	switch {
	case tenant == "":
		q = q.Select("r.*, p.permission_key, p.data_range").Where("r.kind='platform'").Order("r.id")
	case ids != nil:
		q = q.Select("r.id, p.permission_key, p.data_range").Where("r.kind='tenant' AND r.tenant_id=? AND r.id IN ?", tenant, ids).Order("r.id")
	default:
		q = q.Select("r.*, p.permission_key, p.data_range, x.role_id IS NOT NULL AS assigned").
			Joins("LEFT JOIN starter_tenant_members m ON m.tenant_id=r.tenant_id AND m.account_id=?", actor).
			Joins("LEFT JOIN starter_tenant_assignments x ON x.tenant_id=r.tenant_id AND x.member_id=m.id AND x.role_id=r.id").
			Where("r.kind='tenant' AND r.tenant_id=?", tenant).Order("r.canonical_name, r.id")
	}
	if err := q.Scan(&rows).Error; err != nil {
		return nil, err
	}
	out := []identitystore.Role{}
	for _, row := range rows {
		if len(out) == 0 || out[len(out)-1].ID != row.ID {
			role := row.Role
			role.HeldByMe = row.Assigned
			role.Permissions = map[string]string{}
			out = append(out, role)
		}
		if row.PermissionKey != nil {
			out[len(out)-1].Permissions[*row.PermissionKey] = row.DataRange
		}
	}
	return out, nil
}

func (s *Service) Identities(ctx context.Context, id string, self bool) ([]identitystore.ExternalIdentity, error) {
	out := []identitystore.ExternalIdentity{}
	if !isUUID(id) {
		return out, access.ErrInvalid
	}
	if self {
		actor, err := accountID(ctx)
		if err != nil {
			return out, err
		}
		if actor != id {
			return out, access.ErrForbidden
		}
	} else {
		if _, err := s.require(ctx, s.db, "", "platform.accounts.read"); err != nil {
			return out, err
		}
	}
	err := s.db.WithContext(ctx).Where("account_id=? AND link_state='bound'", id).Order("issuer,id").Find(&out).Error
	return out, err
}

// This view contains presentation + effective permissions only. No credentials,
// external tokens, profiles, Manager grants or obsolete membership ceilings.
type Space struct {
	Kind        string                       `json:"kind"`
	TenantID    string                       `json:"tenantId,omitempty"`
	DisplayName string                       `json:"displayName"`
	Permissions map[string]string            `json:"permissions"`
	Actions     map[string]map[string]string `json:"actions"`
}
type Capabilities struct {
	EnabledModules []string `json:"enabledModules"`
	Format         string   `json:"format"`
	Spaces         []Space  `json:"spaces"`
	Fingerprint    string   `json:"fingerprint"`
}

func (s *Service) Capabilities(ctx context.Context) (Capabilities, error) {
	out := Capabilities{Format: "starter-capabilities/v4", Spaces: []Space{}}
	actor, err := accountID(ctx)
	if err != nil {
		return out, err
	}
	platform, err := s.effective(ctx, s.db, "")
	if err != nil {
		return out, err
	}
	if len(platform) != 0 {
		out.Spaces = append(out.Spaces, Space{Kind: "platform", DisplayName: "平台", Permissions: platform})
	}
	// Presentation only. A membership without active assignments is still a
	// space. Actual action decisions continue to use the single-scope Snapshot.
	var rows []struct{ TenantID, DisplayName, PermissionKey, DataRange string }
	if err := s.db.WithContext(ctx).Raw(`SELECT t.id AS tenant_id,t.display_name,p.permission_key,p.data_range
 FROM starter_tenant_members m
 JOIN starter_accounts a ON a.id=m.account_id AND a.enabled=TRUE AND a.deleted_at IS NULL
 JOIN starter_tenants t ON t.id=m.tenant_id AND t.enabled=TRUE
 LEFT JOIN starter_tenant_assignments x ON x.tenant_id=t.id AND x.member_id=m.id
 LEFT JOIN starter_roles r ON r.id=x.role_id AND r.tenant_id=t.id AND r.kind='tenant' AND r.enabled=TRUE
 LEFT JOIN starter_role_permissions p ON p.role_id=r.id AND p.role_kind=r.kind
 WHERE m.account_id=? AND m.enabled=TRUE ORDER BY t.id`, actor).Scan(&rows).Error; err != nil {
		return out, access.ErrUnavailable
	}
	for _, row := range rows {
		if len(out.Spaces) == 0 || out.Spaces[len(out.Spaces)-1].TenantID != row.TenantID {
			out.Spaces = append(out.Spaces, Space{Kind: "tenant", TenantID: row.TenantID, DisplayName: row.DisplayName, Permissions: map[string]string{}})
		}
		if !strings.HasPrefix(row.PermissionKey, "platform.") {
			s.includeRange(out.Spaces[len(out.Spaces)-1].Permissions, row.PermissionKey, row.DataRange)
		}
	}
	for i := range out.Spaces {
		space := &out.Spaces[i]
		space.Actions = map[string]map[string]string{}
		for _, m := range s.catalog.Modules {
			actions := map[string]string{}
			for _, a := range m.Actions {
				rank := 2
				for _, k := range a.Required {
					if r := access.Rank(space.Permissions[k]); r < rank {
						rank = r
					}
				}
				if rank > 0 {
					scope := space.Kind
					if rank == 1 {
						scope = "own"
					}
					actions[a.Name] = scope
				}
			}
			if len(actions) > 0 {
				space.Actions[m.ID] = actions
			}
		}
	}
	raw, _ := json.Marshal(out.Spaces)
	h := sha256.Sum256(raw)
	out.Fingerprint = hex.EncodeToString(h[:])
	return out, nil
}

func validQuery(q string) bool { return utf8.ValidString(q) && text(q, 2, 100) }
