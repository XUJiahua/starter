-- Operator-applied upgrade only. Existing identities and credentials remain;
-- no approval is inferred from an old enabled/online row.
ALTER TABLE starter_tunnel_sites ADD COLUMN safety_revision BIGINT NOT NULL DEFAULT 1 CHECK(safety_revision > 0);
ALTER TABLE starter_tunnel_applications ADD COLUMN routing_revision BIGINT NOT NULL DEFAULT 1 CHECK(routing_revision > 0);
-- Existing gateway bindings retain their exact pre-upgrade routing revision.
-- New transient connection proof is still mandatory before any business dial.
UPDATE starter_tunnel_applications SET routing_revision=version;
CREATE TABLE starter_tunnel_agent_approvals (
 agent_id VARCHAR(36) PRIMARY KEY,
 tenant_id VARCHAR(100) NOT NULL,
 owner_id VARCHAR(200) NOT NULL,
 site_id VARCHAR(36) NOT NULL,
 generation BIGINT NOT NULL CHECK(generation > 0),
 site_revision BIGINT NOT NULL CHECK(site_revision > 0),
 config_hash VARCHAR(64) NOT NULL CHECK(length(config_hash)=64),
 targets_hash VARCHAR(64) NOT NULL CHECK(length(targets_hash)=64),
 build_id VARCHAR(36) NOT NULL CHECK(length(build_id)=36),
 source_hash VARCHAR(64) NOT NULL CHECK(length(source_hash)=64),
 source_revision VARCHAR(40) NOT NULL CHECK(length(source_revision)=40),
 capability VARCHAR(64) NOT NULL,
 approved BOOLEAN NOT NULL DEFAULT FALSE CHECK(approved IN (TRUE,FALSE)),
 approved_by VARCHAR(200) NOT NULL,
 authority_version VARCHAR(64) NOT NULL CHECK(length(authority_version)=64),
 version BIGINT NOT NULL DEFAULT 1 CHECK(version > 0),
 approved_at TIMESTAMP NOT NULL,
 updated_at TIMESTAMP NOT NULL,
 FOREIGN KEY(tenant_id,site_id,agent_id) REFERENCES starter_tunnel_agents(tenant_id,site_id,id)
);
CREATE INDEX starter_tunnel_agent_approval_scope ON starter_tunnel_agent_approvals(tenant_id,owner_id,agent_id);
