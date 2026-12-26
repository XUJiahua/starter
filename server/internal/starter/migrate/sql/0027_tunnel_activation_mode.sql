-- Successful ingress verification and the operator's choice to serve traffic
-- are separate decisions. A restart must never promote a management-only site.
ALTER TABLE starter_platform_modules ADD COLUMN management_only BOOLEAN NOT NULL DEFAULT FALSE
 CHECK (management_only IN (TRUE,FALSE) AND (management_only=FALSE OR (enabled=TRUE AND domain_suffix<>'')));
UPDATE starter_platform_modules SET management_only=TRUE
 WHERE module='tunnel' AND enabled=TRUE AND domain_suffix<>'' AND domain_check<>'passed';
