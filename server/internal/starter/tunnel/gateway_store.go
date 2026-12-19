package tunnel

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var ErrGatewayAuthentication = errors.New("gateway session rejected")

type Launch struct {
	EntryURL  string    `json:"entryURL"`
	ExpiresAt time.Time `json:"expiresAt"`
}

// GatewayGrant is private runtime state, never an HTTP response or log payload.
// Reference must be verified by the trusted runtime before authorizing its owner.
type GatewayGrant struct {
	Application Application
	Reference   SessionReference
	OwnerID     string
	ExpiresAt   time.Time
}

func validReference(ref SessionReference) bool {
	if ref.Kind != "oidc" && ref.Kind != "local" || len(ref.Reference) != 64 || !ref.ExpiresAt.After(time.Now().UTC()) || ref.ExpiresAt.After(time.Now().UTC().Add(24*time.Hour)) {
		return false
	}
	for _, c := range ref.Reference {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return ref.Cipher == ""
}
func minTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}
func authorizedApplication(ctx context.Context, db *gorm.DB, tenant, id, action string, lock bool) (Application, access.Decision, error) {
	if action != "connect" && action != "probe" && action != "diagnostics" {
		return Application{}, access.Decision{}, ErrInvalid
	}
	d, e := permission(ctx, db, tenant, "applications", action)
	if e != nil {
		return Application{}, d, e
	}
	var row Application
	q := scopedResource(db, d, "applications").Where("id = ? AND enabled = ?", id, true)
	if lock {
		var child struct{ SiteID string }
		if e = q.Select("site_id").Take(&child).Error; e != nil {
			return row, d, notFound(e)
		}
		if _, e = lockParent(db, d, child.SiteID, 0, true); e != nil {
			return row, d, e
		}
		q = scopedResource(db, d, "applications").Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ? AND enabled = ?", id, true)
	}
	if e = q.Take(&row).Error; e != nil {
		return row, d, notFound(e)
	}
	if !lock {
		var site Site
		if e = scopedResource(db, d, "sites").Where("id = ? AND enabled = ?", row.SiteID, true).Take(&site).Error; e != nil {
			return row, d, notFound(e)
		}
	}
	if e = entryAdmitted(db, row); e != nil {
		return row, d, e
	}
	return row, d, nil
}
func (s *Service) ApplicationAccess(ctx context.Context, tenant, id, action string) (Application, error) {
	row, _, e := authorizedApplication(ctx, s.db.WithContext(ctx), tenant, id, action, false)
	return row, e
}
func (s *Service) Launch(ctx context.Context, tenant, id string, version int64, ref SessionReference) (Launch, error) {
	if !validReference(ref) || version < 1 {
		return Launch{}, ErrInvalid
	}
	token, e := randomToken()
	if e != nil {
		return Launch{}, e
	}
	var result Launch
	e = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, e := identity.FromContext(ctx)
		if e != nil {
			return e
		}
		if e = lockOwnerQuota(tx, p.Subject); e != nil {
			return e
		}
		app, d, e := authorizedApplication(ctx, tx, tenant, id, "connect", true)
		if e != nil {
			return e
		}
		if app.Version != version {
			return ErrConflict
		}
		if _, e = s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL}); e != nil {
			return e
		}
		var pending int64
		if e = tx.Model(&ticket{}).Where("owner_id = ? AND consumed = ? AND expires_at > ?", d.Principal().Subject, false, time.Now().UTC()).Count(&pending).Error; e != nil {
			return e
		}
		if pending >= 16 {
			return ErrCapacity
		}
		now := time.Now().UTC()
		expiry := minTime(now.Add(30*time.Second), ref.ExpiresAt)
		row := ticket{TokenHash: tokenHash("entry", token), TenantID: tenant, OwnerID: d.Principal().Subject, ApplicationID: id, ApplicationVersion: app.RoutingRevision, PublicHost: app.PublicHost, SessionKind: ref.Kind, SessionReference: ref.Reference, SessionCipher: ref.Cipher, SessionExpiresAt: ref.ExpiresAt, ExpiresAt: expiry, CreatedAt: now}
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		if e = writeAudit(tx, tenant, d.Principal().Subject, "applications.launch", id); e != nil {
			return e
		}
		result = Launch{EntryURL: "https://" + app.PublicHost + "/_starter/entry?ticket=" + url.QueryEscape(token), ExpiresAt: expiry}
		return nil
	})
	if e != nil {
		return Launch{}, e
	}
	return result, nil
}
func gatewayError(e error) error {
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return ErrGatewayAuthentication
	}
	return e
}
func referenceFromTicket(row ticket) SessionReference {
	return SessionReference{Kind: row.SessionKind, Reference: row.SessionReference, Cipher: row.SessionCipher, ExpiresAt: row.SessionExpiresAt}
}
func referenceFromSession(row gatewaySession) SessionReference {
	return SessionReference{Kind: row.SessionKind, Reference: row.SessionReference, Cipher: row.SessionCipher, ExpiresAt: row.SessionExpiresAt}
}

// EntryReference exposes only an opaque server-side reference to the trusted
// authentication adapter. A matching string never creates a local Principal.
func (s *Service) EntryReference(ctx context.Context, token, host string) (SessionReference, error) {
	if !validToken(token) {
		return SessionReference{}, ErrGatewayAuthentication
	}
	var row ticket
	e := s.db.WithContext(ctx).Where("token_hash = ? AND public_host = ? AND consumed = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("entry", token), host, false, time.Now().UTC(), time.Now().UTC()).Take(&row).Error
	if e != nil {
		return SessionReference{}, gatewayError(e)
	}
	return referenceFromTicket(row), nil
}
func (s *Service) ConsumeEntry(ctx context.Context, token, host string) (string, error) {
	if !validToken(token) {
		return "", ErrGatewayAuthentication
	}
	p, e := identity.FromContext(ctx)
	if e != nil {
		return "", e
	}
	secret, e := randomToken()
	if e != nil {
		return "", e
	}
	e = s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if e := lockOwnerQuota(tx, p.Subject); e != nil {
			return e
		}
		// Read ancestry first; lock order agrees with resource mutations (site, app,
		// ticket). Ticket fields are immutable; consume is the only allowed mutation.
		var row ticket
		if e := tx.Where("token_hash = ? AND public_host = ? AND owner_id = ? AND consumed = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("entry", token), host, p.Subject, false, time.Now().UTC(), time.Now().UTC()).Take(&row).Error; e != nil {
			return gatewayError(e)
		}
		app, _, e := authorizedApplication(ctx, tx, row.TenantID, row.ApplicationID, "connect", true)
		if e != nil {
			return e
		}
		if app.PublicHost != host || app.RoutingRevision != row.ApplicationVersion {
			return ErrGatewayAuthentication
		}
		if e = tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("token_hash = ? AND consumed = ? AND expires_at > ?", row.TokenHash, false, time.Now().UTC()).Take(&row).Error; e != nil {
			return gatewayError(e)
		}
		var active int64
		if e = tx.Model(&gatewaySession{}).Where("owner_id = ? AND expires_at > ?", p.Subject, time.Now().UTC()).Count(&active).Error; e != nil {
			return e
		}
		if active >= 64 {
			return ErrCapacity
		}
		now := time.Now().UTC()
		session := gatewaySession{TokenHash: tokenHash("gateway", secret), TenantID: row.TenantID, OwnerID: row.OwnerID, ApplicationID: row.ApplicationID, ApplicationVersion: row.ApplicationVersion, PublicHost: row.PublicHost, SessionKind: row.SessionKind, SessionReference: row.SessionReference, SessionCipher: row.SessionCipher, SessionExpiresAt: row.SessionExpiresAt, ExpiresAt: minTime(now.Add(15*time.Minute), row.SessionExpiresAt), CreatedAt: now}
		r := tx.Model(&ticket{}).Where("token_hash = ? AND consumed = ? AND expires_at > ?", row.TokenHash, false, now).Update("consumed", true)
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected != 1 {
			return ErrGatewayAuthentication
		}
		if e = tx.Create(&session).Error; e != nil {
			return e
		}
		return writeAudit(tx, row.TenantID, p.Subject, "applications.enter", row.ApplicationID)
	})
	if e != nil {
		return "", e
	}
	return secret, nil
}
func (s *Service) GatewayReference(ctx context.Context, token, host string) (SessionReference, error) {
	if !validToken(token) {
		return SessionReference{}, ErrGatewayAuthentication
	}
	var row gatewaySession
	e := s.db.WithContext(ctx).Where("token_hash = ? AND public_host = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("gateway", token), host, time.Now().UTC(), time.Now().UTC()).Take(&row).Error
	if e != nil {
		return SessionReference{}, gatewayError(e)
	}
	return referenceFromSession(row), nil
}
func (s *Service) AuthorizeGateway(ctx context.Context, token, host string) (GatewayGrant, error) {
	if !validToken(token) {
		return GatewayGrant{}, ErrGatewayAuthentication
	}
	p, e := identity.FromContext(ctx)
	if e != nil {
		return GatewayGrant{}, e
	}
	var row gatewaySession
	if e = s.db.WithContext(ctx).Where("token_hash = ? AND public_host = ? AND owner_id = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("gateway", token), host, p.Subject, time.Now().UTC(), time.Now().UTC()).Take(&row).Error; e != nil {
		return GatewayGrant{}, gatewayError(e)
	}
	app, _, e := authorizedApplication(ctx, s.db.WithContext(ctx), row.TenantID, row.ApplicationID, "connect", false)
	if e != nil {
		return GatewayGrant{}, e
	}
	if app.PublicHost != host || app.RoutingRevision != row.ApplicationVersion {
		return GatewayGrant{}, ErrGatewayAuthentication
	}
	if _, e = s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL}); e != nil {
		return GatewayGrant{}, e
	}
	return GatewayGrant{Application: app, Reference: referenceFromSession(row), OwnerID: row.OwnerID, ExpiresAt: row.ExpiresAt}, nil
}

// LogoutCallbackApplication resolves only the enabled website-independent
// application bound to host for the exact RP-Initiated Logout fixed callback.
// It never authenticates a principal or authorizes connect; the fixed callback
// handler on the app validates its own server-issued state/session binding and
// returns only fixed redirects. This narrow grant lets that callback complete
// local session cleanup after the IdP session/introspection is already inactive.
func (s *Service) LogoutCallbackApplication(ctx context.Context, host string) (Application, error) {
	var app Application
	if host == "" || len(host) > 255 {
		return app, ErrGatewayAuthentication
	}
	if e := s.db.WithContext(ctx).Where("public_host = ? AND enabled = TRUE AND deleted = FALSE", host).Take(&app).Error; e != nil {
		return app, ErrGatewayAuthentication
	}
	if app.PublicHost != host {
		return app, ErrGatewayAuthentication
	}
	var site Site
	if e := s.db.WithContext(ctx).Where("id = ? AND enabled = TRUE AND deleted = FALSE", app.SiteID).Take(&site).Error; e != nil {
		return app, ErrGatewayAuthentication
	}
	if e := entryAdmitted(s.db.WithContext(ctx), app); e != nil {
		return app, ErrGatewayAuthentication
	}
	if _, e := s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL}); e != nil {
		return app, ErrGatewayAuthentication
	}
	return app, nil
}

// The only query-string secret supported by this module is a one-time entry.
// Device registration/runtime credentials and gateway cookies never enter URLs.
func EntryToken(rawURL string) (string, error) {
	u, e := url.Parse(rawURL)
	if e != nil || u.Path != "/_starter/entry" || u.Fragment != "" {
		return "", ErrGatewayAuthentication
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil || len(q) != 1 || len(q["ticket"]) != 1 || !validToken(q.Get("ticket")) || strings.Contains(u.RawQuery, ";") {
		return "", ErrGatewayAuthentication
	}
	return q.Get("ticket"), nil
}
