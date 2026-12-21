package tunnel

import (
	"context"
	"encoding/json"
	"net/url"
	"strings"
)

// This is an operator-approved navigation destination, not a source of user
// identity. Target RPs still validate their own complete OIDC exchange.
type sharedOIDCApproval struct {
	issuer, client, callback, entryDigest string
}

func validSharedClient(value string) bool {
	if len(value) < 1 || len(value) > 128 {
		return false
	}
	for _, c := range value {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.ContainsRune("._:-", c)) {
			return false
		}
	}
	return true
}

func validSharedIssuer(value, businessHost, console string) bool {
	u, err := url.Parse(value)
	if err != nil || len(value) > 512 || u.Scheme != "https" || u.User != nil || u.Host == "" ||
		u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || u.String() != value ||
		u.Host != strings.ToLower(u.Host) || u.Host == businessHost {
		return false
	}
	c, err := url.Parse(console)
	if err != nil || strings.EqualFold(u.Hostname(), c.Hostname()) || strings.EqualFold(u.Hostname(), hostname(businessHost)) {
		return false
	}
	if _, err := originURL("https://" + u.Host); err != nil {
		return false
	}
	// The supported example is Keycloak's fixed business Realm only. This does
	// not grant the gateway a network client or general redirect capability.
	realm := strings.TrimPrefix(u.Path, "/realms/")
	return u.Path == "/realms/"+realm && realm != "master" && validSharedClient(realm)
}

func sharedOIDCCallback(host, site string) string {
	return "https://" + host + "/_starter/oidc/callback/" + site
}

func (s *Service) sharedOIDCApproval(ctx context.Context, app Application) (*sharedOIDCApproval, error) {
	if !app.Shared || app.EntryID == nil {
		return nil, ErrGatewayAuthentication
	}
	var entry Entry
	if err := s.db.WithContext(ctx).Where("id = ? AND public_host = ? AND enabled = ?", *app.EntryID, app.PublicHost, true).Take(&entry).Error; err != nil {
		return nil, err
	}
	if !s.trustedEntry(entry) || !entry.allows(app.TenantID, app.SiteID, app.TargetURL) {
		return nil, ErrGatewayAuthentication
	}
	var profile SharedProfile
	if json.Unmarshal([]byte(entry.Routes), &profile) != nil {
		return nil, ErrGatewayAuthentication
	}
	if profile.OIDCIssuer == "" {
		return nil, nil
	}
	for _, route := range profile.Routes {
		if route.Tenant == app.TenantID && route.SiteID == app.SiteID && route.TargetURL == app.TargetURL {
			return &sharedOIDCApproval{profile.OIDCIssuer, route.OIDCClientID, sharedOIDCCallback(app.PublicHost, app.SiteID), s.options.SharedEntryDigests[app.PublicHost]}, nil
		}
	}
	return nil, ErrGatewayAuthentication
}
