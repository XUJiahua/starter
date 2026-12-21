package tunnel

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"gorm.io/gorm"
)

const logoutCallbackPath = "/api/starter/auth/logout/callback"

const gatewayLogoutResponseLimit = 16 << 10

var gatewayLogoutResponseReadTimeout = 2 * time.Second

// ErrGatewayLogoutPendingSuperseded means a trusted RP response arrived out of
// order behind a newer RP-issued logout initiation. The existing pending context
// is retained; the older response fails closed instead of overwriting it.
var ErrGatewayLogoutPendingSuperseded = errors.New("gateway logout pending superseded")

// Test seams only: production uses UTC wall time and no hook.
var gatewayLogoutClock = func() time.Time { return time.Now().UTC() }
var gatewayLogoutBeforeLockTestHook func(context.Context)

// Production/logout protocol timestamps are canonicalized to the persistence
// precision (PostgreSQL TIMESTAMP microseconds). Truncation is UTC and toward
// the past: stored values are already canonical, equality stays equal, and no
// 5-minute expiry bound is widened.
const gatewayLogoutTimestampPrecision = time.Microsecond

func canonicalGatewayLogoutTime(t time.Time) time.Time {
	return t.UTC().Truncate(gatewayLogoutTimestampPrecision)
}

func beforeGatewayLogoutLock(ctx context.Context) {
	if gatewayLogoutBeforeLockTestHook != nil {
		gatewayLogoutBeforeLockTestHook(ctx)
	}
}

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
// the exact unified logout initiation request. It requires a strictly parsed
// closed query (only client_id/post_logout_redirect_uri/state), a fixed
// post_logout_redirect_uri on this same host, opaque 43-char state, and
// server-produced issuedAt/expiresAt ordering with bounded future expiry.
func parseUnifiedLogoutResponse(raw []byte, host string, now time.Time) (string, time.Time, time.Time, bool) {
	var payload struct {
		Data struct {
			RedirectURL string `json:"redirectUrl"`
			IssuedAt    string `json:"issuedAt"`
			ExpiresAt   string `json:"expiresAt"`
		} `json:"data"`
	}
	if json.Unmarshal(raw, &payload) != nil || payload.Data.RedirectURL == "" || payload.Data.IssuedAt == "" || payload.Data.ExpiresAt == "" {
		return "", time.Time{}, time.Time{}, false
	}
	u, e := url.Parse(payload.Data.RedirectURL)
	if e != nil || u.Scheme != "https" || u.Host == "" || u.Fragment != "" || u.User != nil || u.RawQuery == "" {
		return "", time.Time{}, time.Time{}, false
	}
	q, e := url.ParseQuery(u.RawQuery)
	if e != nil || len(q) != 3 || len(q["client_id"]) != 1 || q.Get("client_id") == "" || len(q["post_logout_redirect_uri"]) != 1 || len(q["state"]) != 1 {
		return "", time.Time{}, time.Time{}, false
	}
	if q.Get("post_logout_redirect_uri") != "https://"+host+logoutCallbackPath || !validLogoutState(q.Get("state")) {
		return "", time.Time{}, time.Time{}, false
	}
	issuedRaw, e := time.Parse(time.RFC3339Nano, payload.Data.IssuedAt)
	if e != nil {
		return "", time.Time{}, time.Time{}, false
	}
	expiresRaw, e := time.Parse(time.RFC3339Nano, payload.Data.ExpiresAt)
	if e != nil {
		return "", time.Time{}, time.Time{}, false
	}
	issuedRaw, expiresRaw = issuedRaw.UTC(), expiresRaw.UTC()
	// Validate the protocol fields at full precision first so truncation can
	// never widen the skew or TTL windows; then return canonical microseconds.
	if issuedRaw.IsZero() || !issuedRaw.Before(expiresRaw) || issuedRaw.After(now.Add(30*time.Second)) {
		return "", time.Time{}, time.Time{}, false
	}
	if !expiresRaw.After(now) || expiresRaw.After(now.Add(5*time.Minute+time.Second)) {
		return "", time.Time{}, time.Time{}, false
	}
	issued, expires := canonicalGatewayLogoutTime(issuedRaw), canonicalGatewayLogoutTime(expiresRaw)
	if !issued.Before(expires) || !expires.After(now) {
		return "", time.Time{}, time.Time{}, false
	}
	return q.Get("state"), issued, expires, true
}

func (s *Service) logoutPendingApplication(tx *gorm.DB, session gatewaySession, host string) (Application, error) {
	var app Application
	// The gateway session belongs to the authorized launcher; a tenant-scoped
	// connect grant may target an application owned by a different account.
	if e := tx.Where("id=? AND tenant_id=? AND public_host=? AND enabled=? AND deleted=?", session.ApplicationID, session.TenantID, host, true, false).Take(&app).Error; e != nil {
		return Application{}, ErrGatewayAuthentication
	}
	if app.RoutingRevision != session.ApplicationVersion || app.PublicHost != host {
		return Application{}, ErrGatewayAuthentication
	}
	var site Site
	if e := tx.Where("id=? AND enabled=? AND deleted=?", app.SiteID, true, false).Take(&site).Error; e != nil {
		return Application{}, ErrGatewayAuthentication
	}
	if e := s.entryAdmitted(tx, app); e != nil {
		return Application{}, ErrGatewayAuthentication
	}
	return app, nil
}

// RecordGatewayLogoutPending stores the one-time gateway/RP logout completion
// context after the gateway authorized and forwarded the exact unified logout
// POST and observed the trusted upstream 200 redirect response. It uses the
// existing identitystore namespace write lock and reads time only inside that
// locked transaction. Supersede order is the trusted server-produced issuedAt:
// only a strictly newer RP initiation replaces the current unconsumed pending;
// an out-of-order older/equal response is rejected while the newer row stays.
func (s *Service) RecordGatewayLogoutPending(ctx context.Context, gatewayToken, host string, app Application, state string, issuedAt, expiresAt time.Time) error {
	if !validToken(gatewayToken) || !validLogoutState(state) || host == "" || app.ID == "" {
		return ErrGatewayAuthentication
	}
	issuedAt, expiresAt = canonicalGatewayLogoutTime(issuedAt), canonicalGatewayLogoutTime(expiresAt)
	beforeGatewayLogoutLock(ctx)
	return identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		now := gatewayLogoutClock().UTC()
		if issuedAt.IsZero() || !issuedAt.Before(expiresAt) || issuedAt.After(now.Add(30*time.Second)) || !expiresAt.After(now) || expiresAt.After(now.Add(5*time.Minute+time.Second)) {
			return ErrGatewayAuthentication
		}
		var session gatewaySession
		if e := tx.Where("token_hash = ? AND public_host = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("gateway", gatewayToken), host, now, now).Take(&session).Error; e != nil {
			return ErrGatewayAuthentication
		}
		if session.ApplicationID != app.ID || session.ApplicationVersion != app.RoutingRevision || session.PublicHost != host || session.TenantID != app.TenantID {
			return ErrGatewayAuthentication
		}
		current, e := s.logoutPendingApplication(tx, session, host)
		if e != nil {
			return e
		}
		if current.OwnerID != app.OwnerID {
			return ErrGatewayAuthentication
		}
		expiry := minTime(expiresAt.UTC(), now.Add(5*time.Minute))
		expiry = minTime(expiry, session.ExpiresAt)
		expiry = minTime(expiry, session.SessionExpiresAt)
		expiry = canonicalGatewayLogoutTime(expiry)
		if !expiry.After(now) {
			return ErrGatewayAuthentication
		}
		if e := tx.Exec("DELETE FROM starter_tunnel_logout_pending WHERE state_hash IN (SELECT state_hash FROM starter_tunnel_logout_pending WHERE expires_at <= ? ORDER BY expires_at LIMIT 100)", now).Error; e != nil {
			return e
		}
		var existing gatewayLogoutPending
		e = tx.Where("gateway_session_hash = ? AND application_id = ? AND public_host = ? AND consumed_at IS NULL", session.TokenHash, session.ApplicationID, host).Take(&existing).Error
		switch {
		case e == nil:
			existingIssued := canonicalGatewayLogoutTime(existing.IssuedAt)
			if !issuedAt.After(existingIssued) {
				return ErrGatewayLogoutPendingSuperseded
			}
			replaced := tx.Where("state_hash = ?", existing.StateHash).Delete(&gatewayLogoutPending{})
			if replaced.Error != nil {
				return fmt.Errorf("replace gateway logout pending: %w", replaced.Error)
			}
			if replaced.RowsAffected != 1 {
				return fmt.Errorf("replace gateway logout pending: expected 1 row, got %d", replaced.RowsAffected)
			}
		case !errors.Is(e, gorm.ErrRecordNotFound):
			return e
		}
		// Session hash pins the launcher independently of the resource owner.
		// Legacy successful rows already had these owners equal, so their stored
		// owner value remains valid without a data rewrite or migration.
		row := gatewayLogoutPending{StateHash: logoutStateHash(state), GatewaySessionHash: session.TokenHash, ApplicationID: session.ApplicationID, ApplicationVersion: session.ApplicationVersion, PublicHost: host, TenantID: session.TenantID, OwnerID: current.OwnerID, CreatedAt: canonicalGatewayLogoutTime(now), IssuedAt: issuedAt.UTC(), ExpiresAt: expiry}
		if e := tx.Create(&row).Error; e != nil {
			return fmt.Errorf("record gateway logout pending: %w", e)
		}
		return nil
	})
}

// VerifyGatewayLogoutPending resolves the existing, unexpired gateway session by
// cookie token hash+host without re-running IdP introspection, then validates the
// trusted app/site/entry/target binding and the one-time pending state context.
// It uses the existing namespace write lock and reads time inside the lock.
func (s *Service) VerifyGatewayLogoutPending(ctx context.Context, gatewayToken, host, state, expectedConsumedToken string) (Application, error) {
	if !validToken(gatewayToken) || host == "" || !validLogoutState(state) || expectedConsumedToken != "" && !validLogoutConsumeToken(expectedConsumedToken) {
		return Application{}, ErrGatewayAuthentication
	}
	beforeGatewayLogoutLock(ctx)
	var app Application
	e := identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		now := gatewayLogoutClock().UTC()
		var session gatewaySession
		if e := tx.Where("token_hash = ? AND public_host = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("gateway", gatewayToken), host, now, now).Take(&session).Error; e != nil {
			return ErrGatewayAuthentication
		}
		var e error
		app, e = s.logoutPendingApplication(tx, session, host)
		if e != nil {
			return e
		}
		q := tx.Where("state_hash=? AND gateway_session_hash=? AND application_id=? AND application_version=? AND public_host=? AND tenant_id=? AND owner_id=? AND expires_at>?", logoutStateHash(state), session.TokenHash, session.ApplicationID, session.ApplicationVersion, host, session.TenantID, app.OwnerID, now)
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
// before broker dial. It uses the existing namespace write lock, re-reads time
// and session expiry immediately before the conditional UPDATE, and preserves
// database errors without retrying.
func (s *Service) ConsumeGatewayLogoutPending(ctx context.Context, gatewayToken, host, state, requestToken string) error {
	if !validToken(gatewayToken) || host == "" || !validLogoutState(state) || !validLogoutConsumeToken(requestToken) {
		return ErrGatewayAuthentication
	}
	beforeGatewayLogoutLock(ctx)
	return identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		now := gatewayLogoutClock().UTC()
		var session gatewaySession
		if e := tx.Where("token_hash = ? AND public_host = ? AND expires_at > ? AND session_expires_at > ?", tokenHash("gateway", gatewayToken), host, now, now).Take(&session).Error; e != nil {
			return ErrGatewayAuthentication
		}
		app, e := s.logoutPendingApplication(tx, session, host)
		if e != nil {
			return e
		}
		if _, e := s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL}); e != nil {
			return ErrGatewayAuthentication
		}
		if e := tx.Exec("DELETE FROM starter_tunnel_logout_pending WHERE state_hash IN (SELECT state_hash FROM starter_tunnel_logout_pending WHERE expires_at <= ? ORDER BY expires_at LIMIT 100)", now).Error; e != nil {
			return e
		}
		// Re-read current time and session expiry immediately before UPDATE so a
		// wait crossing expiry cannot consume with the earlier transaction time.
		now = gatewayLogoutClock().UTC()
		var live gatewaySession
		if e := tx.Where("token_hash = ? AND public_host = ? AND expires_at > ? AND session_expires_at > ?", session.TokenHash, host, now, now).Take(&live).Error; e != nil {
			return ErrGatewayAuthentication
		}
		app, e = s.logoutPendingApplication(tx, live, host)
		if e != nil {
			return e
		}
		if _, e := s.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL}); e != nil {
			return ErrGatewayAuthentication
		}
		result := tx.Model(&gatewayLogoutPending{}).Where("state_hash=? AND gateway_session_hash=? AND application_id=? AND application_version=? AND public_host=? AND tenant_id=? AND owner_id=? AND consumed_at IS NULL AND expires_at>?", logoutStateHash(state), live.TokenHash, live.ApplicationID, live.ApplicationVersion, host, live.TenantID, app.OwnerID, now).Updates(map[string]any{"consumed_at": canonicalGatewayLogoutTime(now), "consumed_token": requestToken})
		if result.Error != nil {
			return fmt.Errorf("consume gateway logout pending: %w", result.Error)
		}
		if result.RowsAffected != 1 {
			return ErrGatewayAuthentication
		}
		return nil
	})
}

type replayReadCloser struct {
	io.Reader
	io.Closer
}

type onceReadCloser struct {
	io.ReadCloser
	once sync.Once
	err  error
}

func (c *onceReadCloser) Close() error {
	c.once.Do(func() { c.err = c.ReadCloser.Close() })
	return c.err
}

type logoutResponseRead struct {
	raw      []byte
	overflow bool
	err      error
}

func readGatewayLogoutResponse(ctx context.Context, body io.ReadCloser, limit int, wait time.Duration) ([]byte, bool, error) {
	if e := ctx.Err(); e != nil {
		return nil, false, e
	}
	done := make(chan logoutResponseRead, 1)
	go func() {
		raw := make([]byte, 0, limit+1)
		buf := make([]byte, 4096)
		for len(raw) <= limit {
			want := len(buf)
			if remaining := limit + 1 - len(raw); remaining < want {
				want = remaining
			}
			n, e := body.Read(buf[:want])
			if n > 0 {
				raw = append(raw, buf[:n]...)
			}
			if len(raw) > limit {
				done <- logoutResponseRead{raw: raw, overflow: true}
				return
			}
			if e != nil {
				if errors.Is(e, io.EOF) {
					done <- logoutResponseRead{raw: raw}
					return
				}
				done <- logoutResponseRead{raw: raw, err: e}
				return
			}
			if n == 0 {
				done <- logoutResponseRead{raw: raw, err: io.ErrNoProgress}
				return
			}
		}
		done <- logoutResponseRead{raw: raw, overflow: true}
	}()
	timer := time.NewTimer(wait)
	defer timer.Stop()
	select {
	case result := <-done:
		return result.raw, result.overflow, result.err
	case <-ctx.Done():
		_ = body.Close()
		return nil, false, ctx.Err()
	case <-timer.C:
		_ = body.Close()
		return nil, false, context.DeadlineExceeded
	}
}

// observeUnifiedLogoutResponse inspects only the exact POST unified logout
// response. It honors request/lease cancellation, waits only a bounded time,
// accepts only JSON content type, preserves every original body byte and the
// original Close semantics, and passes through overflow/bad JSON without
// recording pending (fail closed at callback).
func (m *Module) observeUnifiedLogoutResponse(ctx context.Context, gatewayToken, host string, app Application) func(*http.Response) error {
	return func(resp *http.Response) error {
		if resp.StatusCode != http.StatusOK || resp.Body == nil {
			return nil
		}
		mediaType, _, e := mime.ParseMediaType(resp.Header.Get("Content-Type"))
		if e != nil || mediaType != "application/json" {
			return nil
		}
		original := &onceReadCloser{ReadCloser: resp.Body}
		resp.Body = original
		raw, overflow, e := readGatewayLogoutResponse(ctx, original, gatewayLogoutResponseLimit, gatewayLogoutResponseReadTimeout)
		if e != nil {
			_ = original.Close()
			return e
		}
		resp.Body = replayReadCloser{Reader: io.MultiReader(bytes.NewReader(raw), original), Closer: original}
		if overflow {
			return nil
		}
		resp.ContentLength = int64(len(raw))
		state, issuedAt, expiresAt, ok := parseUnifiedLogoutResponse(raw, host, gatewayLogoutClock().UTC())
		if !ok {
			return nil
		}
		if e := m.service.RecordGatewayLogoutPending(ctx, gatewayToken, host, app, state, issuedAt, expiresAt); e != nil {
			_ = original.Close()
			return e
		}
		return nil
	}
}
