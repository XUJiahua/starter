-- Prior releases intersected the catalogue with a second, deployment-local
-- list. The database cannot infer that intersection. Preserve every binding
-- but quarantine old ingress until the offline operator reviews it again.
-- One fixed event per database is tied to this single immutable migration.
INSERT INTO starter_identity_audit_events
 (id,actor,auth_method,action,resource_id,source,reason,before_json,after_json,created_at)
SELECT '1b0ea28e-0053-4c0c-9c2b-343480b66ce9','operator','operator','module.catalog_reset',
 'tunnel','operator','0028: review the previously effective exact ingress set',
 '{"catalog":"legacy"}','{"catalog":"review_required"}',CURRENT_TIMESTAMP
WHERE EXISTS (SELECT 1 FROM starter_platform_modules WHERE module='tunnel' AND domain_suffix='' AND enabled=TRUE)
   OR EXISTS (SELECT 1 FROM starter_tunnel_entries WHERE enabled=TRUE)
   OR EXISTS (SELECT 1 FROM starter_tunnel_applications WHERE slug='' AND deleted=FALSE);
UPDATE starter_platform_modules SET enabled=FALSE,version=version+1,updated_at=CURRENT_TIMESTAMP
 WHERE module='tunnel' AND domain_suffix='' AND enabled=TRUE;
UPDATE starter_tunnel_entries SET enabled=FALSE,version=version+1 WHERE enabled=TRUE;
DELETE FROM starter_tunnel_tickets
 WHERE application_id IN (SELECT id FROM starter_tunnel_applications WHERE slug='');
DELETE FROM starter_tunnel_sessions
 WHERE application_id IN (SELECT id FROM starter_tunnel_applications WHERE slug='');
