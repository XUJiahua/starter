-- Server-issued, single-use RP-Initiated Logout state. Raw state stays only
-- in the browser HttpOnly cookie or URL. This table stores its hash and bindings.
CREATE TABLE starter_oidc_logout_states (
 state_hash VARCHAR(64) PRIMARY KEY NOT NULL,
 auth_profile VARCHAR(10) NOT NULL DEFAULT 'standard' CHECK (auth_profile IN ('standard','control')),
 provider_id VARCHAR(36) NOT NULL REFERENCES starter_oidc_providers(id),
 provider_auth_revision BIGINT NOT NULL CHECK (provider_auth_revision>0),
 account_id VARCHAR(36) NOT NULL REFERENCES starter_accounts(id),
 session_hash VARCHAR(64) NOT NULL,
 created_at TIMESTAMP NOT NULL,
 expires_at TIMESTAMP NOT NULL,
 completed_at TIMESTAMP,
 outcome VARCHAR(16),
 audit_event_id VARCHAR(36),
 CHECK (length(state_hash)=64),
 CHECK (length(session_hash)=64),
 CHECK (expires_at>created_at),
 CHECK (
   (completed_at IS NULL AND outcome IS NULL AND audit_event_id IS NULL)
   OR (completed_at IS NOT NULL AND outcome IS NOT NULL
       AND outcome IN ('completed','session-absent')
       AND ((outcome='completed' AND audit_event_id IS NOT NULL AND length(audit_event_id)=36)
         OR (outcome='session-absent' AND audit_event_id IS NULL)))
 )
);
CREATE INDEX starter_oidc_logout_states_expiry ON starter_oidc_logout_states(expires_at);
CREATE UNIQUE INDEX starter_oidc_logout_states_pending ON starter_oidc_logout_states(auth_profile,session_hash) WHERE completed_at IS NULL;
