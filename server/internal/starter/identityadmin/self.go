package identityadmin

import (
	"context"
	"encoding/json"
	"regexp"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
)

type SelfView struct {
	AuthenticationMode      string                           `json:"authenticationMode"`
	AllowLocalPasswordLogin bool                             `json:"allowLocalPasswordLogin"`
	Account                 identitystore.Account            `json:"account"`
	Username                *string                          `json:"username"`
	Authentication          string                           `json:"authentication"`
	Identities              []identitystore.ExternalIdentity `json:"identities"`
	ExternalSession         *ExternalSessionView             `json:"externalSession,omitempty"`
	TenantRoles             []Membership                     `json:"tenantRoles"`
	PlatformRoles           []string                         `json:"platformRoles"`
}

// Membership is one tenant the account belongs to. RoleNames are filled only for
// the account itself; platform readers get the owner flag and a custom-role count,
// never tenant-defined role names.
type Membership struct {
	TenantID          string   `json:"tenantId"`
	DisplayName       string   `json:"displayName"`
	TenantEnabled     bool     `json:"tenantEnabled"`
	MemberEnabled     bool     `json:"memberEnabled"`
	Owner             bool     `json:"owner"`
	PlatformAppointed bool     `json:"platformAppointed"`
	CustomRoles       int      `json:"customRoles"`
	RoleNames         []string `gorm:"-" json:"roleNames,omitempty"`
}

func (s *Service) tenantRoles(ctx context.Context, account string, names bool) ([]Membership, error) {
	out := []Membership{}
	if err := s.db.WithContext(ctx).Raw(`SELECT t.id AS tenant_id,t.display_name,t.enabled AS tenant_enabled,m.enabled AS member_enabled,m.platform_appointed_by IS NOT NULL AS platform_appointed,
 EXISTS(SELECT 1 FROM starter_tenant_assignments x JOIN starter_roles r ON r.id=x.role_id AND r.builtin_key='tenant_owner' WHERE x.member_id=m.id) AS owner,
 (SELECT COUNT(*) FROM starter_tenant_assignments x JOIN starter_roles r ON r.id=x.role_id AND r.builtin_key IS NULL WHERE x.member_id=m.id) AS custom_roles
 FROM starter_tenant_members m JOIN starter_tenants t ON t.id=m.tenant_id WHERE m.account_id=? ORDER BY t.display_name,t.id`, account).Scan(&out).Error; err != nil {
		return nil, err
	}
	if names && len(out) > 0 {
		var roles []struct{ TenantID, Name string }
		if err := s.db.WithContext(ctx).Raw(`SELECT x.tenant_id,r.name
 FROM starter_tenant_members m
 JOIN starter_tenant_assignments x ON x.member_id=m.id AND x.tenant_id=m.tenant_id
 JOIN starter_roles r ON r.id=x.role_id AND r.tenant_id=x.tenant_id
 WHERE m.account_id=? ORDER BY x.tenant_id, r.builtin_key IS NULL, r.canonical_name`, account).Scan(&roles).Error; err != nil {
			return nil, err
		}
		byTenant := map[string][]string{}
		for _, r := range roles {
			byTenant[r.TenantID] = append(byTenant[r.TenantID], r.Name)
		}
		for i := range out {
			out[i].RoleNames = append([]string{}, byTenant[out[i].TenantID]...)
		}
	}
	return out, nil
}

// AccountTenants is the platform view of one account's tenants.
func (s *Service) AccountTenants(ctx context.Context, id string) ([]Membership, error) {
	if !isUUID(id) {
		return []Membership{}, access.ErrInvalid
	}
	if _, err := s.require(ctx, s.db, "", "platform.accounts.read", "platform.tenants.read"); err != nil {
		return []Membership{}, err
	}
	return s.tenantRoles(ctx, id, false)
}

// Presentation only: never return token material, hashes or encrypted tokens.
type ExternalSessionView struct {
	CheckMode              string    `json:"checkMode"`
	RenewalAvailable       bool      `json:"renewalAvailable"`
	UnifiedLogoutAvailable bool      `json:"unifiedLogoutAvailable"`
	ExpiresAt              time.Time `json:"expiresAt"`
}

func (s *Service) Self(ctx context.Context) (SelfView, error) {
	var out SelfView
	id, e := accountID(ctx)
	if e != nil {
		return out, e
	}
	var a identitystore.Account
	if e := s.db.WithContext(ctx).Table("starter_accounts a").Select("a.*,"+emailUnverifiedSQL+" AS email_unverified").Where("a.id=? AND a.enabled=TRUE AND a.deleted_at IS NULL", id).Take(&a).Error; e != nil {
		return out, identitystore.LiveLookupError(e, identitystore.ErrUnavailable)
	}
	out.Account = a
	out.AuthenticationMode = "local"
	if s.externalLogin {
		out.AuthenticationMode = "mixed"
	}
	if !s.localProvision {
		out.AuthenticationMode = "oidc"
	}
	out.AllowLocalPasswordLogin = s.localLogin
	out.Authentication = identity.Authentication(ctx).Kind
	if out.Authentication == "oidc" {
		var row identitystore.Session
		if e := s.db.WithContext(ctx).Select("oidc_check_mode, refresh_cipher, provider_id, expires_at").Where("token_hash=? AND account_id=? AND kind='oidc'", identity.Authentication(ctx).SessionHash, id).Take(&row).Error; e != nil {
			return out, identitystore.LiveLookupError(e, identitystore.ErrUnavailable)
		}
		if row.OIDCCheckMode != nil {
			unified := false
			if row.ProviderID != nil {
				var provider identitystore.Provider
				if e := s.db.WithContext(ctx).Select("discovery_json").Where("id=? AND enabled=TRUE", *row.ProviderID).Take(&provider).Error; e != nil {
					return out, identitystore.LiveLookupError(e, identitystore.ErrUnavailable)
				}
				var discovery struct {
					EndSessionEndpoint string `json:"end_session_endpoint"`
				}
				if json.Unmarshal([]byte(provider.DiscoveryJSON), &discovery) == nil && discovery.EndSessionEndpoint != "" {
					unified = true
				}
			}
			out.ExternalSession = &ExternalSessionView{CheckMode: *row.OIDCCheckMode, RenewalAvailable: row.RefreshCipher != nil && *row.RefreshCipher != "", UnifiedLogoutAvailable: unified, ExpiresAt: row.ExpiresAt}
		}
	}
	var credentials []identitystore.PasswordCredential
	if e := s.db.WithContext(ctx).Where("account_id=?", id).Find(&credentials).Error; e != nil {
		return out, e
	}
	if len(credentials) == 1 {
		out.Username = credentials[0].Username
	}
	out.Identities, e = s.Identities(ctx, id, true)
	if e != nil {
		return out, e
	}
	if out.TenantRoles, e = s.tenantRoles(ctx, id, true); e != nil {
		return out, e
	}
	out.PlatformRoles = []string{}
	e = s.db.WithContext(ctx).Raw(`SELECT r.name FROM starter_platform_assignments x JOIN starter_roles r ON r.id=x.role_id WHERE x.account_id=? ORDER BY r.name`, id).Scan(&out.PlatformRoles).Error
	return out, e
}
func (s *Service) PlatformRoles(ctx context.Context) ([]identitystore.Role, error) {
	out := []identitystore.Role{}
	if _, e := s.require(ctx, s.db, "", "platform.assignments.read"); e != nil {
		return out, e
	}
	return s.listRoles(ctx, "", nil)
}

type AuditView struct {
	ID         string    `json:"id"`
	TenantID   *string   `json:"tenantId"`
	Actor      string    `json:"actor"`
	AuthMethod string    `json:"authMethod"`
	Action     string    `json:"action"`
	ResourceID string    `json:"resourceId"`
	Source     string    `json:"source"`
	Reason     string    `json:"reason"`
	BeforeJSON string    `json:"before"`
	AfterJSON  string    `json:"after"`
	RequestID  string    `json:"requestId"`
	TraceID    string    `json:"traceId"`
	SpanID     string    `json:"spanId"`
	CreatedAt  time.Time `json:"createdAt"`
	// Presentation-only labels, filled per the caller's directory visibility.
	ActorAccountID string `json:"actorAccountId,omitempty" gorm:"-"`
	ActorLabel     *Label `json:"actorLabel,omitempty" gorm:"-"`
	ResourceLabel  *Label `json:"resourceLabel,omitempty" gorm:"-"`
}

var auditActionPattern = regexp.MustCompile(`^[a-z][a-zA-Z_.]{0,99}$`)

func (s *Service) AuditEvents(ctx context.Context, tenant string, f AuditFilter, limit, offset int) ([]AuditView, error) {
	out := []AuditView{}
	if !validPage(limit, offset) || !text(f.Resource, 0, 200) || tenant != "" && !access.ValidTenant(tenant) || f.Actor != "" && !isUUID(f.Actor) || f.Action != "" && !auditActionPattern.MatchString(f.Action) || f.From != nil && f.To != nil && !f.From.Before(*f.To) {
		return out, access.ErrInvalid
	}
	key := "audit.read"
	if tenant == "" {
		key = "platform.audit.read"
	}
	effective, e := s.require(ctx, s.db, tenant, key)
	if e != nil {
		return out, e
	}
	q := s.db.WithContext(ctx).Table("starter_identity_audit_events").Where("tenant_id IS NULL OR source = ?", "platform")
	if tenant != "" {
		events := s.db.WithContext(ctx).Raw(`SELECT id,tenant_id,actor,auth_method,action,resource_id,source,reason,before_json,after_json,request_id,trace_id,span_id,created_at FROM starter_identity_audit_events WHERE tenant_id=?
        UNION ALL SELECT id,tenant_id,actor,'' AS auth_method,action,resource_id,'business' AS source,'' AS reason,'' AS before_json,'' AS after_json,request_id,trace_id,span_id,created_at FROM starter_audit_events WHERE tenant_id=?`, tenant, tenant)
		q = s.db.WithContext(ctx).Table("(?) AS events", events)
	}
	if e := auditWhere(q, f).Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Scan(&out).Error; e != nil {
		return out, e
	}
	return out, s.labelAudit(ctx, tenant, effective, out)
}
