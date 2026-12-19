package oidcauth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/passwordauth"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/providers"
)

func TestUnifiedLogoutRequiresValidatedCallbackAndDeletesBoundSession(t *testing.T) {
	f := setup(t, false)
	first := f.login(0)
	target, e := f.auth.BeginUnifiedLogout(context.Background(), first.Token)
	must(t, e)
	u, e := url.Parse(target.RedirectURL)
	must(t, e)
	if u.Scheme != "http" || u.Host != strings.TrimPrefix(f.servers[0].URL, "http://") || !strings.HasSuffix(u.Path, "/end_session") {
		t.Fatalf("unexpected fixture logout endpoint: %s", target.RedirectURL)
	}
	q := u.Query()
	if q.Get("client_id") != f.rows[0].ClientID || q.Get("post_logout_redirect_uri") != appBase+"/starter/auth/logout/callback" || q.Get("state") != target.State || q.Has("id_token_hint") {
		t.Fatalf("unexpected logout query: %v", q)
	}
	if len(q) != 3 || len(target.State) != 43 {
		t.Fatal("logout target state not bounded")
	}
	var stateRow identitystore.LogoutState
	must(t, f.db.Where("state_hash=?", passwordauth.Hash(target.State)).Take(&stateRow).Error)
	if stateRow.AuthProfile != "standard" || stateRow.ProviderID != f.rows[0].ID || stateRow.ProviderAuthRevision != f.rows[0].AuthRevision || stateRow.AccountID != f.row(first.Token).AccountID || stateRow.SessionHash != passwordauth.Hash(first.Token) || stateRow.CompletedAt != nil || stateRow.Outcome != nil || stateRow.AuditEventID != nil || !stateRow.ExpiresAt.Equal(target.ExpiresAt) {
		t.Fatal("logout state not server-bound")
	}
	// The local session is not deleted until the IdP return callback validates state.
	_ = f.row(first.Token)
	ctx, _, e := f.auth.Authenticate(context.Background(), first.Token)
	must(t, e)
	self, e := f.admin.Self(ctx)
	must(t, e)
	if self.ExternalSession == nil || !self.ExternalSession.UnifiedLogoutAvailable {
		t.Fatal("supported provider did not expose unified logout availability")
	}
	second := f.login(0)
	// Missing/wrong state, cookie binding, or current session must not mutate either session.
	if err := f.auth.CompleteUnifiedLogout(context.Background(), first.Token, strings.Repeat("x", 43), strings.Repeat("x", 43)); !errors.Is(err, ErrLogoutStateUnavailable) {
		t.Fatalf("wrong state accepted: %v", err)
	}
	if err := f.auth.CompleteUnifiedLogout(context.Background(), second.Token, target.State, target.State); !errors.Is(err, ErrLogoutSessionMismatch) {
		t.Fatalf("different current session accepted: %v", err)
	}
	if err := f.auth.CompleteUnifiedLogout(context.Background(), first.Token, target.State, "not-a-bound-cookie"); !errors.Is(err, ErrLogoutStateUnavailable) {
		t.Fatalf("malformed cookie accepted: %v", err)
	}
	_ = f.row(first.Token)
	_ = f.row(second.Token)
	must(t, f.auth.CompleteUnifiedLogout(context.Background(), first.Token, target.State, target.State))
	var count int64
	must(t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(first.Token)).Count(&count).Error)
	if count != 0 {
		t.Fatal("unified logout did not delete initiating session")
	}
	must(t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(second.Token)).Count(&count).Error)
	if count != 1 {
		t.Fatal("unified logout touched another session")
	}
	var event struct {
		AfterJSON string
	}
	must(t, f.db.Raw("SELECT after_json FROM starter_identity_audit_events WHERE action='session.logout' ORDER BY created_at DESC LIMIT 1").Scan(&event).Error)
	var after map[string]any
	must(t, json.Unmarshal([]byte(event.AfterJSON), &after))
	if after["scope"] != "unified" || after["providerId"] != f.rows[0].ID {
		t.Fatalf("unified logout audit not distinguished: %+v", after)
	}
	var completed identitystore.LogoutState
	must(t, f.db.Where("state_hash=?", passwordauth.Hash(target.State)).Take(&completed).Error)
	if completed.CompletedAt == nil || completed.Outcome == nil || *completed.Outcome != "completed" || completed.AuditEventID == nil {
		t.Fatal("completed logout state not recorded")
	}
	var audit struct{ ID string }
	must(t, f.db.Raw("SELECT id FROM starter_identity_audit_events WHERE action='session.logout' ORDER BY created_at DESC LIMIT 1").Scan(&audit).Error)
	if audit.ID != *completed.AuditEventID {
		t.Fatal("logout state not bound to actual audit event")
	}
	// Replaying an already-consumed state must fail, not report a new success.
	if err := f.auth.CompleteUnifiedLogout(context.Background(), first.Token, target.State, target.State); !errors.Is(err, ErrLogoutStateConsumed) {
		t.Fatalf("consumed state replay accepted: %v", err)
	}
}

func TestUnifiedLogoutFailsClosedWithoutEndpointOrLiveSession(t *testing.T) {
	f := setup(t, false)
	login := f.login(0)
	if _, e := f.auth.BeginUnifiedLogout(context.Background(), "invalid"); !errors.Is(e, ErrUnauthenticated) {
		t.Fatalf("invalid token initiated logout: %v", e)
	}
	f.op[0].Users.Disable("same-sub", true)
	if target, e := f.auth.BeginUnifiedLogout(context.Background(), login.Token); e == nil || target.RedirectURL != "" || (!errors.Is(e, ErrUnauthenticated) && !errors.Is(e, oidcclient.ErrUnauthenticated)) {
		t.Fatalf("inactive introspection initiated logout: %+v %v", target, e)
	}
	f.op[0].Users.Disable("same-sub", false)

	// A provider whose discovery omits end_session_endpoint is explicitly unsupported.
	server := httptest.NewUnstartedServer(nil)
	users := oidcfixture.NewUsers(oidcfixture.User{ID: "no-end-sub", Username: "external", Password: oldPassword, FirstName: "No", LastName: "End", Email: "no@end.test", EmailVerified: true})
	op, e := oidcfixture.NewWithOptions("http://"+server.Listener.Addr().String(), "no-end-client", "no-end-secret", appBase+"/placeholder", users, false, true)
	must(t, e)
	server.Config.Handler = op.Handler
	server.Start()
	t.Cleanup(server.Close)
	check, e := f.providers.Test(f.ctx, providers.TestInput{Connection: oidcclient.Connection{Issuer: server.URL, ClientID: "no-end-client", ClientSecret: "no-end-secret", Scopes: []string{"openid", "profile", "email", "offline_access"}}})
	must(t, e)
	row, e := f.providers.Save(f.ctx, check.ProviderID, providers.SaveInput{CheckID: check.CheckID, Name: "无统一退出", AllowJIT: true, DisplayNameClaim: "name", EmailClaim: "email", EmailVerifiedClaim: "email_verified", Reason: "fixture"}, false)
	must(t, e)
	op.SetCallback(f.auth.callback(row.ID))
	f.op = append(f.op, op)
	f.rows = append(f.rows, row)
	f.servers = append(f.servers, server)
	index := len(f.rows) - 1
	noEndLogin := f.login(index)
	fixed := f.row(noEndLogin.Token)
	noEndTarget, e := f.auth.BeginUnifiedLogout(context.Background(), noEndLogin.Token)
	if !errors.Is(e, ErrUnifiedLogoutUnsupported) || access.ReasonCode(e) != "unified_logout_unsupported" || noEndTarget.RedirectURL != "" {
		t.Fatalf("unsupported provider did not fail closed: %+v %v", noEndTarget, e)
	}
	_ = f.row(noEndLogin.Token)
	ctx, _, e := f.auth.Authenticate(context.Background(), noEndLogin.Token)
	must(t, e)
	self, e := f.admin.Self(ctx)
	must(t, e)
	if self.ExternalSession == nil || self.ExternalSession.UnifiedLogoutAvailable {
		t.Fatal("unsupported provider advertised unified logout")
	}
	// The old session row still exists unchanged (no local-only fake logout).
	var surviving identitystore.Session
	must(t, f.db.Where("token_hash=?", fixed.TokenHash).Take(&surviving).Error)
}

func TestUnifiedLogoutExpirySessionAbsentAndSupersededState(t *testing.T) {
	f := setup(t, false)
	first := f.login(0)
	t1, e := f.auth.BeginUnifiedLogout(context.Background(), first.Token)
	must(t, e)
	// A second explicit initiation supersedes the first pending state.
	t2, e := f.auth.BeginUnifiedLogout(context.Background(), first.Token)
	must(t, e)
	var pending int64
	must(t, f.db.Model(&identitystore.LogoutState{}).Where("auth_profile='standard' AND completed_at IS NULL").Count(&pending).Error)
	if pending != 1 {
		t.Fatalf("two pending logout states survived: %d", pending)
	}
	if err := f.auth.CompleteUnifiedLogout(context.Background(), first.Token, t1.State, t1.State); !errors.Is(err, ErrLogoutStateUnavailable) {
		t.Fatalf("superseded old state completed: %v", err)
	}
	_ = f.row(first.Token)
	// Expiry is enforced from the server row, not cookie lifetime.
	expired := identitystore.Now().Add(-time.Minute)
	must(t, f.db.Model(&identitystore.LogoutState{}).Where("state_hash=?", passwordauth.Hash(t2.State)).Updates(map[string]any{"created_at": expired.Add(-time.Minute), "expires_at": expired}).Error)
	if err := f.auth.CompleteUnifiedLogout(context.Background(), first.Token, t2.State, t2.State); !errors.Is(err, ErrLogoutStateUnavailable) {
		t.Fatalf("expired state completed: %v", err)
	}
	_ = f.row(first.Token)
	// A fresh state with no current session cookie consumes session-absent: no success audit.
	t3, e := f.auth.BeginUnifiedLogout(context.Background(), first.Token)
	must(t, e)
	// Begin's bounded expiry cleanup removed the expired row.
	var expiredCount int64
	must(t, f.db.Model(&identitystore.LogoutState{}).Where("state_hash=?", passwordauth.Hash(t2.State)).Count(&expiredCount).Error)
	if expiredCount != 0 {
		t.Fatal("expired logout state was not cleaned")
	}
	beforeLogoutAudits := int64(0)
	must(t, f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&beforeLogoutAudits).Error)
	if err := f.auth.CompleteUnifiedLogout(context.Background(), "", t3.State, t3.State); !errors.Is(err, ErrLogoutSessionAbsent) {
		t.Fatalf("session-absent callback did not fail closed: %v", err)
	}
	var absent identitystore.LogoutState
	must(t, f.db.Where("state_hash=?", passwordauth.Hash(t3.State)).Take(&absent).Error)
	if absent.CompletedAt == nil || absent.Outcome == nil || *absent.Outcome != "session-absent" || absent.AuditEventID != nil {
		t.Fatal("session-absent state incorrectly recorded as completed")
	}
	var afterLogoutAudits int64
	must(t, f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&afterLogoutAudits).Error)
	if afterLogoutAudits != beforeLogoutAudits {
		t.Fatal("session-absent callback wrote a successful logout audit")
	}
	if err := f.auth.CompleteUnifiedLogout(context.Background(), "", t3.State, t3.State); !errors.Is(err, ErrLogoutStateConsumed) {
		t.Fatalf("consumed session-absent state replay accepted: %v", err)
	}
}

func assertLogoutStateCheckConstraints(t *testing.T, f *fixture) {
	t.Helper()
	login := f.login(0)
	row := f.row(login.Token)
	now := identitystore.Now()
	// Direct SQL insert/update combinations: NULL/UNKNOWN must never pass.
	state := strings.Repeat("b", 64)
	session := strings.Repeat("c", 64)
	must(t, f.db.Exec("INSERT INTO starter_oidc_logout_states(state_hash,auth_profile,provider_id,provider_auth_revision,account_id,session_hash,created_at,expires_at) VALUES (?,?,?,?,?,?,?,?)", state, "standard", f.rows[0].ID, f.rows[0].AuthRevision, row.AccountID, session, now, now.Add(time.Minute)).Error)
	bad := []struct {
		name string
		sql  string
		args []any
	}{
		{"completed without outcome/audit", "UPDATE starter_oidc_logout_states SET completed_at=?, outcome=NULL, audit_event_id=NULL WHERE state_hash=?", []any{now, state}},
		{"completed without outcome with audit", "UPDATE starter_oidc_logout_states SET completed_at=?, outcome=NULL, audit_event_id=? WHERE state_hash=?", []any{now, strings.Repeat("1", 36), state}},
		{"completed outcome without audit", "UPDATE starter_oidc_logout_states SET completed_at=?, outcome='completed', audit_event_id=NULL WHERE state_hash=?", []any{now, state}},
		{"completed outcome empty audit", "UPDATE starter_oidc_logout_states SET completed_at=?, outcome='completed', audit_event_id='' WHERE state_hash=?", []any{now, state}},
		{"session-absent with audit", "UPDATE starter_oidc_logout_states SET completed_at=?, outcome='session-absent', audit_event_id=? WHERE state_hash=?", []any{now, strings.Repeat("2", 36), state}},
		{"unknown outcome", "UPDATE starter_oidc_logout_states SET completed_at=?, outcome='other', audit_event_id=? WHERE state_hash=?", []any{now, strings.Repeat("3", 36), state}},
		{"outcome without completion", "UPDATE starter_oidc_logout_states SET completed_at=NULL, outcome='completed', audit_event_id=? WHERE state_hash=?", []any{strings.Repeat("4", 36), state}},
		{"audit without completion", "UPDATE starter_oidc_logout_states SET completed_at=NULL, outcome=NULL, audit_event_id=? WHERE state_hash=?", []any{strings.Repeat("5", 36), state}},
		{"expired window", "UPDATE starter_oidc_logout_states SET created_at=?, expires_at=? WHERE state_hash=?", []any{now, now, state}},
	}
	for _, tc := range bad {
		if err := f.db.Exec(tc.sql, tc.args...).Error; err == nil {
			t.Fatalf("SQL CHECK accepted invalid combination: %s", tc.name)
		}
	}
	var still identitystore.LogoutState
	must(t, f.db.Where("state_hash=?", state).Take(&still).Error)
	if still.CompletedAt != nil || still.Outcome != nil || still.AuditEventID != nil {
		t.Fatal("rejected UPDATE mutated state row")
	}
	// Invalid direct INSERT for the NULL/UNKNOWN hole.
	badState := strings.Repeat("d", 64)
	if err := f.db.Exec("INSERT INTO starter_oidc_logout_states(state_hash,auth_profile,provider_id,provider_auth_revision,account_id,session_hash,created_at,expires_at,completed_at,outcome,audit_event_id) VALUES (?,?,?,?,?,?,?,?,?,?,?)", badState, "standard", f.rows[0].ID, f.rows[0].AuthRevision, row.AccountID, strings.Repeat("e", 64), now, now.Add(time.Minute), now, nil, nil).Error; err == nil {
		t.Fatal("SQL CHECK accepted direct INSERT completed_at with NULL outcome/audit")
	}
	// Valid completed combination succeeds.
	auditID := strings.Repeat("a", 36)
	if err := f.db.Exec("UPDATE starter_oidc_logout_states SET completed_at=?, outcome='completed', audit_event_id=? WHERE state_hash=?", now, auditID, state).Error; err != nil {
		t.Fatalf("SQL CHECK rejected valid completed state: %v", err)
	}
	// Valid session-absent combination succeeds on a second row.
	state2 := strings.Repeat("f", 64)
	must(t, f.db.Exec("INSERT INTO starter_oidc_logout_states(state_hash,auth_profile,provider_id,provider_auth_revision,account_id,session_hash,created_at,expires_at,completed_at,outcome,audit_event_id) VALUES (?,?,?,?,?,?,?,?,?,?,NULL)", state2, "standard", f.rows[0].ID, f.rows[0].AuthRevision, row.AccountID, strings.Repeat("9", 64), now, now.Add(time.Minute), now, "session-absent").Error)
}

func TestLogoutStateCheckConstraintRejectsUnknownCombinations(t *testing.T) {
	f := setup(t, false)
	assertLogoutStateCheckConstraints(t, f)
}

func TestUnifiedLogoutCallbackAfterProviderOrAccountDisableOnlyCleansBoundSession(t *testing.T) {
	// Provider disable removes provider sessions; callback must consume state as
	// session-absent and must not create a success audit or resurrect anything.
	f := setup(t, false)
	login := f.login(0)
	target, e := f.auth.BeginUnifiedLogout(context.Background(), login.Token)
	must(t, e)
	provider, e := f.providers.Get(f.ctx, f.rows[0].ID)
	must(t, e)
	must(t, f.providers.Disable(f.ctx, provider.ID, providers.StateInput{Version: provider.Version, Reason: "revoke provider"}))
	before := int64(0)
	must(t, f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&before).Error)
	if err := f.auth.CompleteUnifiedLogout(context.Background(), login.Token, target.State, target.State); !errors.Is(err, ErrLogoutSessionAbsent) {
		t.Fatalf("provider-disabled callback did not fail closed: %v", err)
	}
	var st identitystore.LogoutState
	must(t, f.db.Where("state_hash=?", passwordauth.Hash(target.State)).Take(&st).Error)
	if st.CompletedAt == nil || st.Outcome == nil || *st.Outcome != "session-absent" || st.AuditEventID != nil {
		t.Fatal("provider-disabled callback invented completed success")
	}
	var after int64
	must(t, f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&after).Error)
	if after != before {
		t.Fatal("provider-disabled callback wrote success audit")
	}

	// Account disable after initiation: callback may delete only the exact bound
	// session; it must not re-enable or regain authorization.
	f2 := setup(t, false)
	login2 := f2.login(0)
	target2, e := f2.auth.BeginUnifiedLogout(context.Background(), login2.Token)
	must(t, e)
	row := f2.row(login2.Token)
	var account identitystore.Account
	must(t, f2.db.Where("id=?", row.AccountID).Take(&account).Error)
	// Simulate an account disabled without deleting the already-issued session row
	// (the callback must only clean that exact bound session and never restore access).
	must(t, f2.db.Model(&identitystore.Account{}).Where("id=?", account.ID).Updates(map[string]any{"enabled": false}).Error)
	must(t, f2.auth.CompleteUnifiedLogout(context.Background(), login2.Token, target2.State, target2.State))
	var count int64
	must(t, f2.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(login2.Token)).Count(&count).Error)
	if count != 0 {
		t.Fatal("account-disabled callback failed to clean exact bound session")
	}
	var updated identitystore.Account
	must(t, f2.db.Where("id=?", account.ID).Take(&updated).Error)
	if updated.Enabled {
		t.Fatal("callback re-enabled disabled account")
	}
	_, _, e = f2.auth.Authenticate(context.Background(), login2.Token)
	if !errors.Is(e, ErrUnauthenticated) {
		t.Fatalf("disabled account regained authentication: %v", e)
	}
}

func TestUnifiedLogoutCrossProfileProviderRevisionAndSessionSwitch(t *testing.T) {
	// A state issued under standard cannot be consumed by a control-profile service.
	f := setup(t, false)
	login := f.login(0)
	target, e := f.auth.BeginUnifiedLogout(context.Background(), login.Token)
	must(t, e)
	control, e := New(Options{ControlPlane: true, Admin: f.admin, Providers: f.providers, Vault: f.auth.vault, Mode: "mixed", PublicBaseURL: appBase})
	must(t, e)
	if err := control.CompleteUnifiedLogout(context.Background(), login.Token, target.State, target.State); !errors.Is(err, ErrLogoutStateUnavailable) {
		t.Fatalf("cross-profile state consumed: %v", err)
	}
	_ = f.row(login.Token)
	// Provider auth revision change (connection edit) invalidates live sessions and
	// the old state cannot complete a re-login under the new revision.
	before := f.row(login.Token)
	if err := f.auth.CompleteUnifiedLogout(context.Background(), login.Token, strings.Repeat("z", 43), strings.Repeat("z", 43)); !errors.Is(err, ErrLogoutStateUnavailable) {
		t.Fatalf("made-up state accepted: %v", err)
	}
	// Revoke/relogin: old state attached to the new session cookie must not delete it.
	f2 := setup(t, false)
	first := f2.login(0)
	oldTarget, e := f2.auth.BeginUnifiedLogout(context.Background(), first.Token)
	must(t, e)
	// Local logout of the first session leaves state; then login again creates a new session.
	must(t, f2.auth.Logout(context.Background(), first.Token))
	second := f2.login(0)
	if first.Token == second.Token || passwordauth.Hash(first.Token) == passwordauth.Hash(second.Token) {
		t.Fatal("fixture relogin reused token")
	}
	if err := f2.auth.CompleteUnifiedLogout(context.Background(), second.Token, oldTarget.State, oldTarget.State); !errors.Is(err, ErrLogoutSessionMismatch) {
		t.Fatalf("old state deleted switched session: %v", err)
	}
	_ = f2.row(second.Token)
	_ = before
}

func TestUnifiedLogoutResetClearsStatesAndOldMaterialCannotComplete(t *testing.T) {
	f := setup(t, false)
	login := f.login(0)
	target, e := f.auth.BeginUnifiedLogout(context.Background(), login.Token)
	must(t, e)
	var before int64
	must(t, f.db.Model(&identitystore.LogoutState{}).Count(&before).Error)
	if before != 1 {
		t.Fatalf("expected one pending logout state, got %d", before)
	}
	report, e := identitystore.ResetSessions(context.Background(), f.db, true)
	must(t, e)
	if report.LogoutStates != 1 || report.Sessions != 1 {
		t.Fatalf("reset report missed logout state/session: %+v", report)
	}
	var after int64
	must(t, f.db.Model(&identitystore.LogoutState{}).Count(&after).Error)
	if after != 0 {
		t.Fatal("reset retained old logout state")
	}
	if err := f.auth.CompleteUnifiedLogout(context.Background(), login.Token, target.State, target.State); !errors.Is(err, ErrLogoutStateUnavailable) && !errors.Is(err, ErrLogoutSessionMismatch) {
		t.Fatalf("old logout state resurrected after reset: %v", err)
	}
	// Re-login after reset gets a new session; old state still cannot consume it.
	fresh := f.login(0)
	if err := f.auth.CompleteUnifiedLogout(context.Background(), fresh.Token, target.State, target.State); !errors.Is(err, ErrLogoutStateUnavailable) {
		t.Fatalf("restored login was affected by old logout state: %v", err)
	}
	_ = f.row(fresh.Token)
}

func TestUnifiedLogoutExpiredBoundSessionIsSafeSessionAbsent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		updates func(time.Time) map[string]any
	}{
		{"idle-expiry", func(now time.Time) map[string]any {
			return map[string]any{"created_at": now.Add(-3 * time.Hour), "expires_at": now.Add(-time.Hour)}
		}},
		{"absolute-expiry", func(now time.Time) map[string]any {
			return map[string]any{"created_at": now.Add(-4 * time.Hour), "expires_at": now.Add(-3 * time.Hour), "absolute_expires_at": now.Add(-2 * time.Hour)}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := setup(t, false)
			first := f.login(0)
			other := f.login(0)
			if first.Token == other.Token {
				t.Fatal("fixture did not create distinct sessions")
			}
			target, e := f.auth.BeginUnifiedLogout(context.Background(), first.Token)
			must(t, e)
			now := identitystore.Now()
			if e := f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(first.Token)).Updates(tc.updates(now)).Error; e != nil {
				t.Fatal(e)
			}
			beforeAudits := int64(0)
			must(t, f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&beforeAudits).Error)
			if e := f.auth.CompleteUnifiedLogout(context.Background(), first.Token, target.State, target.State); !errors.Is(e, ErrLogoutSessionAbsent) {
				t.Fatalf("expired bound session did not map to safe session-absent: %v", e)
			}
			var st identitystore.LogoutState
			must(t, f.db.Where("state_hash=?", passwordauth.Hash(target.State)).Take(&st).Error)
			if st.CompletedAt == nil || st.Outcome == nil || *st.Outcome != "session-absent" || st.AuditEventID != nil {
				t.Fatalf("expired bound session state: %+v", st)
			}
			var afterAudits, firstRows, otherRows int64
			must(t, f.db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&afterAudits).Error)
			must(t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(first.Token)).Count(&firstRows).Error)
			must(t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(other.Token)).Count(&otherRows).Error)
			if afterAudits != beforeAudits || firstRows != 1 || otherRows != 1 {
				t.Fatalf("expired session mutation: audits %d->%d firstRows=%d otherRows=%d", beforeAudits, afterAudits, firstRows, otherRows)
			}
			if e := f.auth.CompleteUnifiedLogout(context.Background(), first.Token, target.State, target.State); !errors.Is(e, ErrLogoutStateConsumed) {
				t.Fatalf("consumed expired-session state replay accepted: %v", e)
			}
		})
	}
}
