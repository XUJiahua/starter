package tunnel

import (
	"context"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrInvalid   = errors.New("invalid tunnel request")
	ErrNotFound  = errors.New("tunnel resource not found")
	ErrConflict  = errors.New("tunnel resource changed; reload and retry")
	ErrForbidden = access.ErrForbidden
)

// Change is delivered only after commit. A consumer must compare the old
// generation/version; network teardown is not atomic with the DB transaction.
type Change struct {
	Resource, ID, SiteID string
	Generation, Version  int64
	DisplayOnly          bool
	SafetyRevision       int64
	ApprovalRevision     int64
}
type ServiceOptions struct {
	Suffix             string
	ManagementOnly     bool
	SharedEntryDigests map[string]string
	ConsoleURL         string
	AllowedHosts       []string
	OnChange           func(Change)
}
type Service struct {
	db      *gorm.DB
	catalog *runtimeAgentCatalog
	options ServiceOptions
}

func NewService(db *gorm.DB, options ServiceOptions) *Service {
	options.AllowedHosts = append([]string(nil), options.AllowedHosts...)
	return &Service{db: db, options: options}
}

type SiteInput struct {
	Title   string `json:"title"`
	Enabled bool   `json:"enabled"`
}
type AgentInput struct {
	Title         string `json:"title"`
	Enabled       bool   `json:"enabled"`
	ParentVersion int64  `json:"parentVersion"`
}
type ApplicationInput struct {
	Slug          string `json:"slug,omitempty"`
	Title         string `json:"title"`
	Enabled       bool   `json:"enabled"`
	ParentVersion int64  `json:"parentVersion"`
	PublicHost    string `json:"publicHost"`
	TargetURL     string `json:"targetURL"`
}

func resourceTable(resource string) string {
	switch resource {
	case "sites":
		return "starter_tunnel_sites"
	case "agents":
		return "starter_tunnel_agents"
	case "applications":
		return "starter_tunnel_applications"
	}
	panic("unreviewed tunnel resource")
}
func permission(ctx context.Context, db *gorm.DB, tenant, resource, action string) (access.Decision, error) {
	// The service obtains identity itself; neither HTTP claims nor DTO hints enter here.
	if _, e := identity.FromContext(ctx); e != nil {
		return access.Decision{}, e
	}
	return access.NewGuard(db, Spec).AuthorizeAll(ctx, tenant, requiredKeys(resource, action))
}
func scopedResource(db *gorm.DB, d access.Decision, resource string) *gorm.DB {
	q := d.Constrain(db.Table(resourceTable(resource))).Where("deleted = ?", false)
	if resource != "sites" {
		parents := d.Constrain(db.Session(&gorm.Session{NewDB: true}).Table(resourceTable("sites"))).Select("id").Where("deleted = ?", false)
		q = q.Where("site_id IN (?)", parents)
	}
	return q
}
func (s *Service) read(ctx context.Context, tenant, resource string, limit, offset int) (*gorm.DB, error) {
	d, e := permission(ctx, s.db, tenant, resource, "read")
	if e != nil {
		return nil, e
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 100000 {
		return nil, ErrInvalid
	}
	return scopedResource(s.db.WithContext(ctx), d, resource).Order("id").Limit(limit).Offset(offset), nil
}
func notFound(e error) error {
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return ErrNotFound
	}
	return e
}
func (s *Service) ListSites(ctx context.Context, tenant string, limit, offset int) ([]Site, error) {
	rows := []Site{}
	q, e := s.read(ctx, tenant, "sites", limit, offset)
	if e == nil {
		e = q.Find(&rows).Error
	}
	return rows, e
}
func (s *Service) ListAgents(ctx context.Context, tenant string, limit, offset int) ([]Agent, error) {
	rows := []Agent{}
	q, e := s.read(ctx, tenant, "agents", limit, offset)
	if e == nil {
		e = q.Find(&rows).Error
	}
	return rows, e
}
func (s *Service) ListApplications(ctx context.Context, tenant string, limit, offset int) ([]Application, error) {
	rows := []Application{}
	q, e := s.read(ctx, tenant, "applications", limit, offset)
	if e == nil {
		e = q.Find(&rows).Error
	}
	return rows, e
}
func (s *Service) GetSite(ctx context.Context, tenant, id string) (Site, error) {
	var row Site
	q, e := s.read(ctx, tenant, "sites", 1, 0)
	if e == nil {
		e = q.Where("id = ?", id).Take(&row).Error
	}
	return row, notFound(e)
}
func (s *Service) GetAgent(ctx context.Context, tenant, id string) (Agent, error) {
	var row Agent
	q, e := s.read(ctx, tenant, "agents", 1, 0)
	if e == nil {
		e = q.Where("id = ?", id).Take(&row).Error
	}
	return row, notFound(e)
}
func (s *Service) GetApplication(ctx context.Context, tenant, id string) (Application, error) {
	var row Application
	q, e := s.read(ctx, tenant, "applications", 1, 0)
	if e == nil {
		e = q.Where("id = ?", id).Take(&row).Error
	}
	return row, notFound(e)
}
func title(s string) (string, error) {
	s = strings.TrimSpace(s)
	if !utf8.ValidString(s) || utf8.RuneCountInString(s) < 1 || utf8.RuneCountInString(s) > 200 {
		return "", ErrInvalid
	}
	return s, nil
}
func newRecord(d access.Decision, title string, enabled bool) Record {
	now := time.Now().UTC()
	return Record{ID: uuid.NewString(), TenantID: "", OwnerID: d.Principal().Subject, Title: title, Enabled: enabled, Version: 1, CreatedAt: now, UpdatedAt: now}
}
func writeAudit(tx *gorm.DB, tenant, actor, action, id string) error {
	return tx.Create(&audit.Event{ID: uuid.NewString(), TenantID: tenant, Actor: actor, Action: "tunnel." + action, ResourceID: id, CreatedAt: time.Now().UTC()}).Error
}
func lockParent(tx *gorm.DB, d access.Decision, siteID string, version int64, requireEnabled bool) (Site, error) {
	var row Site
	e := scopedResource(tx, d, "sites").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", siteID).Take(&row).Error
	if e != nil {
		return row, notFound(e)
	}
	if version > 0 && row.Version != version {
		return row, ErrConflict
	}
	if requireEnabled && !row.Enabled {
		return row, ErrConflict
	}
	return row, nil
}
func (s *Service) CreateSite(ctx context.Context, tenant string, input SiteInput) (Site, error) {
	var row Site
	e := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		d, e := permission(ctx, tx, tenant, "sites", "create")
		if e != nil {
			return e
		}
		clean, e := title(input.Title)
		if e != nil {
			return e
		}
		row = Site{Record: newRecord(d, clean, input.Enabled)}
		row.TenantID = tenant
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		return writeAudit(tx, tenant, d.Principal().Subject, "sites.create", row.ID)
	})
	if e != nil {
		return Site{}, e
	}
	return row, nil
}
func (s *Service) CreateAgent(ctx context.Context, tenant, siteID string, input AgentInput) (Agent, error) {
	var row Agent
	e := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		d, e := permission(ctx, tx, tenant, "agents", "create")
		if e != nil {
			return e
		}
		if input.ParentVersion < 1 {
			return ErrInvalid
		}
		if _, e = lockParent(tx, d, siteID, input.ParentVersion, true); e != nil {
			return e
		}
		clean, e := title(input.Title)
		if e != nil {
			return e
		}
		var count int64
		if e = tx.Model(&Agent{}).Where("site_id = ? AND deleted = ?", siteID, false).Count(&count).Error; e != nil {
			return e
		}
		if count != 0 {
			return ErrConflict
		}
		row = Agent{Record: newRecord(d, clean, input.Enabled), SiteID: siteID, Generation: 1}
		row.TenantID = tenant
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		return writeAudit(tx, tenant, d.Principal().Subject, "agents.create", row.ID)
	})
	if e != nil {
		return Agent{}, e
	}
	return row, nil
}
func (s *Service) applicationTarget(input ApplicationInput) (Target, error) {
	if len(input.TargetURL) > 2048 || len(input.PublicHost) > 259 {
		return Target{}, ErrInvalid
	}
	if s.options.Suffix != "" {
		if tunneldomain.Slug(input.PublicHost, s.options.Suffix) == "" {
			return Target{}, ErrTarget
		}
		public, e := originURL("https://" + input.PublicHost)
		if e != nil {
			return Target{}, ErrTarget
		}
		return checkedUpstream(public, input.TargetURL)
	}
	return ValidateTarget("https://"+input.PublicHost, input.TargetURL, s.options.ConsoleURL, s.options.AllowedHosts)
}
func (s *Service) CreateApplication(ctx context.Context, tenant, siteID string, input ApplicationInput) (Application, error) {
	var row Application
	var safetyRevision int64
	e := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		d, e := permission(ctx, tx, tenant, "applications", "create")
		if e != nil {
			return e
		}
		if input.ParentVersion < 1 {
			return ErrInvalid
		}
		if _, e = lockParent(tx, d, siteID, input.ParentVersion, true); e != nil {
			return e
		}
		clean, e := title(input.Title)
		if e != nil {
			return e
		}
		if s.options.Suffix != "" {
			if input.PublicHost != "" {
				return ErrInvalid
			}
			input.Slug, input.PublicHost, e = s.allocateHost(tx, input.Slug, clean)
			if e != nil {
				return e
			}
		} else if input.Slug != "" {
			return ErrInvalid
		}
		target, e := s.applicationTarget(input)
		if e != nil {
			return e
		}
		var count int64
		if e = tx.Model(&Application{}).Where("site_id = ? AND deleted = ?", siteID, false).Count(&count).Error; e != nil {
			return e
		}
		if count >= agentmeta.MaxTargets {
			return ErrCapacity
		}
		var hosts int64
		if e = tx.Model(&Application{}).Where("public_hostname = ? AND deleted = ?", target.public.Hostname(), false).Count(&hosts).Error; e != nil {
			return e
		}
		if hosts != 0 {
			return ErrConflict
		}
		entryID, e := resolveEntry(tx, input.PublicHost, nil)
		if e != nil {
			return e
		}
		row = Application{Slug: input.Slug, Record: newRecord(d, clean, input.Enabled), SiteID: siteID, PublicHost: input.PublicHost, PublicHostname: target.public.Hostname(), TargetURL: input.TargetURL, EntryID: entryID}
		row.TenantID = tenant
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		if e = advanceSiteSafety(tx, siteID); e != nil {
			return e
		}
		if e = tx.Model(&Site{}).Where("id = ?", siteID).Select("safety_revision").Scan(&safetyRevision).Error; e != nil {
			return e
		}
		return writeAudit(tx, tenant, d.Principal().Subject, "applications.create", row.ID)
	})
	if e != nil {
		return Application{}, e
	}
	if s.options.OnChange != nil {
		s.options.OnChange(Change{Resource: "applications", ID: row.ID, SiteID: siteID, SafetyRevision: safetyRevision})
	}
	return row, nil
}

// mutation is deliberately limited to the three compiled business resources.
// Parent is always locked first; immutable site ancestry makes the pre-read safe.
func (s *Service) mutate(ctx context.Context, tenant, resource, id, action string, version int64, run func(*gorm.DB, access.Decision, Record, string) (Change, error)) error {
	var changed Change
	e := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		d, e := permission(ctx, tx, tenant, resource, action)
		if e != nil {
			return e
		}
		if version < 1 {
			return ErrInvalid
		}
		siteID := id
		if resource != "sites" {
			var child struct{ SiteID string }
			if e = scopedResource(tx, d, resource).Select("site_id").Where("id = ?", id).Take(&child).Error; e != nil {
				return notFound(e)
			}
			siteID = child.SiteID
			if _, e = lockParent(tx, d, siteID, 0, false); e != nil {
				return e
			}
		}
		var row Record
		if e = scopedResource(tx, d, resource).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&row).Error; e != nil {
			return notFound(e)
		}
		if row.Version != version {
			return ErrConflict
		}
		changed, e = run(tx, d, row, siteID)
		if e != nil {
			return e
		}
		if !changed.DisplayOnly && (resource == "sites" || resource == "applications") {
			if e = tx.Model(&Site{}).Where("id = ?", siteID).Select("safety_revision").Scan(&changed.SafetyRevision).Error; e != nil {
				return e
			}
		}
		return writeAudit(tx, tenant, d.Principal().Subject, resource+"."+action, id)
	})
	if e == nil && s.options.OnChange != nil {
		s.options.OnChange(changed)
	}
	return e
}
func updateRecord(tx *gorm.DB, d access.Decision, resource string, row Record, values map[string]any) error {
	values["version"] = row.Version + 1
	values["updated_at"] = time.Now().UTC()
	r := scopedResource(tx, d, resource).Where("id = ? AND version = ?", row.ID, row.Version).Updates(values)
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

// advanceSiteSafety is used only with the parent row already locked. It does
// not advance the display/version field; returning to old targets cannot reuse
// an earlier approval, while rename-only operations keep their safety identity.
func sameEntry(a, b *string) bool { return a == nil && b == nil || a != nil && b != nil && *a == *b }

func advanceSiteSafety(tx *gorm.DB, siteID string) error {
	r := tx.Model(&Site{}).Where("id = ? AND safety_revision < ?", siteID, int64(math.MaxInt64)).UpdateColumn("safety_revision", gorm.Expr("safety_revision+1"))
	if r.Error != nil {
		return r.Error
	}
	if r.RowsAffected != 1 {
		return ErrConflict
	}
	return nil
}

func (s *Service) UpdateSite(ctx context.Context, tenant, id string, input SiteInput, version int64) (Site, error) {
	var result Site
	e := s.mutate(ctx, tenant, "sites", id, "update", version, func(tx *gorm.DB, d access.Decision, row Record, site string) (Change, error) {
		clean, e := title(input.Title)
		if e != nil {
			return Change{}, e
		}
		if row.Enabled != input.Enabled {
			if e = advanceSiteSafety(tx, id); e != nil {
				return Change{}, e
			}
			// A later re-enable does not resurrect an earlier monitoring opt-in.
			// Governance and this site row are already locked; touch only the
			// delegation subsequence, with the original site audit transaction.
			if _, e = revokeHealthAuthority(tx.Model(&healthDelegation{}).Where("site_id=? AND state IN ?", id, []string{"active", "suspended"})); e != nil {
				return Change{}, e
			}
		}
		e = updateRecord(tx, d, "sites", row, map[string]any{"title": clean, "enabled": input.Enabled})
		if e == nil {
			e = scopedResource(tx, d, "sites").Where("id = ?", id).Take(&result).Error
		}
		return Change{Resource: "sites", ID: id, SiteID: site, Version: row.Version, DisplayOnly: row.Enabled == input.Enabled}, e
	})
	if e != nil {
		return Site{}, e
	}
	return result, nil
}
func (s *Service) UpdateAgent(ctx context.Context, tenant, id string, input AgentInput, version int64) (Agent, error) {
	var result Agent
	e := s.mutate(ctx, tenant, "agents", id, "update", version, func(tx *gorm.DB, d access.Decision, row Record, site string) (Change, error) {
		clean, e := title(input.Title)
		if e != nil {
			return Change{}, e
		}
		var agent Agent
		if e = tx.Where("id = ?", id).Take(&agent).Error; e != nil {
			return Change{}, e
		}
		values := map[string]any{"title": clean, "enabled": input.Enabled}
		if agent.Enabled && !input.Enabled {
			values["generation"] = agent.Generation + 1
			values["credential_hash"] = ""
			if e = tx.Where("agent_id = ?", id).Delete(&enrollment{}).Error; e != nil {
				return Change{}, e
			}
		}
		e = updateRecord(tx, d, "agents", row, values)
		if e == nil {
			e = scopedResource(tx, d, "agents").Where("id = ?", id).Take(&result).Error
		}
		return Change{Resource: "agents", ID: id, SiteID: site, Generation: agent.Generation, Version: row.Version, DisplayOnly: agent.Enabled == input.Enabled}, e
	})
	if e != nil {
		return Agent{}, e
	}
	return result, nil
}
func (s *Service) UpdateApplication(ctx context.Context, tenant, id string, input ApplicationInput, version int64) (Application, error) {
	var result Application
	e := s.mutate(ctx, tenant, "applications", id, "update", version, func(tx *gorm.DB, d access.Decision, row Record, site string) (Change, error) {
		clean, e := title(input.Title)
		if e != nil {
			return Change{}, e
		}
		var original Application
		if e = scopedResource(tx, d, "applications").Where("id = ?", id).Take(&original).Error; e != nil {
			return Change{}, e
		}
		if original.Slug != "" {
			if input.PublicHost != "" && input.PublicHost != original.PublicHost || input.Slug != "" && input.Slug != original.Slug {
				return Change{}, ErrInvalid
			}
			input.PublicHost = original.PublicHost
		}
		target, e := s.applicationTarget(input)
		if e != nil {
			return Change{}, e
		}
		entryID := original.EntryID
		if original.Shared {
			if original.PublicHost != input.PublicHost || original.TargetURL != input.TargetURL {
				return Change{}, ErrConflict
			}
		} else {
			var count int64
			if e = tx.Model(&Application{}).Where("public_hostname = ? AND deleted = ? AND id <> ?", target.public.Hostname(), false, id).Count(&count).Error; e != nil {
				return Change{}, e
			}
			if count != 0 {
				return Change{}, ErrConflict
			}
			entryID, e = resolveEntry(tx, input.PublicHost, original.EntryID)
			if e != nil {
				return Change{}, e
			}
		}
		displayOnly := original.Enabled == input.Enabled && original.PublicHost == input.PublicHost && original.TargetURL == input.TargetURL && sameEntry(original.EntryID, entryID)
		values := map[string]any{"entry_id": entryID, "title": clean, "enabled": input.Enabled, "public_host": input.PublicHost, "public_hostname": target.public.Hostname(), "target_url": input.TargetURL}
		if !displayOnly {
			if original.RoutingRevision == math.MaxInt64 {
				return Change{}, ErrConflict
			}
			values["routing_revision"] = original.RoutingRevision + 1
			if e = advanceSiteSafety(tx, site); e != nil {
				return Change{}, e
			}
		}
		e = updateRecord(tx, d, "applications", row, values)
		if e == nil {
			e = scopedResource(tx, d, "applications").Where("id = ?", id).Take(&result).Error
		}
		return Change{Resource: "applications", ID: id, SiteID: site, Version: row.Version, DisplayOnly: displayOnly}, e
	})
	if e != nil {
		return Application{}, e
	}
	return result, nil
}
func (s *Service) DeleteSite(ctx context.Context, tenant, id string, version int64) error {
	return s.mutate(ctx, tenant, "sites", id, "delete", version, func(tx *gorm.DB, d access.Decision, row Record, site string) (Change, error) {
		for _, model := range []any{&Agent{}, &Application{}} {
			var n int64
			if e := tx.Model(model).Where("site_id = ? AND deleted = ?", id, false).Count(&n).Error; e != nil {
				return Change{}, e
			}
			if n != 0 {
				return Change{}, ErrConflict
			}
		}
		e := updateRecord(tx, d, "sites", row, map[string]any{"deleted": true, "enabled": false})
		return Change{Resource: "sites", ID: id, SiteID: id, Version: row.Version}, e
	})
}
func (s *Service) DeleteAgent(ctx context.Context, tenant, id string, version int64) error {
	return s.mutate(ctx, tenant, "agents", id, "delete", version, func(tx *gorm.DB, d access.Decision, row Record, site string) (Change, error) {
		var agent Agent
		if e := tx.Where("id = ?", id).Take(&agent).Error; e != nil {
			return Change{}, e
		}
		if e := tx.Where("agent_id = ?", id).Delete(&enrollment{}).Error; e != nil {
			return Change{}, e
		}
		e := updateRecord(tx, d, "agents", row, map[string]any{"deleted": true, "enabled": false, "credential_hash": "", "generation": agent.Generation + 1})
		return Change{Resource: "agents", ID: id, SiteID: site, Generation: agent.Generation, Version: row.Version}, e
	})
}
func (s *Service) DeleteApplication(ctx context.Context, tenant, id string, version int64) error {
	return s.mutate(ctx, tenant, "applications", id, "delete", version, func(tx *gorm.DB, d access.Decision, row Record, site string) (Change, error) {
		if e := advanceSiteSafety(tx, site); e != nil {
			return Change{}, e
		}
		e := updateRecord(tx, d, "applications", row, map[string]any{"deleted": true, "enabled": false})
		return Change{Resource: "applications", ID: id, SiteID: site, Version: row.Version}, e
	})
}

// These selectors only narrow the already authorized parent+child query. They
// are applied in SQL before pagination and never act as membership hints.
func (s *Service) ListSiteAgents(ctx context.Context, tenant, siteID string, limit, offset int) ([]Agent, error) {
	rows := []Agent{}
	q, e := s.read(ctx, tenant, "agents", limit, offset)
	if e == nil {
		e = q.Where("site_id = ?", siteID).Find(&rows).Error
	}
	return rows, e
}
func (s *Service) ListSiteApplications(ctx context.Context, tenant, siteID string, limit, offset int) ([]Application, error) {
	rows := []Application{}
	q, e := s.read(ctx, tenant, "applications", limit, offset)
	if e == nil {
		e = q.Where("site_id = ?", siteID).Find(&rows).Error
	}
	return rows, e
}
