package identityadmin

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"gorm.io/gorm"
)

// AuditFilter narrows an audit page. Actor is an account UUID; Action is an exact
// event code; From/To bound created_at (UTC, inclusive From, exclusive To).
type AuditFilter struct {
	Resource, Actor, Action string
	From, To                *time.Time
}

// Label is a presentation-only name for an audit actor or object. It is filled only
// with what the caller could already read elsewhere and never takes part in access.
type Label struct {
	Kind   string `json:"kind"`
	Name   string `json:"name,omitempty"`
	Detail string `json:"detail,omitempty"`
}

func resourceKind(action string) string {
	switch {
	case strings.HasPrefix(action, "account."), strings.HasPrefix(action, "session."), action == "identity.init", action == "platform.assignment.replace":
		return "account"
	case strings.HasPrefix(action, "member."), action == "assignment.replace", action == "tenant.member.platform.add", action == "tenant.owner.platform.assign":
		return "member"
	case strings.HasPrefix(action, "role."):
		return "role"
	case action == "tenant.create", action == "tenant.update":
		return "tenant"
	case strings.HasPrefix(action, "provider."):
		return "provider"
	case strings.HasPrefix(action, "identity."):
		return "identity"
	}
	return "record"
}

type personRow struct {
	ID, MemberID       string
	DisplayName, Email *string
	Username           *string
	EmailUnverified    bool
	InTenant           bool
}

// people resolves account labels under the same disclosure rules as the existing
// directories: platform account readers see the local username or email; a tenant
// sees its own members' names (email with members.read) and, only for holders of
// the global directory search, other accounts' names and verified email.
func (s *Service) people(ctx context.Context, tenant string, effective map[string]string, accounts, members []string) (map[string]Label, map[string]Label, error) {
	byAccount, byMember := map[string]Label{}, map[string]Label{}
	platform := tenant == ""
	if platform && effective["platform.accounts.read"] == "" {
		return byAccount, byMember, nil
	}
	directory := !platform && effective["accounts.search"] != "" && effective["members.read"] != "" && effective["members.manage"] != ""
	label := func(r personRow) (Label, bool) {
		if !platform && !r.InTenant && !directory {
			return Label{}, false
		}
		l := Label{Kind: "account"}
		if r.DisplayName != nil {
			l.Name = *r.DisplayName
		}
		email := ""
		if r.Email != nil && !r.EmailUnverified {
			email = *r.Email
		}
		switch {
		case platform && r.Username != nil:
			l.Detail = *r.Username
		case platform || !r.InTenant || effective["members.read"] != "":
			l.Detail = email
		}
		return l, true
	}
	query := func(where string, args ...any) ([]personRow, error) {
		rows := []personRow{}
		err := s.db.WithContext(ctx).Table("starter_accounts a").Select("a.id,a.display_name,a.email,"+emailUnverifiedSQL+" AS email_unverified,"+localUsernameSQL+" AS username,EXISTS(SELECT 1 FROM starter_tenant_members t WHERE t.account_id=a.id AND t.tenant_id=?) AS in_tenant", tenant).Where("a.deleted_at IS NULL").Where(where, args...).Scan(&rows).Error
		return rows, err
	}
	if len(accounts) > 0 {
		rows, err := query("a.id IN ?", accounts)
		if err != nil {
			return nil, nil, err
		}
		for _, r := range rows {
			if l, ok := label(r); ok {
				byAccount[r.ID] = l
			}
		}
	}
	if len(members) > 0 {
		links := []struct{ ID, AccountID string }{}
		q := s.db.WithContext(ctx).Table("starter_tenant_members").Select("id,account_id").Where("id IN ?", members)
		if !platform {
			q = q.Where("tenant_id=?", tenant)
		}
		if err := q.Scan(&links).Error; err != nil {
			return nil, nil, err
		}
		ids := []string{}
		for _, m := range links {
			ids = append(ids, m.AccountID)
		}
		if len(ids) > 0 {
			rows, err := query("a.id IN ?", ids)
			if err != nil {
				return nil, nil, err
			}
			found := map[string]personRow{}
			for _, r := range rows {
				found[r.ID] = r
			}
			for _, m := range links {
				if r, ok := found[m.AccountID]; ok {
					if l, ok := label(r); ok {
						l.Kind = "member"
						byMember[m.ID] = l
					}
				}
			}
		}
	}
	return byAccount, byMember, nil
}

func (s *Service) names(ctx context.Context, table, column, where string, ids []string, args ...any) (map[string]string, error) {
	out := map[string]string{}
	if len(ids) == 0 {
		return out, nil
	}
	rows := []struct{ ID, Name string }{}
	err := s.db.WithContext(ctx).Table(table).Select("id,"+column+" AS name").Where("id IN ?", ids).Where(where, args...).Scan(&rows).Error
	for _, r := range rows {
		out[r.ID] = r.Name
	}
	return out, err
}

// projectSnapshots narrows stored before/after evidence to what the caller may read.
// The database keeps the complete record. Tenant role definitions need roles.read;
// tenant-defined role names restored by a platform appointment are reduced to a count
// unless the caller reads roles in that tenant.
func projectSnapshots(tenant string, effective map[string]string, rows []AuditView) {
	readsRoles := tenant != "" && effective["roles.read"] != ""
	for i := range rows {
		r := &rows[i]
		if strings.HasPrefix(r.Action, "role.") && !readsRoles {
			r.BeforeJSON, r.AfterJSON = "", ""
			continue
		}
		if readsRoles || !strings.Contains(r.AfterJSON, `"restoredRoles"`) {
			continue
		}
		var after map[string]any
		if json.Unmarshal([]byte(r.AfterJSON), &after) != nil {
			r.AfterJSON = ""
			continue
		}
		if roles, ok := after["restoredRoles"].([]any); ok {
			delete(after, "restoredRoles")
			after["restoredRoleCount"] = len(roles)
		}
		raw, _ := json.Marshal(after)
		r.AfterJSON = string(raw)
	}
}

func (s *Service) labelAudit(ctx context.Context, tenant string, effective map[string]string, rows []AuditView) error {
	projectSnapshots(tenant, effective, rows)
	accounts, members, ids := []string{}, []string{}, map[string][]string{}
	for i := range rows {
		if id, err := access.SubjectUUID(rows[i].Actor); err == nil {
			rows[i].ActorAccountID = id
			accounts = append(accounts, id)
		}
		switch kind := resourceKind(rows[i].Action); kind {
		case "account":
			accounts = append(accounts, rows[i].ResourceID)
		case "member":
			members = append(members, rows[i].ResourceID)
		default:
			ids[kind] = append(ids[kind], rows[i].ResourceID)
		}
	}
	byAccount, byMember, err := s.people(ctx, tenant, effective, accounts, members)
	if err != nil {
		return err
	}
	tenants, roles, providers := map[string]string{}, map[string]string{}, map[string]string{}
	if tenant == "" {
		if effective["platform.tenants.read"] != "" {
			if tenants, err = s.names(ctx, "starter_tenants", "display_name", "1=1", ids["tenant"]); err != nil {
				return err
			}
		}
		if effective["platform.providers.read"] != "" {
			if providers, err = s.names(ctx, "starter_oidc_providers", "name", "1=1", ids["provider"]); err != nil {
				return err
			}
		}
	} else {
		if tenants, err = s.names(ctx, "starter_tenants", "display_name", "id=?", ids["tenant"], tenant); err != nil {
			return err
		}
		if effective["roles.read"] != "" {
			if roles, err = s.names(ctx, "starter_roles", "name", "kind='tenant' AND tenant_id=?", ids["role"], tenant); err != nil {
				return err
			}
		}
	}
	for i := range rows {
		r := &rows[i]
		switch {
		case r.Actor == "operator" || strings.HasPrefix(r.Actor, "operator:"):
			r.ActorLabel = &Label{Kind: "operator"}
		case r.ActorAccountID != "":
			if l, ok := byAccount[r.ActorAccountID]; ok {
				r.ActorLabel = &l
			}
		}
		kind := resourceKind(r.Action)
		var l Label
		ok := false
		switch kind {
		case "account":
			l, ok = byAccount[r.ResourceID]
		case "member":
			l, ok = byMember[r.ResourceID]
		case "tenant":
			l.Name, ok = tenants[r.ResourceID]
		case "role":
			l.Name, ok = roles[r.ResourceID]
		case "provider":
			l.Name, ok = providers[r.ResourceID]
		}
		l.Kind = kind
		if ok {
			r.ResourceLabel = &l
		} else {
			r.ResourceLabel = &Label{Kind: kind}
		}
	}
	return nil
}

func auditWhere(q *gorm.DB, f AuditFilter) *gorm.DB {
	if f.Resource != "" {
		q = q.Where("resource_id=?", f.Resource)
	}
	if f.Actor != "" {
		q = q.Where("actor=?", "gva:"+f.Actor)
	}
	if f.Action != "" {
		q = q.Where("action=?", f.Action)
	}
	if f.From != nil {
		q = q.Where("created_at>=?", f.From.UTC())
	}
	if f.To != nil {
		q = q.Where("created_at<?", f.To.UTC())
	}
	return q
}
