package tunnel

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"time"

	"gorm.io/gorm"
)

const logoutCallbackPath = "/api/starter/auth/logout/callback"

func logoutStateHash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

func validLogoutState(raw string) bool {
	if len(raw) != 43 {
		return false
	}
	for _, c := range raw {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func validLogoutConsumeToken(raw string) bool {
	if len(raw) != 64 {
		return false
	}
	for _, c := range raw {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func randomLogoutConsumeToken() (string, error) {
	var raw [32]byte
	if _, e := rand.Read(raw[:]); e != nil {
		return "", e
	}
	return hex.EncodeToString(raw[:]), nil
}

// parseLogoutCallbackState accepts only the gateway's single closed query key
// for the fixed RP-Initiated Logout callback. Invalid/duplicate/extra input is
// rejected before any session/pending lookup or broker dial.
func parseLogoutCallbackState(r *http.Request) (string, error) {
	if r.Method != http.MethodGet || r.URL.Path != logoutCallbackPath || len(r.URL.RawQuery) > 512 || r.URL.Fragment != "" {
		return "", ErrGatewayAuthentication
	}
	q, e := url.ParseQuery(r.URL.RawQuery)
	if e != nil || len(q) != 1 || len(q["state"]) != 1 || !validLogoutState(q["state"][0]) {
		return "", ErrGatewayAuthentication
	}
	return q["state"][0], nil
}

// parseUnifiedLogoutResponse validates the trusted broker-bound app response to
// the exact unified logout initiation request. It accepts only a redirect URL
// whose fixed post_logout_redirect_uri is this same host's callback and whose
// state is an opaque 43-char server-issued value with a bounded future expiry.
func parseUnifiedLogoutResponse(raw []byte, host string, now time.Time) (string, time.Time, bool) {
	var payload struct {
		Data struct {
			RedirectURL string `json:"redirectUrl"`
			ExpiresAt   string `json:"expiresAt"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &payload) != nil || payload.Data.RedirectURL == "" || payload.Data.ExpiresAt == "" {
		return "", time.Time{}, false
	}
	u, e := url.Parse(payload.Data.RedirectURL)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.Fragment != "" || u.User != nil {
		return "", time.Time{}, false
	}
	q := u.Query()
	if len(q) != 3 || len(q["client_id"]) != 1 || q.Get("client_id") == "" || len(q["post_logout_redirect_uri"]) != 1 || len(q["state"]) != 1 {
		return "", time.Time{}, false
	}
	if q.Get("post_logout_redirect_uri") != "https://"+host+logoutCallbackPath || !validLogoutState(q.Get("state")) {
		return "", time.Time{}, false
	}
	expires, e := time.Parse(time.RFC3339Nano, payload.Data.ExpiresAt)
	if e != nil {
		return "", time.Time{}, false
	}
	expires = expires.UTC()
	if !expires.After(now) || expires.After(now.Add(5*time.Minute)) {
		return "", time.Time{}, false
	}
	return q.Get("state"), expires, true
}

func logoutPendingApplication(tx *gorm.DB, session gatewaySession, host string) (Application, error) {
	var app Application
	if e := tx.Where("id=? AND tenant_id=? AND owner_id=? AND public_host=? AND enabled=? AND deleted=?", session.ApplicationID, session.TenantID, session.OwnerID, host, true, false).Take(&app).Error; e != nil {
		return Application{}, ErrGatewayAuthentication
	}
	if app.RoutingRevision != session.ApplicationVersion || app.PublicHost != host {
		return Application{}, ErrGatewayAuthentication
	}
	var site Site
	if e := tx.Where("id=? AND enabled=? AND deleted=?", app.SiteID, true, false).Take(&site).Error; e != nil {
		return Application{}, ErrGatewayAuthentication
	}
	if e := entryAdmitted(tx, app); e != nil {
		return Application{}, ErrGatewayAuthentication
	}
	return app, nil
}

// RecordGatewayLogoutPending stores the one-time gateway/RP logout completion
// context after the gateway authorized and forwarded the exact unified logout
// POST and observed the trusted upstream 200 redirect response. It is bound to
// the existing gateway session, app/routing revision, public host and caller.
func (s *Service) RecordGatewayLogoutPending(ctx context.Context, gatewayToken, host string, app Application, state string, expiresAt time.Time) error {
	if !validToken(gatewayToken) || !validLogoutState(state) || host == "" || app.ID == "" {
		return ErrGatewayAuthentication
	}
	now := time.Now().UTC()
	if !expiresAt.After(now) || expiresAt.After(now.Add(5*time.Minute+time.Second)) {
		return ErrGatewayAuthentication
	}
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var session gatewaySession
		if e := tx.Where("token_hash = ? AND public_host = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("gateway", gatewayToken), host, now, now).Take(&session).Error; e != nil {
			return ErrGatewayAuthentication
		}
		if session.ApplicationID != app.ID || session.ApplicationVersion != app.RoutingRevision || session.PublicHost != host || session.TenantID != app.TenantID || session.OwnerID != app.OwnerID {
			return ErrGatewayAuthentication
		}
		if _, e := logoutPendingApplication(tx, session, host); e != nil {
			return e
		}
		expiry := minTime(expiresAt, now.Add(5*time.Minute))
		expiry = minTime(expiry, session.ExpiresAt)
		expiry = minTime(expiry, session.SessionExpiresAt)
		if !expiry.After(now) {
			return ErrGatewayAuthentication
		}
		if e := tx.Exec("DELETE FROM starter_tunnel_logout_pending WHERE state_hash IN (SELECT state_hash FROM starter_tunnel_logout_pending WHERE expires_at <= ? ORDER BY expires_at LIMIT 100)", now).Error; e != nil {
			return e
		}
		if e := tx.Where("gateway_session_hash = ? AND application_id = ? AND public_host = ? AND consumed_at IS NULL", session.TokenHash, session.ApplicationID, host).Delete(&gatewayLogoutPending{}).Error; e != nil {
			return e
		}
		row := gatewayLogoutPending{StateHash: logoutStateHash(state), GatewaySessionHash: session.TokenHash, ApplicationID: session.ApplicationID, ApplicationVersion: session.ApplicationVersion, PublicHost: host, TenantID: session.TenantID, OwnerID: session.OwnerID, CreatedAt: now, ExpiresAt: expiry}
		if e := tx.Create(&row).Error; e != nil {
			return ErrGatewayAuthentication
		}
		return nil
	})
}

// VerifyGatewayLogoutPending resolves the existing, unexpired gateway session by
// cookie token hash+host without re-running IdP introspection, then validates the
// trusted app/site/entry/target binding and the one-time pending state context.
// expectedConsumedToken is empty before consume, and the request's own random
// token only after this request consumed the pending row.
func (s *Service) VerifyGatewayLogoutPending(ctx context.Context, gatewayToken, host, state, expectedConsumedToken string) (Application, error) {
	if !validToken(gatewayToken) || host == "" || !validLogoutState(state) || expectedConsumedToken != "" && !validLogoutConsumeToken(expectedConsumedToken) {
		return Application{}, ErrGatewayAuthentication
	}
	now := time.Now().UTC()
	var app Application
	e := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var session gatewaySession
		if e := tx.Where("token_hash = ? AND public_host = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("gateway", gatewayToken), host, now, now).Take(&session).Error; e != nil {
			return ErrGatewayAuthentication
		}
		var e error
		app, e = logoutPendingApplication(tx, session, host)
		if e != nil {
			return e
		}
		q := tx.Where("state_hash=? AND gateway_session_hash=? AND application_id=? AND application_version=? AND public_host=? AND tenant_id=? AND owner_id=? AND expires_at>?", logoutStateHash(state), session.TokenHash, session.ApplicationID, session.ApplicationVersion, host, session.TenantID, session.OwnerID, now)
		if expectedConsumedToken == "" {
			q = q.Where("consumed_at IS NULL")
		} else {
			q = q.Where("consumed_at IS NULL OR (consumed_at IS NOT NULL AND consumed_token=?)", expectedConsumedToken)
		}
		var pending gatewayLogoutPending
		if e := q.Take(&pending).Error; e != nil {
			return ErrGatewayAuthentication
		}
		return nil
	})
	if e != nil {
		return Application{}, e
	}
	if _, e := s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL}); e != nil {
		return Application{}, ErrGatewayAuthentication
	}
	return app, nil
}

// ConsumeGatewayLogoutPending atomically consumes the pending context only for
// the exact still-current gateway session/app/host/state binding immediately
// before broker dial. Any missing/expired/replayed/cross-target row fails.
func (s *Service) ConsumeGatewayLogoutPending(ctx context.Context, gatewayToken, host, state, requestToken string) error {
	if !validToken(gatewayToken) || host == "" || !validLogoutState(state) || !validLogoutConsumeToken(requestToken) {
		return ErrGatewayAuthentication
	}
	now := time.Now().UTC()
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		var session gatewaySession
		if e := tx.Where("token_hash = ? AND public_host = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("gateway", gatewayToken), host, now, now).Take(&session).Error; e != nil {
			return ErrGatewayAuthentication
		}
		app, e := logoutPendingApplication(tx, session, host)
		if e != nil {
			return e
		}
		if _, e := s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL}); e != nil {
			return ErrGatewayAuthentication
		}
		if e := tx.Exec("DELETE FROM starter_tunnel_logout_pending WHERE state_hash IN (SELECT state_hash FROM starter_tunnel_logout_pending WHERE expires_at <= ? ORDER BY expires_at LIMIT 100)", now).Error; e != nil {
			return e
		}
		result := tx.Model(&gatewayLogoutPending{}).Where("state_hash=? AND gateway_session_hash=? AND application_id=? AND application_version=? AND public_host=? AND tenant_id=? AND owner_id=? AND consumed_at IS NULL AND expires_at>?", logoutStateHash(state), session.TokenHash, session.ApplicationID, session.ApplicationVersion, host, session.TenantID, session.OwnerID, now).Updates(map[string]any{"consumed_at": now, "consumed_token": requestToken})
		if result.Error != nil || result.RowsAffected != 1 {
			return ErrGatewayAuthentication
		}
		return nil
	})
}

type replayReadCloser struct {
	io.Reader
	io.Closer
}

func (m *Module) observeUnifiedLogoutResponse(ctx context.Context, gatewayToken, host string, app Application) func(*http.Response) error {
	return func(resp *http.Response) error {
		if resp.StatusCode != http.StatusOK || resp.Body == nil {
			return nil
		}
		original := resp.Body
		raw, e := io.ReadAll(io.LimitReader(original, 16385))
		if e != nil {
			_ = original.Close()
			return e
		}
		if len(raw) > 16384 {
			resp.Body = replayReadCloser{Reader: io.MultiReader(bytes.NewReader(raw), original), Closer: original}
			return nil
		}
		_ = original.Close()
		resp.Body = io.NopCloser(bytes.NewReader(raw))
		resp.ContentLength = int64(len(raw))
		state, expiresAt, ok := parseUnifiedLogoutResponse(raw, host, time.Now().UTC())
		if !ok {
			return nil
		}
		if e := m.service.RecordGatewayLogoutPending(ctx, gatewayToken, host, app, state, expiresAt); e != nil {
			return e
		}
		return nil
	}
}
