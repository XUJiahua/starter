-- Operational observations are separate from authorization state/version.
-- Existing active references have never observed a worker run by inference.
ALTER TABLE starter_tunnel_health_delegations ADD COLUMN last_run_at TIMESTAMP;
ALTER TABLE starter_tunnel_health_delegations ADD COLUMN last_run_state VARCHAR(16) NOT NULL DEFAULT 'never' CHECK(last_run_state IN('never','unknown','complete','deferred','stale','unavailable'));
ALTER TABLE starter_tunnel_health_delegations ADD COLUMN last_run_code VARCHAR(48) NOT NULL DEFAULT '' CHECK(length(last_run_code)<=48);
ALTER TABLE starter_tunnel_health_delegations ADD COLUMN last_sample_at TIMESTAMP;
ALTER TABLE starter_tunnel_health_delegations ADD COLUMN last_history_stored BOOLEAN CHECK(last_history_stored IN(TRUE,FALSE));
