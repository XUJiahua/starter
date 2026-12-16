-- Explicit operator catalogue and durable onboarding confirmations.
-- No automatic legacy mapping, trust expansion, or change to host/device uniqueness.
CREATE TABLE starter_tunnel_entries (
 id VARCHAR(36) PRIMARY KEY,
 public_host VARCHAR(259) NOT NULL,
 public_hostname VARCHAR(253) NOT NULL UNIQUE,
 profile VARCHAR(40) NOT NULL CHECK(profile='website-independent'),
 enabled BOOLEAN NOT NULL,
 version BIGINT NOT NULL CHECK(version>0)
);
ALTER TABLE starter_tunnel_applications ADD COLUMN entry_id VARCHAR(36) REFERENCES starter_tunnel_entries(id);
CREATE UNIQUE INDEX starter_tunnel_entry_application ON starter_tunnel_applications(entry_id) WHERE entry_id IS NOT NULL AND deleted=FALSE;
CREATE UNIQUE INDEX starter_tunnel_application_ancestry ON starter_tunnel_applications(tenant_id,site_id,id);
CREATE TABLE starter_tunnel_setups (
 id VARCHAR(36) PRIMARY KEY,
 tenant_id VARCHAR(100) NOT NULL,
 owner_id VARCHAR(200) NOT NULL,
 request_id VARCHAR(36) NOT NULL,
 input_hash VARCHAR(64) NOT NULL CHECK(length(input_hash)=64),
 site_id VARCHAR(36) NOT NULL,
 agent_id VARCHAR(36) NOT NULL,
 application_id VARCHAR(36) NOT NULL UNIQUE,
 version BIGINT NOT NULL CHECK(version>0),
 created_at TIMESTAMP NOT NULL,
 updated_at TIMESTAMP NOT NULL,
 FOREIGN KEY(tenant_id,site_id) REFERENCES starter_tunnel_sites(tenant_id,id),
 FOREIGN KEY(tenant_id,site_id,agent_id) REFERENCES starter_tunnel_agents(tenant_id,site_id,id),
 FOREIGN KEY(tenant_id,site_id,application_id) REFERENCES starter_tunnel_applications(tenant_id,site_id,id),
 UNIQUE(tenant_id,owner_id,request_id)
);
CREATE INDEX starter_tunnel_setup_scope ON starter_tunnel_setups(tenant_id,owner_id,id);
