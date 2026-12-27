package main

import (
	"context"
	"fmt"
	"gorm.io/gorm"
)

// Production entry rejects owner/operator credentials, even if mistakenly injected.
func runtimeRole(ctx context.Context, db *gorm.DB) error {
	var unsafe bool
	err := db.WithContext(ctx).Raw(`SELECT
  (SELECT rolsuper OR rolcreatedb OR rolcreaterole OR rolreplication OR rolbypassrls OR rolinherit FROM pg_roles WHERE rolname=current_user)
  OR has_schema_privilege(current_user,'public','CREATE')
  OR has_database_privilege(current_user,current_database(),'TEMP')
  OR EXISTS(SELECT 1 FROM pg_database WHERE datname=current_database() AND pg_has_role(current_user,datdba,'MEMBER'))
  OR EXISTS(SELECT 1 FROM pg_namespace WHERE nspname='public' AND pg_has_role(current_user,nspowner,'MEMBER'))
  OR EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace WHERE n.nspname='public' AND pg_has_role(current_user,c.relowner,'MEMBER'))`).Scan(&unsafe).Error
	if err != nil || unsafe {
		return fmt.Errorf("runtime database role is unsafe")
	}
	// Check the current schema, including column-only grants. Removed identity
	// tables must not be queried: a missing relation is an error, not a denial.
	tables := []string{"starter_v2_schema_migrations", "starter_attachment_imports", "starter_customer_imports", "starter_tunnel_entries", "starter_tunnel_agent_catalog"}
	for _, table := range tables {
		var write bool
		if err := db.WithContext(ctx).Raw("SELECT has_table_privilege(current_user, ?, 'INSERT,UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(current_user, ?, 'INSERT,UPDATE,REFERENCES')", table, table).Scan(&write).Error; err != nil || write {
			return fmt.Errorf("runtime operator privilege is unsafe")
		}
	}
	for _, table := range []string{"starter_audit_events", "starter_identity_audit_events"} {
		var write bool
		if err := db.WithContext(ctx).Raw("SELECT has_table_privilege(current_user, ?, 'UPDATE,DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(current_user, ?, 'UPDATE,REFERENCES')", table, table).Scan(&write).Error; err != nil || write {
			return fmt.Errorf("runtime audit privilege is unsafe")
		}
	}
	for _, table := range []string{"starter_accounts", "starter_tenants", "starter_oidc_providers", "starter_platform_modules",
		"starter_tunnel_sites", "starter_tunnel_agents", "starter_tunnel_applications", "starter_tunnel_setups",
		"starter_tunnel_agent_approvals", "starter_tunnel_health_profiles", "starter_tunnel_health_delegations"} {
		var write bool
		if err := db.WithContext(ctx).Raw("SELECT has_table_privilege(current_user, ?, 'DELETE,TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(current_user, ?, 'REFERENCES')", table, table).Scan(&write).Error; err != nil || write {
			return fmt.Errorf("runtime physical deletion privilege is unsafe")
		}
	}
	var forbidden bool
	if err := db.WithContext(ctx).Raw(`SELECT
        has_any_column_privilege(current_user, 'starter_tunnel_health_samples', 'UPDATE') OR
        has_table_privilege(current_user, 'starter_tunnel_health_capacity', 'INSERT,UPDATE,DELETE') OR
        has_any_column_privilege(current_user, 'starter_tunnel_health_capacity', 'INSERT')`).Scan(&forbidden).Error; err != nil || forbidden {
		return fmt.Errorf("runtime health privilege is unsafe")
	}
	if err := db.WithContext(ctx).Raw(`SELECT EXISTS(SELECT 1 FROM pg_class c JOIN pg_namespace n ON n.oid=c.relnamespace
WHERE n.nspname='public' AND c.relkind IN ('r','p') AND
(has_table_privilege(current_user,c.oid,'TRUNCATE,REFERENCES,TRIGGER') OR has_any_column_privilege(current_user,c.oid,'REFERENCES')))`).Scan(&forbidden).Error; err != nil || forbidden {
		return fmt.Errorf("runtime table privilege is unsafe")
	}
	return nil
}
