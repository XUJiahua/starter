package tunnel

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"gorm.io/gorm"
)

const sharedProfile = "example-shared-v1"

type SharedProfile struct {
	ScriptSHA256 string        `json:"scriptSHA256"`
	Adapter      string        `json:"adapter"`
	Build        string        `json:"build"`
	Routes       []SharedRoute `json:"routes"`
	OIDCIssuer   string        `json:"oidcIssuer,omitempty"`
}
type SharedRoute struct {
	Tenant       string `json:"tenant"`
	SiteID       string `json:"siteId"`
	TargetURL    string `json:"targetURL"`
	OIDCClientID string `json:"oidcClientId,omitempty"`
}

func (v EntryDefinition) profile() string {
	if v.Shared == nil {
		return "website-independent"
	}
	return sharedProfile
}
func (v EntryDefinition) routes() string {
	if v.Shared == nil {
		return ""
	}
	data, _ := json.Marshal(v.Shared)
	return string(data)
}
func (v EntryDefinition) validProfile(console string) bool {
	p := v.Shared
	if p == nil {
		return true
	}
	_, digestErr := hex.DecodeString(p.Build)
	if p.ScriptSHA256 != issuesScriptHash || p.Adapter != sharedProfile || len(p.Build) != 64 || digestErr != nil || p.Build != strings.ToLower(p.Build) || len(p.Routes) == 0 || len(p.Routes) > 32 || len(v.routes()) > 16384 {
		return false
	}
	seen := map[string]bool{}
	clients := map[string]bool{}
	if p.OIDCIssuer != "" && !validSharedIssuer(p.OIDCIssuer, v.PublicHost, console) {
		return false
	}
	for _, r := range p.Routes {
		if !access.ValidTenant(r.Tenant) || seen[r.Tenant] || !validID(r.SiteID) {
			return false
		}
		if _, err := ValidateTarget("https://"+v.PublicHost, r.TargetURL, console, []string{v.PublicHost}); err != nil {
			return false
		}
		seen[r.Tenant] = true
		if p.OIDCIssuer == "" {
			if r.OIDCClientID != "" {
				return false
			}
		} else {
			if !validSharedClient(r.OIDCClientID) || clients[r.OIDCClientID] {
				return false
			}
			clients[r.OIDCClientID] = true
		}
	}
	return true
}
func (s *Service) trustedEntry(e Entry) bool {
	pin, configured := s.options.SharedEntryDigests[e.PublicHost]
	if !configured {
		return e.Profile == "website-independent" && e.Routes == ""
	}
	v := EntryDefinition{ID: e.ID, PublicHost: e.PublicHost}
	return e.Profile == sharedProfile && json.Unmarshal([]byte(e.Routes), &v.Shared) == nil && v.Shared != nil && v.routes() == e.Routes && v.validProfile(s.options.ConsoleURL) && pin == digestJSON(v)
}
func (e Entry) allows(tenant, site, target string) bool {
	var p SharedProfile
	if json.Unmarshal([]byte(e.Routes), &p) != nil {
		return false
	}
	for _, r := range p.Routes {
		if r.Tenant == tenant && r.SiteID == site && r.TargetURL == target {
			return true
		}
	}
	return false
}
func (s *Service) entryAdmitted(tx *gorm.DB, app Application) error {
	if s.options.Suffix != "" || app.Slug != "" {
		if !s.managed(app) {
			return ErrForbidden
		}
		return nil
	}
	_, shared := s.options.SharedEntryDigests[app.PublicHost]
	if app.Shared != shared {
		return ErrForbidden
	}
	if app.EntryID == nil {
		if shared {
			return ErrForbidden
		}
		return nil
	}
	var entry Entry
	if err := tx.Where("id = ? AND public_host = ? AND enabled = ?", *app.EntryID, app.PublicHost, true).Take(&entry).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrForbidden
		}
		return err
	}
	if !s.trustedEntry(entry) || shared && !entry.allows(app.TenantID, app.SiteID, app.TargetURL) {
		return ErrForbidden
	}
	return nil
}

// Pins are operator input. Refuse a missing or mismatched registration and
// any legacy row occupying an approved shared cookie hostname.
func (s *Service) checkSharedEntries(ctx context.Context, profiles map[string]SharedProfile) error {
	db := s.db.WithContext(ctx)
	var rows []Entry
	if err := db.Where("enabled = ? AND profile = ?", true, sharedProfile).Limit(257).Find(&rows).Error; err != nil {
		return err
	}
	if len(rows) != len(s.options.SharedEntryDigests) || len(rows) > 256 {
		return ErrConflict
	}
	for _, row := range rows {
		if !s.trustedEntry(row) || row.PublicHostname != hostname(row.PublicHost) {
			return ErrConflict
		}
		if profiles != nil {
			var profile SharedProfile
			if err := json.Unmarshal([]byte(row.Routes), &profile); err != nil {
				return ErrConflict
			}
			profiles[row.PublicHost] = profile
		}
		var conflicts int64
		if err := db.Model(&Application{}).Where("public_hostname = ? AND deleted = ? AND (shared = ? OR entry_id <> ? OR public_host <> ?)", row.PublicHostname, false, false, row.ID, row.PublicHost).Count(&conflicts).Error; err != nil {
			return err
		}
		if conflicts != 0 {
			return ErrConflict
		}
	}
	return nil
}
