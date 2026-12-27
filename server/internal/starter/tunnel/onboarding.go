package tunnel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type Entry struct {
	ApprovedSiteID string `json:"approvedSiteId,omitempty" gorm:"-"`
	BaseProfile    string `json:"-"`
	Routes         string `json:"-"`
	ID             string `json:"id"`
	PublicHost     string `json:"publicHost"`
	PublicHostname string `json:"-"`
	Profile        string `json:"profile"`
	Enabled        bool   `json:"enabled"`
	Version        int64  `json:"version"`
}

func (Entry) TableName() string { return "starter_tunnel_entries" }

type Setup struct {
	ID            string    `json:"id"`
	TenantID      string    `json:"tenantId"`
	OwnerID       string    `json:"ownerId"`
	RequestID     string    `json:"requestId"`
	InputHash     string    `json:"-"`
	SiteID        string    `json:"siteId"`
	AgentID       string    `json:"agentId"`
	ApplicationID string    `json:"applicationId"`
	Version       int64     `json:"version"`
	CreatedAt     time.Time `json:"createdAt"`
	UpdatedAt     time.Time `json:"updatedAt"`
}

func (Setup) TableName() string { return "starter_tunnel_setups" }

type SetupInput struct {
	Slug          string `json:"slug,omitempty"`
	RequestID     string `json:"requestId"`
	EntryID       string `json:"entryId"`
	Title         string `json:"title"`
	TargetURL     string `json:"targetURL"`
	SiteID        string `json:"siteId"`
	ParentVersion int64  `json:"parentVersion"`
	AgentID       string `json:"agentId"`
	AgentVersion  int64  `json:"agentVersion"`
}
type SetupEdit struct {
	Title              string `json:"title"`
	TargetURL          string `json:"targetURL"`
	Version            int64  `json:"version"`
	ApplicationVersion int64  `json:"applicationVersion"`
}
type SetupView struct {
	Setup       Setup       `json:"setup"`
	Site        Site        `json:"site"`
	Agent       Agent       `json:"agent"`
	Application Application `json:"application"`
	Replayed    bool        `json:"replayed"`
	NextStep    string      `json:"nextStep"`
}

var setupReadKeys = []string{"tunnel.sites.read", "tunnel.agents.read", "tunnel.applications.read"}

func setupDecision(ctx context.Context, tx *gorm.DB, tenant string, keys []string) (access.Decision, error) {
	if _, e := identity.FromContext(ctx); e != nil {
		return access.Decision{}, e
	}
	return access.NewGuard(tx, Spec).AuthorizeAll(ctx, tenant, keys)
}
func setupQuery(tx *gorm.DB, d access.Decision) *gorm.DB { return d.Constrain(tx.Model(&Setup{})) }
func digestJSON(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func (s *Service) entry(ctx context.Context, tx *gorm.DB, id string) (Entry, error) {
	var e Entry
	if err := tx.WithContext(ctx).Where("id = ? AND enabled = ?", id, true).Take(&e).Error; err != nil {
		return e, notFound(err)
	}
	if _, err := ValidateTarget("https://"+e.PublicHost, "http://127.0.0.1:1", s.options.ConsoleURL, s.options.AllowedHosts); err != nil || !s.trustedEntry(e) {
		return Entry{}, ErrConflict
	}
	return e, nil
}
func (s *Service) ListEntries(ctx context.Context, tenant string) ([]Entry, error) {
	d, e := setupDecision(ctx, s.db, tenant, setupReadKeys)
	if e != nil {
		return nil, e
	}
	rows := []Entry{}
	if e := s.db.WithContext(ctx).Where("enabled = ? AND public_host IN ?", true, s.options.AllowedHosts).Order("public_host").Limit(256).Find(&rows).Error; e != nil {
		return nil, e
	}
	// Return only the approved site reference in the caller's own scope.
	// Never return the operator's target inventory or another tenant's route.
	var ids []string
	for i := range rows {
		row := &rows[i]
		if !s.trustedEntry(*row) || row.Profile != sharedProfile {
			continue
		}
		var profile SharedProfile
		if err := json.Unmarshal([]byte(row.Routes), &profile); err != nil {
			return nil, ErrConflict
		}
		for _, route := range profile.Routes {
			if route.Tenant == tenant {
				row.ApprovedSiteID = route.SiteID
				ids = append(ids, route.SiteID)
			}
		}
	}
	sites := map[string]bool{}
	if len(ids) > 0 {
		var allowed []string
		if err := scopedResource(s.db.WithContext(ctx), d, "sites").Where("enabled = ? AND id IN ?", true, ids).Pluck("id", &allowed).Error; err != nil {
			return nil, err
		}
		for _, id := range allowed {
			sites[id] = true
		}
	}
	visible := rows[:0]
	for _, row := range rows {
		if row.Profile == sharedProfile && !sites[row.ApprovedSiteID] {
			continue
		}
		if s.trustedEntry(row) {
			visible = append(visible, row)
		}
	}
	return visible, nil
}
func (s *Service) setupNextStep(a Agent) string {
	if s.options.ManagementOnly {
		return "management_only"
	}
	if a.CredentialHash != "" {
		return "target_probe"
	}
	return "agent_installation"
}

func (s *Service) setupView(ctx context.Context, tx *gorm.DB, d access.Decision, row Setup) (SetupView, error) {
	out := SetupView{Setup: row}
	if e := scopedResource(tx, d, "sites").Where("id = ?", row.SiteID).Take(&out.Site).Error; e != nil {
		return SetupView{}, notFound(e)
	}
	if e := scopedResource(tx, d, "agents").Where("id = ? AND site_id = ?", row.AgentID, row.SiteID).Take(&out.Agent).Error; e != nil {
		return SetupView{}, notFound(e)
	}
	if e := scopedResource(tx, d, "applications").Where("id = ? AND site_id = ?", row.ApplicationID, row.SiteID).Take(&out.Application).Error; e != nil {
		return SetupView{}, notFound(e)
	}
	out.NextStep = s.setupNextStep(out.Agent)
	return out, nil
}
func (s *Service) GetSetup(ctx context.Context, tenant, id string, byRequest bool) (SetupView, error) {
	d, e := setupDecision(ctx, s.db, tenant, setupReadKeys)
	if e != nil {
		return SetupView{}, e
	}
	var row Setup
	q := setupQuery(s.db.WithContext(ctx), d)
	if byRequest {
		q = q.Where("request_id = ? AND owner_id = ?", id, d.Principal().Subject)
	} else {
		q = q.Where("id = ?", id)
	}
	if e = q.Take(&row).Error; e != nil {
		return SetupView{}, notFound(e)
	}
	return s.setupView(ctx, s.db.WithContext(ctx), d, row)
}

type SetupSummary struct {
	Setup
	ApplicationTitle string  `json:"applicationTitle"`
	SiteTitle        string  `json:"siteTitle"`
	EntryID          *string `json:"entryId"`
}

func (s *Service) ListSetups(ctx context.Context, tenant string, limit, offset int) ([]SetupSummary, error) {
	d, e := setupDecision(ctx, s.db, tenant, setupReadKeys)
	if e != nil {
		return nil, e
	}
	if limit < 1 || limit > 100 || offset < 0 || offset > 100000 {
		return nil, ErrInvalid
	}
	// Scope every source before pagination, including names and entry bindings.
	db := s.db.WithContext(ctx)
	rows := []SetupSummary{}
	e = db.Table("(?) AS setups", setupQuery(db, d)).
		Select("setups.*, sites.title AS site_title, apps.title AS application_title, apps.entry_id").
		Joins("JOIN (?) AS sites ON sites.id = setups.site_id", scopedResource(db, d, "sites").Select("id,title")).
		Joins("JOIN (?) AS apps ON apps.id = setups.application_id AND apps.site_id = setups.site_id", scopedResource(db, d, "applications").Select("id,site_id,title,entry_id")).
		Joins("JOIN (?) AS agents ON agents.id = setups.agent_id AND agents.site_id = setups.site_id", scopedResource(db, d, "agents").Select("id,site_id")).
		Order("setups.created_at DESC,setups.id").Limit(limit).Offset(offset).Find(&rows).Error
	return rows, e
}
func (s *Service) CreateSetup(ctx context.Context, tenant string, input SetupInput) (SetupView, error) {
	var out SetupView
	keys := append(append([]string{}, setupReadKeys...), "tunnel.applications.create")
	if input.SiteID == "" {
		keys = append(keys, "tunnel.sites.create")
	}
	if input.AgentID == "" {
		keys = append(keys, "tunnel.agents.create")
	}
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		d, e := setupDecision(ctx, tx, tenant, keys)
		if e != nil {
			return e
		}
		if !validID(input.RequestID) || (s.options.Suffix == "" && (!validID(input.EntryID) || input.Slug != "")) || (s.options.Suffix != "" && input.EntryID != "") || (input.SiteID == "" && (input.ParentVersion != 0 || input.AgentID != "" || input.AgentVersion != 0)) || (input.SiteID != "" && (!validID(input.SiteID) || input.ParentVersion < 1)) || (input.AgentID != "" && (!validID(input.AgentID) || input.AgentVersion < 1)) || (input.AgentID == "" && input.AgentVersion != 0) {
			return ErrInvalid
		}
		input.Title, e = title(input.Title)
		if e != nil {
			return e
		}
		// Serialize this actor's creates before checking request or capacity. The same
		// lock is used by existing owner quotas; SQLite serializes its write tx.
		if e = lockOwnerQuota(tx, d.Principal().Subject); e != nil {
			return e
		}
		var previous Setup
		found := setupQuery(tx, d).Where("owner_id = ? AND request_id = ?", d.Principal().Subject, input.RequestID).Take(&previous).Error
		if found == nil {
			if previous.InputHash != digestJSON(input) {
				return ErrConflict
			}
			out, e = s.setupView(ctx, tx, d, previous)
			if e != nil {
				return ErrConflict
			}
			out.Replayed = true
			return nil
		}
		if !errors.Is(found, gorm.ErrRecordNotFound) {
			return found
		}
		var entry Entry
		var entryID *string
		var slug string
		if s.options.Suffix != "" {
			slug, entry.PublicHost, e = s.allocateHost(tx, input.Slug, input.Title)
			if e != nil {
				return e
			}
		} else {
			if e = lockEntryQuota(tx, input.EntryID); e != nil {
				return e
			}
			entry, e = s.entry(ctx, tx, input.EntryID)
			if e != nil {
				return e
			}
			entryID = &entry.ID
		}
		target, e := s.applicationTarget(ApplicationInput{PublicHost: entry.PublicHost, TargetURL: input.TargetURL})
		if e != nil {
			return e
		}
		var occupied int64
		q := tx.Model(&Application{}).Where("public_hostname = ? AND deleted = ?", target.public.Hostname(), false)
		if entry.Profile == sharedProfile {
			if !entry.allows(tenant, input.SiteID, input.TargetURL) {
				return ErrForbidden
			}
			q = q.Where("shared = ? OR tenant_id = ?", false, tenant)
		}
		if e = q.Count(&occupied).Error; e != nil {
			return e
		}
		if occupied != 0 {
			return ErrConflict
		}
		var site Site
		if input.SiteID == "" {
			site = Site{Record: newRecord(d, input.Title, true)}
			site.TenantID = tenant
			if e = tx.Create(&site).Error; e != nil {
				return e
			}
			if e = writeAudit(tx, tenant, d.Principal().Subject, "sites.create", site.ID); e != nil {
				return e
			}
		} else {
			site, e = lockParent(tx, d, input.SiteID, input.ParentVersion, true)
			if e != nil {
				return e
			}
		}
		var agent Agent
		if input.AgentID == "" {
			var n int64
			if e = tx.Model(&Agent{}).Where("site_id = ? AND deleted = ?", site.ID, false).Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				return ErrConflict
			}
			agent = Agent{Record: newRecord(d, input.Title, true), SiteID: site.ID, Generation: 1}
			agent.TenantID = tenant
			if e = tx.Create(&agent).Error; e != nil {
				return e
			}
			if e = writeAudit(tx, tenant, d.Principal().Subject, "agents.create", agent.ID); e != nil {
				return e
			}
		} else {
			if e = scopedResource(tx, d, "agents").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND site_id = ?", input.AgentID, site.ID).Take(&agent).Error; e != nil {
				return notFound(e)
			}
			if !agent.Enabled || agent.Version != input.AgentVersion {
				return ErrConflict
			}
		}
		var count int64
		if e = tx.Model(&Application{}).Where("site_id = ? AND deleted = ?", site.ID, false).Count(&count).Error; e != nil {
			return e
		}
		if count >= agentmeta.MaxTargets {
			return ErrCapacity
		}
		app := Application{Slug: slug, Shared: entry.Profile == sharedProfile, Record: newRecord(d, input.Title, true), SiteID: site.ID, PublicHost: entry.PublicHost, PublicHostname: target.public.Hostname(), TargetURL: input.TargetURL, EntryID: entryID}
		app.TenantID = tenant
		if e = tx.Create(&app).Error; e != nil {
			return e
		}
		if e = advanceSiteSafety(tx, site.ID); e != nil {
			return e
		}
		site.SafetyRevision++
		if e = writeAudit(tx, tenant, d.Principal().Subject, "applications.create", app.ID); e != nil {
			return e
		}
		now := time.Now().UTC()
		setup := Setup{ID: uuid.NewString(), TenantID: tenant, OwnerID: d.Principal().Subject, RequestID: input.RequestID, InputHash: digestJSON(input), SiteID: site.ID, AgentID: agent.ID, ApplicationID: app.ID, Version: 1, CreatedAt: now, UpdatedAt: now}
		if e = tx.Create(&setup).Error; e != nil {
			return e
		}
		if e = writeAudit(tx, tenant, d.Principal().Subject, "setups.create", setup.ID); e != nil {
			return e
		}
		out = SetupView{Setup: setup, Site: site, Agent: agent, Application: app, NextStep: s.setupNextStep(agent)}
		return nil
	})
	if err != nil {
		return SetupView{}, err
	}
	if !out.Replayed && s.options.OnChange != nil {
		s.options.OnChange(Change{Resource: "applications", ID: out.Application.ID, SiteID: out.Site.ID, SafetyRevision: out.Site.SafetyRevision})
	}
	return out, nil
}
func (s *Service) UpdateSetup(ctx context.Context, tenant, id string, input SetupEdit) (SetupView, error) {
	var out SetupView
	var changed Change
	err := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		d, e := setupDecision(ctx, tx, tenant, append(append([]string{}, setupReadKeys...), "tunnel.applications.update"))
		if e != nil {
			return e
		}
		if input.Version < 1 || input.ApplicationVersion < 1 {
			return ErrInvalid
		}
		var row Setup
		if e = setupQuery(tx, d).Where("id = ?", id).Take(&row).Error; e != nil {
			return notFound(e)
		}
		// Parent first, same order as all other resource writes.
		if _, e = lockParent(tx, d, row.SiteID, 0, true); e != nil {
			return e
		}
		if e = setupQuery(tx, d).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&row).Error; e != nil {
			return notFound(e)
		}
		if row.Version != input.Version {
			return ErrConflict
		}
		view, e := s.setupView(ctx, tx, d, row)
		if e != nil {
			return e
		}
		app := view.Application
		if app.Version != input.ApplicationVersion {
			return ErrConflict
		}
		clean, e := title(input.Title)
		if e != nil {
			return e
		}
		if _, e = s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: input.TargetURL}); e != nil {
			return e
		}
		if app.EntryID == nil && !s.managed(app) {
			return ErrConflict
		}
		if app.Shared && input.TargetURL != app.TargetURL {
			return ErrConflict
		}
		if app.EntryID != nil {
			if _, e = s.entry(ctx, tx, *app.EntryID); e != nil {
				return e
			}
		}
		displayOnly := app.TargetURL == input.TargetURL
		values := map[string]any{"title": clean, "target_url": input.TargetURL}
		if !displayOnly {
			if app.RoutingRevision == int64(math.MaxInt64) {
				return ErrConflict
			}
			values["routing_revision"] = app.RoutingRevision + 1
			if e = advanceSiteSafety(tx, app.SiteID); e != nil {
				return e
			}
		}
		if e = updateRecord(tx, d, "applications", app.Record, values); e != nil {
			return e
		}
		update := setupQuery(tx, d).Where("id = ? AND version = ?", row.ID, row.Version).Updates(map[string]any{"version": row.Version + 1, "updated_at": time.Now().UTC()})
		if update.Error != nil {
			return update.Error
		}
		if update.RowsAffected != 1 {
			return ErrConflict
		}
		if e = writeAudit(tx, tenant, d.Principal().Subject, "applications.update", app.ID); e != nil {
			return e
		}
		if e = writeAudit(tx, tenant, d.Principal().Subject, "setups.update", id); e != nil {
			return e
		}
		if e = setupQuery(tx, d).Where("id = ?", row.ID).Take(&row).Error; e != nil {
			return e
		}
		out, e = s.setupView(ctx, tx, d, row)
		changed = Change{Resource: "applications", ID: app.ID, SiteID: app.SiteID, Version: app.Version, DisplayOnly: displayOnly, SafetyRevision: out.Site.SafetyRevision}
		return e
	})
	if err != nil {
		return SetupView{}, err
	}
	if s.options.OnChange != nil {
		s.options.OnChange(changed)
	}
	return out, nil
}
