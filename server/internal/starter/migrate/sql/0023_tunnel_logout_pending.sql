-- Gateway-issued one-time pending logout completion context. Produced only from
-- an already-authorized tunnel POST /api/starter/auth/logout/unified response
-- and consumed before broker dial for the fixed RP logout callback path.
CREATE TABLE starter_tunnel_logout_pending (
 state_hash VARCHAR(64) PRIMARY KEY NOT NULL,
 gateway_session_hash VARCHAR(64) NOT NULL,
 application_id VARCHAR(36) NOT NULL,
 application_version BIGINT NOT NULL CHECK (application_version>0),
 public_host VARCHAR(255) NOT NULL,
 tenant_id VARCHAR(100) NOT NULL,
 owner_id VARCHAR(200) NOT NULL,
 created_at TIMESTAMP NOT NULL,
 issued_at TIMESTAMP NOT NULL,
 expires_at TIMESTAMP NOT NULL,
 consumed_at TIMESTAMP,
 consumed_token VARCHAR(64),
 CHECK (length(state_hash)=64),
 CHECK (length(gateway_session_hash)=64),
 CHECK (length(public_host)>0),
 CHECK (length(tenant_id)>0),
 CHECK (length(owner_id)>0),
 CHECK (expires_at>created_at),
 CHECK (issued_at<=expires_at),
 CHECK (
   (consumed_at IS NULL AND consumed_token IS NULL)
   OR (consumed_at IS NOT NULL AND consumed_token IS NOT NULL AND length(consumed_token)=64)
 )
);
CREATE INDEX starter_tunnel_logout_pending_expiry ON starter_tunnel_logout_pending(expires_at);
CREATE UNIQUE INDEX starter_tunnel_logout_pending_gateway ON starter_tunnel_logout_pending(gateway_session_hash,application_id,public_host) WHERE consumed_at IS NULL;
