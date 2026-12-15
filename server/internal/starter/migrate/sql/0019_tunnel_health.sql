-- Operator-only append. Existing applications acquire no profile, delegation
-- or historical success. This singleton is a serialization lock, not a count.
CREATE TABLE starter_tunnel_health_capacity (
 id SMALLINT PRIMARY KEY CHECK(id=1)
);
INSERT INTO starter_tunnel_health_capacity(id) VALUES(1);
CREATE TABLE starter_tunnel_health_profiles (
 application_id VARCHAR(36) PRIMARY KEY,
 tenant_id VARCHAR(100) NOT NULL,
 site_id VARCHAR(36) NOT NULL,
 owner_id VARCHAR(200) NOT NULL,
 enabled BOOLEAN NOT NULL DEFAULT FALSE CHECK(enabled IN(TRUE,FALSE)),
 method VARCHAR(4) NOT NULL CHECK(method IN('HEAD','GET')),
 path VARCHAR(512) NOT NULL CHECK(length(path)>0 AND length(path)<=512),
 expected_status INTEGER NOT NULL DEFAULT 0 CHECK(expected_status=0 OR expected_status BETWEEN 200 AND 599),
 routing_revision BIGINT NOT NULL CHECK(routing_revision>0),
 version BIGINT NOT NULL DEFAULT 1 CHECK(version>0),
 updated_at TIMESTAMP NOT NULL,
 FOREIGN KEY(tenant_id,site_id,application_id) REFERENCES starter_tunnel_applications(tenant_id,site_id,id),
 UNIQUE(tenant_id,application_id)
);
CREATE TABLE starter_tunnel_health_delegations (
 id VARCHAR(36) PRIMARY KEY,
 application_id VARCHAR(36) NOT NULL,
 tenant_id VARCHAR(100) NOT NULL,
 site_id VARCHAR(36) NOT NULL,
 owner_id VARCHAR(200) NOT NULL,
 actor_account_id VARCHAR(36) NOT NULL REFERENCES starter_accounts(id),
 profile_version BIGINT NOT NULL CHECK(profile_version>0),
 routing_revision BIGINT NOT NULL CHECK(routing_revision>0),
 required_keys_version INTEGER NOT NULL CHECK(required_keys_version=1),
 authority_version VARCHAR(64) NOT NULL CHECK(length(authority_version)=64),
 state VARCHAR(16) NOT NULL CHECK(state IN('active','suspended','revoked')),
 version BIGINT NOT NULL DEFAULT 1 CHECK(version>0),
 created_at TIMESTAMP NOT NULL,
 updated_at TIMESTAMP NOT NULL,
 FOREIGN KEY(tenant_id,application_id) REFERENCES starter_tunnel_health_profiles(tenant_id,application_id),
 FOREIGN KEY(tenant_id,site_id,application_id) REFERENCES starter_tunnel_applications(tenant_id,site_id,id)
);
CREATE UNIQUE INDEX starter_tunnel_health_active_delegation ON starter_tunnel_health_delegations(application_id) WHERE state='active';
CREATE INDEX starter_tunnel_health_delegation_scan ON starter_tunnel_health_delegations(state,id);
CREATE TABLE starter_tunnel_health_samples (
 id VARCHAR(36) PRIMARY KEY,
 application_id VARCHAR(36) NOT NULL,
 tenant_id VARCHAR(100) NOT NULL,
 site_id VARCHAR(36) NOT NULL,
 profile_version BIGINT NOT NULL CHECK(profile_version>0),
 routing_revision BIGINT NOT NULL CHECK(routing_revision>0),
 observed_at TIMESTAMP NOT NULL,
 online BOOLEAN NOT NULL CHECK(online IN(TRUE,FALSE)),
 reachable BOOLEAN NOT NULL CHECK(reachable IN(TRUE,FALSE)),
 healthy BOOLEAN CHECK(healthy IN(TRUE,FALSE)),
 http_status INTEGER NOT NULL DEFAULT 0 CHECK(http_status=0 OR http_status BETWEEN 100 AND 599),
 latency_ms INTEGER NOT NULL CHECK(latency_ms>=0 AND latency_ms<=2000),
 code VARCHAR(64) NOT NULL CHECK(length(code)>0 AND length(code)<=64),
 stage VARCHAR(32) NOT NULL CHECK(length(stage)>0 AND length(stage)<=32),
 request_id VARCHAR(36) NOT NULL CHECK(length(request_id)=36),
 FOREIGN KEY(tenant_id,site_id,application_id) REFERENCES starter_tunnel_applications(tenant_id,site_id,id)
);
CREATE INDEX starter_tunnel_health_sample_expiry ON starter_tunnel_health_samples(observed_at,id);
CREATE INDEX starter_tunnel_health_sample_app_time ON starter_tunnel_health_samples(tenant_id,application_id,observed_at,id);
