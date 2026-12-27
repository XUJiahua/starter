// Package tunneldomain defines the boundary between a console and its
// independently hosted, single-label application origins.
package tunneldomain

import (
	"net"
	"net/url"
	"regexp"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"golang.org/x/net/publicsuffix"
)

var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")
var managed = regexp.MustCompile("^([a-z0-9]([a-z0-9-]{0,44}[a-z0-9])?)-[a-f0-9]{16}$")

const MaxSlug = 46

// MaxCatalogHosts bounds the active, operator-reviewed exact host set.
const MaxCatalogHosts = 64

func ValidSlug(s string) bool {
	return len(s) <= MaxSlug && label.MatchString(s) && !strings.HasPrefix(s, "xn--")
}

func Reserved(s string) bool {
	switch s {
	case "www", "api", "console", "admin", "gateway", "starter", "login", "auth", "mail", "localhost", "static", "assets", "control", "check":
		return true
	}
	return false
}

// Validate leaves enough space for a full 63-byte label. An offline draft
// without a console must be revalidated in the actual runtime before use.
func Validate(suffix, console string) error {
	invalid := access.Because("domain_invalid", access.ErrInvalid)
	if len(suffix) > 189 || net.ParseIP(suffix) != nil {
		return invalid
	}
	parts := strings.Split(suffix, ".")
	for _, s := range parts {
		if !label.MatchString(s) {
			return invalid
		}
	}
	if last := parts[len(parts)-1]; len(last) < 2 || last[0] < 'a' {
		return invalid
	}
	domain, err := publicsuffix.EffectiveTLDPlusOne(suffix)
	if err != nil {
		return invalid
	}
	if console == "" {
		return nil
	}
	u, err := url.Parse(console)
	if err != nil || u.Hostname() == "" {
		return invalid
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if net.ParseIP(host) != nil || host == "localhost" {
		return nil
	}
	site, err := publicsuffix.EffectiveTLDPlusOne(host)
	if err != nil || site == domain || host == suffix || strings.HasSuffix(host, "."+suffix) || strings.HasSuffix(suffix, "."+host) {
		return access.Because("domain_console", access.ErrInvalid)
	}
	return nil
}

// Slug matches one canonical authority only. No alias, :port, trailing dot,
// unqualified slug or nested subdomain is routable.
func Slug(host, suffix string) string {
	if suffix == "" || !strings.HasSuffix(host, "."+suffix) {
		return ""
	}
	match := managed.FindStringSubmatch(strings.TrimSuffix(host, "."+suffix))
	if match == nil || Reserved(match[1]) || !ValidSlug(match[1]) {
		return ""
	}
	return match[1]
}
