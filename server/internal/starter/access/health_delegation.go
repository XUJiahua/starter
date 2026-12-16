package access

import (
	"context"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// HealthDelegationDecision is qualified current authority for one fixed app.
// It is not a session, a liveLease or authority to access any other resource.
type HealthDelegationDecision struct {
	decision                                           Decision
	delegationID, applicationID, siteID                string
	delegationVersion, profileVersion, routingRevision int64
}

// HealthDelegationBinding is a finite observation of the captured scope. All
// fields are scalar copies, never the storage used by authorization selectors.
type HealthDelegationBinding struct {
	DelegationID, ApplicationID, SiteID                string
	DelegationVersion, ProfileVersion, RoutingRevision int64
}

func (d HealthDelegationDecision) Binding() HealthDelegationBinding {
	return HealthDelegationBinding{DelegationID: d.delegationID, ApplicationID: d.applicationID, SiteID: d.siteID, DelegationVersion: d.delegationVersion, ProfileVersion: d.profileVersion, RoutingRevision: d.routingRevision}
}

// No general Decision/Principal escapes this capability. Each query is bound
// to its one persisted application or that application's parent/profile.
func (d HealthDelegationDecision) AuthorityVersion() (string, error) {
	return d.decision.AuthorityVersion()
}
func (d HealthDelegationDecision) ConstrainApplication(q *gorm.DB) *gorm.DB {
	return d.decision.Constrain(q).Where("id=? AND deleted=FALSE", d.applicationID)
}
func (d HealthDelegationDecision) ConstrainSite(q *gorm.DB) *gorm.DB {
	return d.decision.Constrain(q).Where("id=? AND deleted=FALSE", d.siteID)
}
func (d HealthDelegationDecision) ConstrainProfile(q *gorm.DB) *gorm.DB {
	return d.decision.Constrain(q).Where("application_id=?", d.applicationID)
}

func (g *Guard) AuthorizeHealthDelegation(ctx context.Context, ref string) (HealthDelegationDecision, error) {
	id, err := uuid.Parse(ref)
	if err != nil || id == uuid.Nil || id.String() != ref || g.spec.ID != "tunnel" {
		return HealthDelegationDecision{}, ErrInvalid
	}
	keys := identitystore.HealthRequiredKeys()
	specs, err := g.permissionSpecs(keys)
	if err != nil {
		return HealthDelegationDecision{}, err
	}
	rows, err := identitystore.HealthDelegationSnapshot(ctx, g.db, ref)
	if err != nil {
		return HealthDelegationDecision{}, ErrUnavailable
	}
	if len(rows) == 0 {
		return HealthDelegationDecision{}, ErrForbidden
	}
	first := rows[0]
	if first.DelegationID != ref || first.DelegationVersion < 1 || first.ProfileVersion < 1 || first.RoutingRevision < 1 || !ValidTenant(first.TenantID) {
		return HealthDelegationDecision{}, ErrForbidden
	}
	permissions := make([]identitystore.PermissionRow, 0, len(rows))
	for _, row := range rows {
		if row.DelegationID != first.DelegationID || row.DelegationVersion != first.DelegationVersion || row.ProfileVersion != first.ProfileVersion || row.RoutingRevision != first.RoutingRevision || row.ApplicationID != first.ApplicationID || row.SiteID != first.SiteID || row.ApplicationOwnerID != first.ApplicationOwnerID || row.SiteOwnerID != first.SiteOwnerID || row.GrantedAuthorityVersion != first.GrantedAuthorityVersion {
			return HealthDelegationDecision{}, ErrForbidden
		}
		permissions = append(permissions, row.PermissionRow)
	}
	subject := "gva:" + first.AccountID // Canonical live DB account; never a context Principal.
	if _, err = SubjectUUID(subject); err != nil {
		return HealthDelegationDecision{}, ErrForbidden
	}
	d, err := decisionFromSnapshot(subject, first.TenantID, keys, specs, permissions)
	if err != nil {
		return HealthDelegationDecision{}, err
	}
	version, err := d.AuthorityVersion()
	if err != nil || version != first.GrantedAuthorityVersion || d.Range() == "own" && (first.ApplicationOwnerID != subject || first.SiteOwnerID != subject) {
		return HealthDelegationDecision{}, ErrForbidden
	}
	return HealthDelegationDecision{decision: d, siteID: first.SiteID, delegationID: ref, applicationID: first.ApplicationID, delegationVersion: first.DelegationVersion, profileVersion: first.ProfileVersion, routingRevision: first.RoutingRevision}, nil
}
