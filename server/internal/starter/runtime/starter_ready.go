package runtime

import (
	"context"

	"github.com/XUJiahua/starter/server/internal/starter/attachments"
	"github.com/XUJiahua/starter/server/internal/starter/customers"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/pgcheck"
	"github.com/XUJiahua/starter/server/internal/starter/projects"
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
	crud := []string{"SELECT", "INSERT", "UPDATE", "DELETE"}
	edit := []string{"SELECT", "INSERT", "UPDATE"}
	grants := pgcheck.TableGrants{
		"starter_identity_settings":     {"SELECT", "UPDATE"},
		"starter_identity_audit_events": {"SELECT", "INSERT"},
		"starter_audit_events":          {"SELECT", "INSERT"},
		"starter_accounts":              edit,
		"starter_tenants":               edit,
		"starter_platform_modules":      edit,
		"starter_oidc_providers":        edit,
		"starter_password_credentials":  crud,
		"starter_external_identities":   crud,
		"starter_tenant_members":        crud,
		"starter_roles":                 crud,
		"starter_role_permissions":      crud,
		"starter_platform_assignments":  crud,
		"starter_tenant_assignments":    crud,
		"starter_sessions":              crud,
		"starter_oidc_flows":            crud,
		"starter_oidc_logout_states":    crud,
		"starter_oidc_provider_checks":  crud,
	}
	cfg := r.Config.Starter
	if cfg.Projects {
		grants[projects.Project{}.TableName()] = crud
	}
	if cfg.Customers {
		grants[customers.Record{}.TableName()] = edit
	}
	if cfg.Attachments {
		grants[attachments.Record{}.TableName()] = edit
		grants[attachments.Blob{}.TableName()] = crud
	}
	tables, err := modules.Tables(cfg.Modules)
	if err != nil {
		return err
	}
	for _, table := range tables {
		grants[table] = crud
	}
	return grants.Check(ctx, db)
}
