-- Explicit stopped-operator catalogue, zero-state preserves exact-current.
-- No trust in a previous Build or a historical enabled/online row is inferred.
CREATE TABLE starter_tunnel_agent_catalog (
 id SMALLINT PRIMARY KEY CHECK(id=1),
 revision BIGINT NOT NULL DEFAULT 0 CHECK(revision>=0),
 digest VARCHAR(64) NOT NULL DEFAULT '' CHECK(length(digest) IN(0,64)),
 manifest TEXT NOT NULL DEFAULT '[]' CHECK(length(manifest)<=8192),
 updated_at TIMESTAMP,
 CHECK((revision=0 AND digest='' AND manifest='[]' AND updated_at IS NULL) OR (revision>0 AND length(digest)=64 AND updated_at IS NOT NULL))
);
INSERT INTO starter_tunnel_agent_catalog(id) VALUES(1);
ALTER TABLE starter_tunnel_agent_approvals ADD COLUMN catalog_revision BIGINT NOT NULL DEFAULT 0 CHECK(catalog_revision>=0);
