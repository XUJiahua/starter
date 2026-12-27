-- Dedicated Starter database, PostgreSQL 16+. Run as schema owner using psql:
-- psql "$OWNER_DSN" -v app_role=your_app_role -v ON_ERROR_STOP=1 -f runtime-grants.sql
-- Create LOGIN roles and assign credentials outside this file; app_role must not
-- own the database/schema/objects, inherit owner roles, or be superuser/BYPASSRLS.
\set ON_ERROR_STOP on
BEGIN;
REVOKE CREATE ON SCHEMA public FROM PUBLIC;
SELECT format('REVOKE TEMPORARY ON DATABASE %I FROM PUBLIC', current_database()) \gexec
REVOKE ALL ON ALL TABLES IN SCHEMA public FROM :"app_role";
REVOKE ALL ON ALL SEQUENCES IN SCHEMA public FROM :"app_role";
GRANT USAGE ON SCHEMA public TO :"app_role";
SELECT format('GRANT CONNECT ON DATABASE %I TO %I', current_database(), :'app_role') \gexec
GRANT SELECT ON starter_v2_schema_migrations TO :"app_role";
GRANT SELECT,UPDATE ON starter_identity_settings TO :"app_role";
GRANT SELECT,INSERT,UPDATE ON starter_accounts,starter_tenants,starter_oidc_providers,starter_platform_modules TO :"app_role";
GRANT SELECT,INSERT,UPDATE,DELETE ON starter_password_credentials,starter_external_identities,
 starter_tenant_members,starter_roles,starter_role_permissions,starter_platform_assignments,
 starter_tenant_assignments,starter_sessions,starter_oidc_flows,starter_oidc_logout_states,starter_oidc_provider_checks TO :"app_role";
GRANT SELECT,INSERT ON starter_identity_audit_events TO :"app_role";
GRANT SELECT,INSERT,UPDATE,DELETE ON starter_projects,starter_workorders,starter_attachment_blobs TO :"app_role";
GRANT SELECT,INSERT,UPDATE ON starter_customers,starter_attachments TO :"app_role";
GRANT SELECT,INSERT ON starter_audit_events TO :"app_role";
-- Online tunnel enablement requires these bounded grants even while disabled.
GRANT EXECUTE ON FUNCTION pg_catalog.pg_advisory_xact_lock(integer,integer) TO :"app_role";
GRANT SELECT ON starter_tunnel_agent_catalog TO :"app_role";
GRANT SELECT ON starter_tunnel_entries TO :"app_role";
GRANT SELECT,INSERT,UPDATE ON starter_tunnel_setups TO :"app_role";
GRANT SELECT,INSERT,UPDATE ON starter_tunnel_agent_approvals TO :"app_role";
GRANT SELECT,INSERT,UPDATE ON starter_tunnel_health_profiles,starter_tunnel_health_delegations TO :"app_role";
GRANT SELECT,INSERT,DELETE ON starter_tunnel_health_samples TO :"app_role";
GRANT SELECT ON starter_tunnel_health_capacity TO :"app_role";
GRANT UPDATE(id) ON starter_tunnel_health_capacity TO :"app_role";
GRANT SELECT,INSERT,UPDATE ON starter_tunnel_sites,starter_tunnel_agents,starter_tunnel_applications TO :"app_role";
GRANT SELECT,INSERT,UPDATE,DELETE ON starter_tunnel_enrollments,starter_tunnel_tickets,starter_tunnel_sessions,starter_tunnel_logout_pending TO :"app_role";
COMMIT;
-- No default privileges: every new module requires a reviewed grant update.
-- Runtime can govern accounts/providers through authorized audited services, but
-- cannot own schema, migrate, truncate, delete accounts/tenants/providers, mutate
-- either audit ledger, or alter offline import proofs.
