-- The module version fences changes to both ingress and enablement. Existing
-- operator-approved entries keep their separate, read-only catalogue.
ALTER TABLE starter_platform_modules ADD COLUMN domain_suffix VARCHAR(189) NOT NULL DEFAULT '';
ALTER TABLE starter_platform_modules ADD COLUMN domain_check VARCHAR(16) NOT NULL DEFAULT ''
 CHECK (domain_check IN ('','local','dns','unsafe','connect','tls','route','instance','passed'));
ALTER TABLE starter_platform_modules ADD COLUMN checked_at TIMESTAMP;
ALTER TABLE starter_platform_modules ADD COLUMN checked_origin VARCHAR(512) NOT NULL DEFAULT '';

-- A readable slug can be reclaimed after cooldown. The complete browser
-- origin cannot be reused, even after soft deletion.
ALTER TABLE starter_tunnel_applications ADD COLUMN slug VARCHAR(46) NOT NULL DEFAULT ''
 CHECK (length(slug)<=46 AND (slug='' OR (entry_id IS NULL AND shared=FALSE)));
CREATE UNIQUE INDEX starter_tunnel_active_slug ON starter_tunnel_applications(slug) WHERE slug<>'' AND deleted=FALSE;
CREATE UNIQUE INDEX starter_tunnel_managed_origin ON starter_tunnel_applications(public_hostname) WHERE slug<>'';
CREATE INDEX starter_tunnel_slug_history ON starter_tunnel_applications(slug,updated_at);
