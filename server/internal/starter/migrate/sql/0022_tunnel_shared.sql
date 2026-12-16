-- Preserve the v1 CHECK and every existing independent entry. Only the
-- offline operator can register a reviewed adapter and its exact routes.
ALTER TABLE starter_tunnel_entries RENAME COLUMN profile TO base_profile;
ALTER TABLE starter_tunnel_entries ADD COLUMN profile VARCHAR(40) NOT NULL DEFAULT 'website-independent' CHECK(profile IN ('website-independent','example-shared-v1'));
ALTER TABLE starter_tunnel_entries ADD COLUMN routes TEXT NOT NULL DEFAULT '' CHECK(length(routes)<=16384 AND ((profile='website-independent' AND routes='') OR (profile='example-shared-v1' AND routes<>'')));
ALTER TABLE starter_tunnel_applications ADD COLUMN shared BOOLEAN NOT NULL DEFAULT FALSE CHECK(shared=FALSE OR entry_id IS NOT NULL);
DROP INDEX starter_tunnel_entry_application;
DROP INDEX starter_tunnel_public_hostname;
CREATE UNIQUE INDEX starter_tunnel_entry_application ON starter_tunnel_applications(entry_id) WHERE entry_id IS NOT NULL AND deleted=FALSE AND shared=FALSE;
CREATE UNIQUE INDEX starter_tunnel_public_hostname ON starter_tunnel_applications(public_hostname) WHERE deleted=FALSE AND shared=FALSE;
CREATE UNIQUE INDEX starter_tunnel_shared_tenant ON starter_tunnel_applications(entry_id,tenant_id) WHERE deleted=FALSE AND shared=TRUE;
ALTER TABLE starter_tunnel_tickets ADD COLUMN page_revision VARCHAR(64) NOT NULL DEFAULT '' CHECK(length(page_revision) IN (0,64));
