package identitystore

import (
	"context"

	"gorm.io/gorm"
)

// The version is persisted by an authenticated opt-in, not supplied by a job.
// It binds a single finite background capability, never general impersonation.
const HealthRequiredKeysVersion = 1

func HealthRequiredKeys() []string {
	return []string{"tunnel.sites.read", "tunnel.applications.read", "tunnel.applications.health.check", "tunnel.applications.health.schedule"}
}

type HealthPermissionRow struct {
	PermissionRow
	DelegationID, ApplicationID, SiteID, ApplicationOwnerID, SiteOwnerID string
	DelegationVersion, ProfileVersion, RoutingRevision                   int64
	GrantedAuthorityVersion                                              string
}

// HealthDelegationSnapshot accepts ONLY a persisted delegation reference. The
// same SQL resolves its fixed scope and the current identity/permission graph.
// It does not accept an account ID, tenant, requested key list or browser lease.
// The optional-module tables are accessed only by its explicit health caller.
func HealthDelegationSnapshot(ctx context.Context, db *gorm.DB, ref string) ([]HealthPermissionRow, error) {
	rows := []HealthPermissionRow{}
	err := db.WithContext(ctx).Raw(`SELECT 1 AS live,
 a.id AS account_id,a.version AS account_version,a.platform_assignment_version,
 t.id AS tenant_id,t.version AS tenant_version,
 m.id AS member_id,m.version AS member_version,m.assignment_version,
 r.id AS role_id,r.version AS role_version,p.permission_key,p.data_range,
 d.id AS delegation_id,d.version AS delegation_version,d.profile_version,d.routing_revision,
 d.authority_version AS granted_authority_version,
 app.id AS application_id,s.id AS site_id,app.owner_id AS application_owner_id,s.owner_id AS site_owner_id
 FROM starter_tunnel_health_delegations d
 JOIN starter_tunnel_health_profiles h ON h.application_id=d.application_id AND h.tenant_id=d.tenant_id
  AND h.site_id=d.site_id AND h.owner_id=d.owner_id AND h.version=d.profile_version
  AND h.routing_revision=d.routing_revision AND h.enabled=TRUE
 JOIN starter_tunnel_applications app ON app.id=d.application_id AND app.tenant_id=d.tenant_id
  AND app.site_id=d.site_id AND app.owner_id=d.owner_id AND app.routing_revision=d.routing_revision
  AND app.enabled=TRUE AND app.deleted=FALSE
 JOIN starter_tunnel_sites s ON s.id=app.site_id AND s.tenant_id=app.tenant_id AND s.enabled=TRUE AND s.deleted=FALSE
 JOIN starter_accounts a ON a.id=d.actor_account_id AND a.enabled=TRUE AND a.deleted_at IS NULL
 JOIN starter_tenants t ON t.id=d.tenant_id AND t.enabled=TRUE
 JOIN starter_tenant_members m ON m.tenant_id=t.id AND m.account_id=a.id AND m.enabled=TRUE
 LEFT JOIN starter_tenant_assignments x ON x.tenant_id=t.id AND x.member_id=m.id
 LEFT JOIN starter_roles r ON r.id=x.role_id AND r.tenant_id=t.id AND r.kind='tenant'
 LEFT JOIN starter_role_permissions p ON p.role_id=r.id AND p.role_kind=r.kind AND r.enabled=TRUE AND p.permission_key IN ?
 WHERE d.id=? AND d.state='active' AND d.required_keys_version=?`, HealthRequiredKeys(), ref, HealthRequiredKeysVersion).Scan(&rows).Error
	if err != nil {
		return nil, ErrUnavailable
	}
	return rows, nil
}
