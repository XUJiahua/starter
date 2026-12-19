-- Optional tunnel module only. Run as schema owner AFTER runtime-grants.sql.
-- No schema creation/default privileges; app_role remains the bounded HTTP role.
\set ON_ERROR_STOP on
BEGIN;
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
-- Disabling the module retains data; reapplying runtime-grants.sql removes
-- these optional grants. Keep HTTP processes stopped during grant/profile changes.
