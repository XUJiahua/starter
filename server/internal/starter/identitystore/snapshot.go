package identitystore

import (
	"context"
	"gorm.io/gorm"
)

type PermissionRow struct {
	Live                      int64
	PermissionKey             string
	DataRange                 string
	AccountID                 string
	AccountVersion            int64
	PlatformAssignmentVersion int64
	TenantID                  string
	TenantVersion             int64
	MemberID                  string
	MemberVersion             int64
	AssignmentVersion         int64
	RoleID                    string
	RoleVersion               int64
}

// Snapshot reads live account + tenant + membership + assignments + roles + ALL
// requested permissions in one SQL statement. Platform assignments are never
// joined into a tenant decision, including for platform administrators.
func Snapshot(ctx context.Context, db *gorm.DB, accountID, tenant string, keys []string) ([]PermissionRow, error) {
	rows := []PermissionRow{}
	query := tenantSnapshot
	args := []any{accountID, tenant, accountID, keys}
	if tenant == "" {
		query = platformSnapshot
		args = []any{accountID, accountID, keys}
	}
	if err := db.WithContext(ctx).Raw(query, args...).Scan(&rows).Error; err != nil {
		return nil, ErrUnavailable
	}
	return rows, nil
}

const tenantSnapshot = `SELECT a.live, p.permission_key, p.data_range,
 a.account_id, a.account_version, a.platform_assignment_version,
 t.id AS tenant_id, t.version AS tenant_version,
 m.id AS member_id, m.version AS member_version, m.assignment_version,
 r.id AS role_id, r.version AS role_version
 FROM (SELECT COUNT(*) AS live, MAX(id) AS account_id, MAX(version) AS account_version,
 MAX(platform_assignment_version) AS platform_assignment_version
 FROM starter_accounts WHERE id=? AND enabled=TRUE AND deleted_at IS NULL) a
 LEFT JOIN starter_tenants t ON t.id=? AND t.enabled=TRUE
 LEFT JOIN starter_tenant_members m ON m.tenant_id=t.id AND m.account_id=? AND m.enabled=TRUE
 LEFT JOIN starter_tenant_assignments x ON x.tenant_id=t.id AND x.member_id=m.id
 LEFT JOIN starter_roles r ON r.id=x.role_id AND r.tenant_id=t.id AND r.kind='tenant'
 LEFT JOIN starter_role_permissions p ON p.role_id=r.id AND p.role_kind=r.kind AND r.enabled=TRUE AND p.permission_key IN ?`

const platformSnapshot = `SELECT a.live, p.permission_key, p.data_range,
 a.account_id, a.account_version, a.platform_assignment_version,
 r.id AS role_id, r.version AS role_version
 FROM (SELECT COUNT(*) AS live, MAX(id) AS account_id, MAX(version) AS account_version,
 MAX(platform_assignment_version) AS platform_assignment_version
 FROM starter_accounts WHERE id=? AND enabled=TRUE AND deleted_at IS NULL) a
 LEFT JOIN starter_platform_assignments x ON x.account_id=? AND x.role_kind='platform'
 LEFT JOIN starter_roles r ON r.id=x.role_id AND r.kind='platform' AND r.builtin_key='platform_admin'
 LEFT JOIN starter_role_permissions p ON p.role_id=r.id AND p.role_kind=r.kind AND r.enabled=TRUE AND p.permission_key IN ?`
