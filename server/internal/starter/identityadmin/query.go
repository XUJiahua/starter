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
	RoleIDs        []string `json:"roleIds"`
	CanChangeState bool     `json:"canChangeState"`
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
	allowed := s.Require(ctx, s.db, tenant, "assignments.read", "members.read", "roles.read") == nil
	actor, _ := accountID(ctx)
	for i := range out {
		out[i].RoleIDs = []string{}
		if allowed || effective["members.manage"] != "" {
			ids, readErr := roleIDs(s.db, out[i].Member)
			if readErr != nil {
				return nil, readErr
			}
			if allowed {
				out[i].RoleIDs = ids
			}
			if effective["members.manage"] != "" && out[i].AccountID != actor {
				err = s.checkRoles(s.db, tenant, ids, effective, false)
				out[i].CanChangeState = err == nil
				if errors.Is(err, access.ErrForbidden) {
					err = nil
				}
			}
			if err != nil {
				return nil, err
			}
		}
	}
	return out, nil
}
func (s *Service) Roles(ctx context.Context, tenant string) ([]identitystore.Role, error) {
	out := []identitystore.Role{}
	if !access.ValidTenant(tenant) {
		return out, access.ErrInvalid
	}
	if _, err := s.require(ctx, s.db, tenant, "roles.read"); err != nil {
		return out, err
	}
	if err := s.db.WithContext(ctx).Where("kind='tenant' AND tenant_id=?", tenant).Order("canonical_name,id").Find(&out).Error; err != nil {
		return out, err
	}
	for i := range out {
		r, err := s.role(s.db, tenant, out[i].ID)
		if err != nil {
			return nil, err
		}
		actor, _ := accountID(ctx)
		var held int64
		if err := s.db.Raw(`SELECT COUNT(*) FROM starter_tenant_assignments x JOIN starter_tenant_members m ON m.id=x.member_id AND m.tenant_id=x.tenant_id WHERE x.tenant_id=? AND x.role_id=? AND m.account_id=?`, tenant, r.ID, actor).Scan(&held).Error; err != nil {
			return nil, err
		}
		r.HeldByMe = held > 0
		out[i] = r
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
	tenants := []identitystore.Tenant{}
	if err := s.db.WithContext(ctx).Raw("SELECT t.* FROM starter_tenants t JOIN starter_tenant_members m ON m.tenant_id=t.id AND m.enabled=TRUE WHERE m.account_id=? AND t.enabled=TRUE ORDER BY t.id", actor).Scan(&tenants).Error; err != nil {
		return out, err
	}
	candidates := append([]identitystore.Tenant{{DisplayName: "平台"}}, tenants...)
	for _, t := range candidates {
		e, err := s.effective(ctx, s.db, t.ID)
		if err != nil {
			return out, err
		}
		if t.ID == "" && len(e) == 0 {
			continue
		}
		kind := "tenant"
		if t.ID == "" {
			kind = "platform"
		}
		space := Space{Kind: kind, TenantID: t.ID, DisplayName: t.DisplayName, Permissions: e, Actions: map[string]map[string]string{}}
		for _, m := range s.catalog.Modules {
			actions := map[string]string{}
			for _, a := range m.Actions {
				rank := 2
				for _, k := range a.Required {
					if r := access.Rank(e[k]); r < rank {
						rank = r
					}
				}
				if rank > 0 {
					scope := kind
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
		out.Spaces = append(out.Spaces, space)
	}
	raw, _ := json.Marshal(out.Spaces)
	h := sha256.Sum256(raw)
	out.Fingerprint = hex.EncodeToString(h[:])
	return out, nil
}

func validQuery(q string) bool { return utf8.ValidString(q) && text(q, 2, 100) }
