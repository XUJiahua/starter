-- Online state of optional modules that the deployment prepared for runtime
-- toggling. A missing row means disabled. Only the tunnel is toggleable.
CREATE TABLE starter_platform_modules (
 module VARCHAR(40) PRIMARY KEY CHECK (module IN ('tunnel')),
 enabled BOOLEAN NOT NULL,
 version BIGINT NOT NULL CHECK (version > 0),
 updated_at TIMESTAMP NOT NULL
);
-- Existing built-in platform administrators receive the new platform keys.
-- Fresh installs grant them during offline first-administrator initialization.
INSERT INTO starter_role_permissions (role_id, role_kind, permission_key, data_range) SELECT id, 'platform', 'platform.modules.read', 'platform' FROM starter_roles WHERE builtin_key = 'platform_admin' AND kind = 'platform';
INSERT INTO starter_role_permissions (role_id, role_kind, permission_key, data_range) SELECT id, 'platform', 'platform.modules.manage', 'platform' FROM starter_roles WHERE builtin_key = 'platform_admin' AND kind = 'platform';
