package access

import (
	"context"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"strings"
)

type Guard struct {
	db   *gorm.DB
	spec ModuleSpec
}

func NewGuard(db *gorm.DB, spec ModuleSpec) *Guard { return &Guard{db: db, spec: spec} }
func (g *Guard) On(tx *gorm.DB) *Guard             { return NewGuard(tx, g.spec) }

type Decision struct {
	subject, tenant, dataRange string
	keys                       []string
	authorityVersion           string
	authorityError             error
}

func (d Decision) Range() string                 { return d.dataRange }
func (d Decision) Principal() identity.Principal { return identity.Principal{Subject: d.subject} }
func (d Decision) Constrain(q *gorm.DB) *gorm.DB {
	if d.subject == "" || d.tenant == "" || len(d.keys) == 0 {
		return q.Where("1=0")
	}
	q = q.Where("tenant_id = ?", d.tenant)
	if d.dataRange == "own" {
		q = q.Where("owner_id = ?", d.subject)
	} else if d.dataRange != "tenant" {
		q = q.Where("1=0")
	}
	return q
}
func SubjectUUID(subject string) (string, error) {
	id, err := uuid.Parse(strings.TrimPrefix(subject, "gva:"))
	if err != nil || id == uuid.Nil || subject != "gva:"+id.String() {
		return "", ErrInvalid
	}
	return id.String(), nil
}

// AuthorizeAll reads EVERY required key and all identity/membership/binding gates
// in ONE SQL statement. READ COMMITTED transactions alone cannot provide this property.
func (g *Guard) AuthorizeAll(ctx context.Context, tenant string, required []string) (Decision, error) {
	p, err := identity.FromContext(ctx)
	if err != nil {
		return Decision{}, err
	}
	account, err := SubjectUUID(p.Subject)
	if err != nil {
		return Decision{}, identity.ErrUnauthenticated
	}
	if tenant != "" && !ValidTenant(tenant) || len(required) == 0 {
		return Decision{}, ErrInvalid
	}
	specs, err := g.permissionSpecs(required)
	if err != nil {
		return Decision{}, err
	}
	rows, err := identitystore.Snapshot(ctx, g.db, account, tenant, required)
	if err != nil {
		return Decision{}, ErrUnavailable
	}
	return decisionFromSnapshot(p.Subject, tenant, required, specs, rows)
}

func (g *Guard) permissionSpecs(required []string) (map[string]Permission, error) {
	specs := map[string]Permission{}
	for _, key := range required {
		for _, permission := range g.spec.Permissions {
			if permission.Key == key {
				specs[key] = permission
				break
			}
		}
		if _, ok := specs[key]; !ok {
			return nil, ErrInvalid
		}
	}
	return specs, nil
}

// Pure projection shared by authenticated requests and the narrowly qualified
// persisted health-delegation query. No account/tenant lookup or impersonation.
func decisionFromSnapshot(subject, tenant string, required []string, specs map[string]Permission, rows []identitystore.PermissionRow) (Decision, error) {
	if len(rows) == 0 || rows[0].Live != 1 {
		return Decision{}, identity.ErrUnauthenticated
	}
	allows := map[string]int{}
	for _, row := range rows {
		spec, ok := specs[row.PermissionKey]
		if !ok {
			continue
		}
		valid := false
		for _, r := range spec.Ranges {
			if r == row.DataRange {
				valid = true
				break
			}
		}
		if !valid {
			continue
		}
		rank := Rank(row.DataRange)
		if rank > allows[row.PermissionKey] {
			allows[row.PermissionKey] = rank
		}
	}
	bound := 2
	for _, key := range required {
		if allows[key] == 0 {
			return Decision{}, ErrForbidden
		}
		if allows[key] < bound {
			bound = allows[key]
		}
	}
	scope := "tenant"
	if bound == 1 {
		scope = "own"
	}
	if tenant == "" {
		scope = "platform"
	}
	version, versionError := snapshotAuthority(rows, required)
	return Decision{subject: subject, tenant: tenant, dataRange: scope, keys: append([]string(nil), required...), authorityVersion: version, authorityError: versionError}, nil
}
