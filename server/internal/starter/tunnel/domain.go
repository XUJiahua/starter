package tunnel

import (
	"crypto/rand"
	"encoding/hex"
	"strings"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"gorm.io/gorm"
)

func (s *Service) managed(a Application) bool {
	return a.Slug != "" && a.EntryID == nil && !a.Shared && a.PublicHostname == a.PublicHost && tunneldomain.Slug(a.PublicHost, s.options.Suffix) == a.Slug
}

// Both write paths already hold the governance lock. This global uniqueness
// check reveals no tenant, owner or application details to the caller.
func (s *Service) allocateHost(tx *gorm.DB, slug, title string) (string, string, error) {
	var active int64
	if err := tx.Table("starter_platform_modules").Where("module='tunnel' AND enabled=TRUE AND domain_suffix=?", s.options.Suffix).Count(&active).Error; err != nil {
		return "", "", err
	}
	if active != 1 {
		return "", "", ErrConflict
	}
	if slug == "" {
		slug = identityadmin.TenantSlug(title)
		if len(slug) > tunneldomain.MaxSlug {
			slug = strings.TrimRight(slug[:tunneldomain.MaxSlug], "-")
		}
	}
	if !tunneldomain.ValidSlug(slug) {
		return "", "", access.Because("slug_invalid", ErrInvalid)
	}
	if tunneldomain.Reserved(slug) {
		return "", "", access.Because("slug_reserved", ErrInvalid)
	}
	console, err := originURL(s.options.ConsoleURL)
	if err != nil {
		return "", "", ErrInvalid
	}
	if slug+"."+s.options.Suffix == console.Hostname() {
		return "", "", access.Because("slug_console", ErrInvalid)
	}
	var occupied, cooling bool
	if err = tx.Raw("SELECT EXISTS(SELECT 1 FROM starter_tunnel_applications WHERE slug=? AND deleted=FALSE)", slug).Scan(&occupied).Error; err != nil {
		return "", "", err
	}
	if occupied {
		return "", "", access.Because("slug_taken", ErrConflict)
	}
	if err = tx.Raw("SELECT EXISTS(SELECT 1 FROM starter_tunnel_applications WHERE slug=? AND deleted=TRUE AND updated_at>?)", slug, time.Now().UTC().Add(-7*24*time.Hour)).Scan(&cooling).Error; err != nil {
		return "", "", err
	}
	if cooling {
		return "", "", access.Because("slug_cooling", ErrConflict)
	}
	var id [8]byte
	rand.Read(id[:])
	return slug, slug + "-" + hex.EncodeToString(id[:]) + "." + s.options.Suffix, nil
}
