package migrate

import (
	"fmt"
	"gorm.io/gorm"
	"strings"
)

// checkCatalog is an independent, read-only shape check, not a checksum proving
// itself. Constraint semantics are additionally exercised by real catalog tests.
func checkCatalog(db *gorm.DB) error {
	required := map[string][]string{
		"starter_identity_settings":     {"singleton", "initialized_at", "version"},
		"starter_platform_modules":      {"module", "enabled", "version", "updated_at", "domain_suffix", "domain_check", "checked_at", "checked_origin", "management_only"},
		"starter_accounts":              {"id", "display_name", "email", "enabled", "deleted_at", "version", "platform_assignment_version"},
		"starter_password_credentials":  {"account_id", "username", "password_hash", "must_change", "temporary_expires_at", "version"},
		"starter_tenants":               {"id", "display_name", "enabled", "version"},
		"starter_tenant_members":        {"id", "tenant_id", "account_id", "enabled", "version", "assignment_version", "platform_appointed_by"},
		"starter_roles":                 {"id", "kind", "tenant_id", "builtin_key", "enabled", "version"},
		"starter_role_permissions":      {"role_id", "role_kind", "permission_key", "data_range"},
		"starter_platform_assignments":  {"account_id", "role_id", "role_kind", "source"},
		"starter_tenant_assignments":    {"tenant_id", "member_id", "role_id", "source"},
		"starter_oidc_providers":        {"id", "issuer", "enabled", "auth_revision", "client_secret_cipher", "session_check_mode", "renewal_status", "renewal_observed_at"},
		"starter_oidc_provider_checks":  {"id", "actor_account_id", "candidate_cipher", "expires_at"},
		"starter_external_identities":   {"id", "account_id", "provider_id", "issuer", "external_subject", "link_state", "version"},
		"starter_sessions":              {"token_hash", "account_id", "kind", "auth_profile", "provider_id", "refresh_cipher", "expires_at", "absolute_expires_at", "version"},
		"starter_oidc_flows":            {"state_hash", "auth_profile", "provider_id", "purpose", "initiator_session_hash", "expires_at"},
		"starter_oidc_logout_states":    {"state_hash", "auth_profile", "provider_id", "provider_auth_revision", "account_id", "session_hash", "created_at", "expires_at", "completed_at", "outcome", "audit_event_id"},
		"starter_identity_audit_events": {"id", "actor", "tenant_id", "action", "source", "before_json", "after_json"},
		"starter_projects":              {"id", "tenant_id", "owner_id", "title", "version"},
		"starter_workorders":            {"id", "tenant_id", "owner_id", "title", "version"},
		"starter_customers":             {"id", "tenant_id", "owner_id", "phone", "version", "deleted_at"},
		"starter_attachments":           {"id", "tenant_id", "owner_id", "name", "sha256", "version", "deleted_at"},
		"starter_attachment_blobs":      {"attachment_id", "data"},
		"starter_audit_events":          {"id", "actor", "tenant_id", "action", "resource_id", "request_id", "trace_id", "span_id"},
	}
	for table, columns := range required {
		found := map[string]bool{}
		if db.Dialector.Name() == "postgres" {
			var names []string
			if err := db.Raw("SELECT column_name FROM information_schema.columns WHERE table_schema=current_schema() AND table_name=?", table).Scan(&names).Error; err != nil {
				return err
			}
			for _, name := range names {
				found[name] = true
			}
		} else {
			var rows []struct{ Name string }
			if err := db.Raw("PRAGMA table_info('" + table + "')").Scan(&rows).Error; err != nil {
				return err
			}
			for _, r := range rows {
				found[r.Name] = true
			}
		}
		for _, column := range columns {
			if !found[column] {
				return fmt.Errorf("current schema drift: missing %s.%s", table, column)
			}
		}
	}
	indexes := map[string][]string{"starter_projects_tenant_owner": {"tenant_id", "owner_id", "id"}, "starter_customers_owner_name": {"tenant_id", "owner_id", "name", "id"}, "starter_customers_tenant_name": {"tenant_id", "name", "id"}, "starter_tenant_members_account": {"account_id", "enabled", "tenant_id"}, "starter_roles_tenant_name": {"tenant_id", "canonical_name"}}
	for name, columns := range indexes {
		var definition string
		if db.Dialector.Name() == "postgres" {
			if err := db.Raw("SELECT indexdef FROM pg_indexes WHERE schemaname=current_schema() AND indexname=?", name).Scan(&definition).Error; err != nil {
				return err
			}
		} else {
			if err := db.Raw("SELECT sql FROM sqlite_master WHERE type='index' AND name=?", name).Scan(&definition).Error; err != nil {
				return err
			}
		}
		normalized := strings.NewReplacer(" ", "", "\n", "", "\t", "", "\"", "").Replace(strings.ToLower(definition))
		if !strings.Contains(normalized, "("+strings.Join(columns, ",")+")") {
			return fmt.Errorf("current schema drift: missing/changed index %s", name)
		}
		if strings.HasPrefix(name, "starter_customers_") && !strings.Contains(normalized, "deleted_atisnull") {
			return fmt.Errorf("current schema drift: changed active customer query index %s", name)
		}
		if name == "starter_roles_tenant_name" {
			_, predicate, partial := strings.Cut(normalized, "where")
			// PostgreSQL deparses VARCHAR comparisons through text casts and
			// redundant parentheses; compare the complete predicate, not a
			// substring that could accept an added OR branch.
			predicate = strings.NewReplacer("::text", "", "::charactervarying", "", "(", "", ")", "", ";", "").Replace(predicate)
			if !strings.Contains(normalized, "uniqueindex") || !partial || predicate != "kind='tenant'" {
				return fmt.Errorf("current schema drift: changed role name uniqueness")
			}
		}
	}
	return nil
}
