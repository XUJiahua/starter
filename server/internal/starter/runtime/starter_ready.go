package runtime

import (
	"context"
	"fmt"

	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
)

// The catalog check probes columns without loading people, tokens or secrets.
func (r *Runtime) starterReady(ctx context.Context) error {
	if r.toggle != nil {
		if m := r.toggle.Module(); m != nil {
			if e := m.Ready(ctx); e != nil {
				return e
			}
		} else if e := tunnel.CheckSchema(ctx, r.DB); e != nil {
			return e
		}
	}
	db := r.DB.WithContext(ctx)
	connection, e := db.DB()
	if e != nil {
		return e
	}
	if e = connection.PingContext(ctx); e != nil {
		return e
	}
	if e = migrate.Check(ctx, db); e != nil {
		return e
	}
	if db.Dialector.Name() != "postgres" {
		return nil
	}
	tables := []string{"starter_platform_modules", "starter_accounts", "starter_password_credentials", "starter_tenants", "starter_tenant_members", "starter_roles", "starter_role_permissions", "starter_platform_assignments", "starter_tenant_assignments", "starter_oidc_providers", "starter_oidc_provider_checks", "starter_external_identities", "starter_sessions", "starter_oidc_flows", "starter_identity_audit_events", "starter_identity_settings", "starter_projects", "starter_audit_events"}
	if r.Config.Starter.Customers {
		tables = append(tables, "starter_customers")
	}
	if r.Config.Starter.Attachments {
		tables = append(tables, "starter_attachments", "starter_attachment_blobs")
	}
	if len(r.Config.Starter.Modules) > 0 {
		tables = append(tables, "starter_workorders")
	}
	for _, table := range tables {
		operations := []string{"SELECT", "INSERT", "UPDATE", "DELETE"}
		switch table {
		case "starter_identity_settings":
			operations = []string{"SELECT", "UPDATE"}
		// These stores are updated/soft-deleted; deployment grants intentionally
		// exclude physical DELETE. Readiness must not demand excess privileges.
		case "starter_platform_modules", "starter_oidc_providers", "starter_accounts", "starter_tenants", "starter_customers", "starter_attachments":
			operations = []string{"SELECT", "INSERT", "UPDATE"}
		case "starter_identity_audit_events", "starter_audit_events":
			operations = []string{"SELECT", "INSERT"}
		}
		for _, operation := range operations {
			var allowed bool
			if e := db.Raw("SELECT has_table_privilege(current_user, ?, ?)", table, operation).Scan(&allowed).Error; e != nil {
				return e
			}
			if !allowed {
				return fmt.Errorf("runtime permission unavailable")
			}
		}
	}
	return nil
}
