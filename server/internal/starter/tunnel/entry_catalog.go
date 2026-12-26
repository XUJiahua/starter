package tunnel

import (
	"context"
	"math"
	"sort"

	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"gorm.io/gorm"
)

type EntryDefinition struct {
	Shared     *SharedProfile `json:"shared,omitempty"`
	ID         string         `json:"id"`
	PublicHost string         `json:"publicHost"`
}
type EntryMapping struct {
	ApplicationID      string `json:"applicationId"`
	ApplicationVersion int64  `json:"applicationVersion"`
	EntryID            string `json:"entryId"`
}
type EntryCatalog struct {
	ConsoleURL string            `json:"consoleURL"`
	Entries    []EntryDefinition `json:"entries"`
	Mappings   []EntryMapping    `json:"mappings"`
}
type EntryPlan struct {
	SharedEntryDigests map[string]string `json:"sharedEntryDigests,omitempty"`
	Format             string            `json:"format"`
	SHA256             string            `json:"sha256"`
	Entries            int               `json:"entries"`
	Mappings           int               `json:"mappings"`
	Applications       int               `json:"applications"`
}
type entrySnapshot struct {
	Entries      []Entry
	Applications []Application
}

func normalizeCatalog(c EntryCatalog) (EntryCatalog, error) {
	if len(c.Entries) > tunneldomain.MaxCatalogHosts || len(c.Mappings) > 256 {
		return EntryCatalog{}, ErrInvalid
	}
	c.Entries = append([]EntryDefinition{}, c.Entries...)
	c.Mappings = append([]EntryMapping{}, c.Mappings...)
	entries, hosts, apps := map[string]bool{}, map[string]bool{}, map[string]bool{}
	// Validate the console even for an empty catalogue. It is operator input,
	// never browser authority; runtime still enforces its own exact allowlist.
	u, e := originURL(c.ConsoleURL)
	if e != nil || u.Scheme != "https" {
		return EntryCatalog{}, ErrInvalid
	}
	for i, v := range c.Entries {
		// Bind the reviewed static inventory to the plan, stored routes and
		// operator pin. Replacing the asset invalidates old approvals and pages.
		if v.Shared != nil && v.Shared.ScriptSHA256 == "" {
			profile := *v.Shared
			profile.ScriptSHA256 = issuesScriptHash
			v.Shared = &profile
			c.Entries[i] = v
		}
		target, e := ValidateTarget("https://"+v.PublicHost, "http://127.0.0.1:1", c.ConsoleURL, []string{v.PublicHost})
		if e != nil || !v.validProfile(c.ConsoleURL) || !validID(v.ID) || entries[v.ID] || hosts[target.public.Hostname()] {
			return EntryCatalog{}, ErrInvalid
		}
		entries[v.ID] = true
		hosts[target.public.Hostname()] = true
	}
	for _, m := range c.Mappings {
		if !validID(m.ApplicationID) || m.ApplicationVersion < 1 || !entries[m.EntryID] || apps[m.ApplicationID] {
			return EntryCatalog{}, ErrInvalid
		}
		apps[m.ApplicationID] = true
	}
	sort.Slice(c.Entries, func(i, j int) bool { return c.Entries[i].ID < c.Entries[j].ID })
	sort.Slice(c.Mappings, func(i, j int) bool { return c.Mappings[i].ApplicationID < c.Mappings[j].ApplicationID })
	return c, nil
}
func cataloguePlan(ctx context.Context, db *gorm.DB, input EntryCatalog) (EntryPlan, entrySnapshot, EntryCatalog, error) {
	c, e := normalizeCatalog(input)
	if e != nil {
		return EntryPlan{}, entrySnapshot{}, c, e
	}
	var configured int64
	if err := db.WithContext(ctx).Table("starter_platform_modules").Where("module='tunnel' AND domain_suffix<>''").Count(&configured).Error; err != nil {
		return EntryPlan{}, entrySnapshot{}, c, err
	}
	if configured != 0 {
		return EntryPlan{}, entrySnapshot{}, c, ErrConflict
	}
	state := entrySnapshot{Entries: []Entry{}, Applications: []Application{}}
	if e = db.WithContext(ctx).Order("id").Limit(257).Find(&state.Entries).Error; e != nil {
		return EntryPlan{}, state, c, e
	}
	if e = db.WithContext(ctx).Order("id").Limit(4097).Find(&state.Applications).Error; e != nil {
		return EntryPlan{}, state, c, e
	}
	if len(state.Entries) > 256 || len(state.Applications) > 4096 {
		return EntryPlan{}, state, c, ErrCapacity
	}
	byID := map[string]EntryDefinition{}
	old := map[string]Entry{}
	mappings := map[string]EntryMapping{}
	for _, v := range c.Entries {
		byID[v.ID] = v
	}
	retained := len(byID)
	for _, v := range state.Entries {
		old[v.ID] = v
		if _, active := byID[v.ID]; !active {
			retained++
		}
	}
	// Disabled rows remain reserved. Never approve a plan that makes
	// the next snapshot unreadable.
	if retained > 256 {
		return EntryPlan{}, state, c, ErrCapacity
	}
	for _, m := range c.Mappings {
		mappings[m.ApplicationID] = m
	}
	for _, v := range c.Entries {
		if previous, ok := old[v.ID]; ok && (previous.PublicHost != v.PublicHost || previous.Profile != v.profile()) {
			return EntryPlan{}, state, c, ErrConflict
		}
		for _, previous := range state.Entries {
			if previous.ID != v.ID && previous.PublicHostname == hostname(v.PublicHost) {
				return EntryPlan{}, state, c, ErrConflict
			}
		}
	}
	matched := 0
	for _, app := range state.Applications {
		if !app.Deleted && app.Shared && app.EntryID != nil {
			if v, exists := byID[*app.EntryID]; exists && !(Entry{Routes: v.routes()}).allows(app.TenantID, app.SiteID, app.TargetURL) {
				return EntryPlan{}, state, c, ErrConflict
			}
		}
		m, has := mappings[app.ID]
		if !app.Deleted && app.EntryID == nil && !has {
			return EntryPlan{}, state, c, ErrConflict
		}
		if !has {
			continue
		}
		matched++
		entry := byID[m.EntryID]
		if entry.Shared != nil || app.Deleted || app.Version != m.ApplicationVersion || app.PublicHost != entry.PublicHost || (app.EntryID != nil && *app.EntryID != entry.ID) {
			return EntryPlan{}, state, c, ErrConflict
		}
	}
	if matched != len(c.Mappings) {
		return EntryPlan{}, state, c, ErrConflict
	}
	// HTTP JSON intentionally hides deleted/derived columns. An offline plan
	// must still bind those columns rather than hashing that presentation DTO.
	type appState struct {
		Value    Application
		Deleted  bool
		Hostname string
	}
	type entryState struct {
		Routes   string
		Value    Entry
		Hostname string
	}
	appsState := make([]appState, 0, len(state.Applications))
	entriesState := make([]entryState, 0, len(state.Entries))
	for _, v := range state.Applications {
		appsState = append(appsState, appState{v, v.Deleted, v.PublicHostname})
	}
	for _, v := range state.Entries {
		entriesState = append(entriesState, entryState{v.Routes, v, v.PublicHostname})
	}
	hash := digestJSON(struct {
		Catalog      EntryCatalog
		Entries      []entryState
		Applications []appState
	}{c, entriesState, appsState})
	pins := map[string]string{}
	for _, v := range c.Entries {
		if v.Shared != nil {
			pins[v.PublicHost] = digestJSON(v)
		}
	}
	return EntryPlan{pins, "starter-tunnel-entry-plan/v1", hash, len(c.Entries), len(c.Mappings), len(state.Applications)}, state, c, nil
}
func hostname(authority string) string {
	u, _ := originURL("https://" + authority)
	return u.Hostname()
}

// PlanEntries reads one snapshot. It never maps, enables, seeds or changes trust.
func PlanEntries(ctx context.Context, db *gorm.DB, c EntryCatalog) (EntryPlan, error) {
	var out EntryPlan
	e := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if e := tx.Exec("SET TRANSACTION ISOLATION LEVEL REPEATABLE READ READ ONLY").Error; e != nil {
				return e
			}
		}
		var err error
		out, _, _, err = cataloguePlan(ctx, tx, c)
		return err
	})
	return out, e
}

// ApplyEntries is an explicit offline operator operation. Nothing calls it from
// HTTP/startup; the runtime role must have SELECT only on the catalogue.
func ApplyEntries(ctx context.Context, db *gorm.DB, input EntryCatalog, expected string, ackStopped bool) (EntryPlan, error) {
	if !ackStopped || len(expected) != 64 {
		return EntryPlan{}, ErrInvalid
	}
	var out EntryPlan
	e := db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if tx.Dialector.Name() == "postgres" {
			if e := tx.Exec("LOCK TABLE starter_tunnel_entries, starter_tunnel_sites, starter_tunnel_agents, starter_tunnel_applications, starter_tunnel_setups, starter_tunnel_tickets, starter_tunnel_logout_pending, starter_tunnel_sessions IN ACCESS EXCLUSIVE MODE").Error; e != nil {
				return e
			}
		}
		plan, state, c, e := cataloguePlan(ctx, tx, input)
		if e != nil {
			return e
		}
		if plan.SHA256 != expected {
			return ErrConflict
		}
		wanted := map[string]EntryDefinition{}
		old := map[string]Entry{}
		for _, v := range c.Entries {
			wanted[v.ID] = v
		}
		for _, v := range state.Entries {
			old[v.ID] = v
		}
		changed := map[string]bool{}
		for _, v := range state.Entries {
			if _, ok := wanted[v.ID]; !ok && v.Enabled {
				if e = tx.Model(&Entry{}).Where("id = ? AND version = ?", v.ID, v.Version).Updates(map[string]any{"enabled": false, "version": v.Version + 1}).Error; e != nil {
					return e
				}
				changed[v.ID] = true
			}
		}
		for _, v := range c.Entries {
			prior, exists := old[v.ID]
			if !exists {
				if e = tx.Create(&Entry{ID: v.ID, PublicHost: v.PublicHost, PublicHostname: hostname(v.PublicHost), BaseProfile: "website-independent", Profile: v.profile(), Routes: v.routes(), Enabled: true, Version: 1}).Error; e != nil {
					return e
				}
			} else if !prior.Enabled || prior.Routes != v.routes() {
				if e = tx.Model(&Entry{}).Where("id = ? AND version = ?", v.ID, prior.Version).Updates(map[string]any{"enabled": true, "routes": v.routes(), "version": prior.Version + 1}).Error; e != nil {
					return e
				}
				changed[v.ID] = true
			}
		}
		affected := []string{}
		touchedSites := map[string]bool{}
		for _, m := range c.Mappings {
			for _, app := range state.Applications {
				if app.ID == m.ApplicationID && app.EntryID == nil {
					if app.RoutingRevision == math.MaxInt64 || app.Version == math.MaxInt64 {
						return ErrConflict
					}
					r := tx.Model(&Application{}).Where("id = ? AND version = ?", app.ID, app.Version).Updates(map[string]any{"entry_id": m.EntryID, "version": app.Version + 1, "routing_revision": app.RoutingRevision + 1})
					if r.Error != nil {
						return r.Error
					}
					if r.RowsAffected != 1 {
						return ErrConflict
					}
					affected = append(affected, app.ID)
					touchedSites[app.SiteID] = true
				}
			}
		}
		for _, app := range state.Applications {
			if !app.Deleted && app.EntryID != nil && changed[*app.EntryID] {
				if app.RoutingRevision == math.MaxInt64 || app.Version == math.MaxInt64 {
					return ErrConflict
				}
				r := tx.Model(&Application{}).Where("id = ? AND version = ?", app.ID, app.Version).Updates(map[string]any{"version": app.Version + 1, "routing_revision": app.RoutingRevision + 1})
				if r.Error != nil {
					return r.Error
				}
				if r.RowsAffected != 1 {
					return ErrConflict
				}
				affected = append(affected, app.ID)
				touchedSites[app.SiteID] = true
			}
		}
		for site := range touchedSites {
			if e = advanceSiteSafety(tx, site); e != nil {
				return e
			}
		}
		if len(affected) > 0 {
			if e = tx.Where("application_id IN ?", affected).Delete(&ticket{}).Error; e != nil {
				return e
			}
			if e = tx.Where("application_id IN ?", affected).Delete(&gatewaySession{}).Error; e != nil {
				return e
			}
		}
		if e = writeAudit(tx, "", "operator:starterctl", "entries.apply", plan.SHA256); e != nil {
			return e
		}
		out = plan
		return nil
	})
	if e != nil {
		return EntryPlan{}, e
	}
	return out, nil
}

// Legacy callers may still select a host from the operator's original runtime
// allowlist. Once registered, that host cannot bypass catalogue enablement.
func resolveEntry(tx *gorm.DB, host string, previous *string) (*string, error) {
	var rows []Entry
	if e := tx.Where("public_hostname = ?", hostname(host)).Limit(1).Find(&rows).Error; e != nil {
		return nil, e
	}
	if len(rows) == 0 {
		if previous != nil {
			return nil, ErrConflict
		}
		return nil, nil
	}
	v := rows[0]
	if !v.Enabled || v.PublicHost != host || v.Profile != "website-independent" {
		return nil, ErrConflict
	}
	return &v.ID, nil
}
