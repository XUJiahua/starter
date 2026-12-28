package oidcauth

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/oidcclient"
	"github.com/XUJiahua/starter/server/internal/starter/oidcfixture"
	"github.com/XUJiahua/starter/server/internal/starter/oidchttp"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/XUJiahua/starter/server/internal/starter/providers"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"gorm.io/gorm"
)

const oldPassword = "fixture-password-123!"
const newPassword = "changed-password-456!"
const appBase = "http://127.0.0.1:18991/api"

type fixture struct {
	t         *testing.T
	db        *gorm.DB
	admin     *identityadmin.Service
	platform  identitystore.Account
	ctx       context.Context
	providers *providers.Service
	auth      *Service
	local     *passwordauth.Service
	op        []*oidcfixture.Provider
	rows      []identitystore.Provider
	servers   []*httptest.Server
}

func must(t *testing.T, e error) {
	t.Helper()
	if e != nil {
		t.Fatal(e)
	}
}
func setup(t *testing.T, modes ...bool) *fixture {
	return setupScopes(t, []string{"openid", "profile", "email", "offline_access"}, modes...)
}
func setupScopes(t *testing.T, scopes []string, modes ...bool) *fixture {
	t.Helper()
	db := testutil.Open(t)
	must(t, migrate.Install(context.Background(), db))
	return setupDatabase(t, db, scopes, modes...)
}
func setupDatabase(t *testing.T, db *gorm.DB, scopes []string, modes ...bool) *fixture {
	a := identityadmin.New(db, access.CoreCatalog(), "mixed", true)
	platform, e := a.Init(context.Background(), identityadmin.AccountInput{Username: "platform", DisplayName: "平台管理员", TemporaryPassword: oldPassword, Reason: "disposable fixture"})
	must(t, e)
	ctx := identity.WithAuthentication(identity.WithPrincipal(context.Background(), identity.GVA(platform.ID)), identity.AuthenticationInfo{Kind: "local"})
	key := []byte(strings.Repeat("o", identitystore.EncryptionKeyBytes))
	vault, e := identitystore.NewVault(key)
	must(t, e)
	pv, e := providers.New(a, vault, oidchttp.Policy{Development: true})
	must(t, e)
	auth, e := New(Options{Admin: a, Providers: pv, Vault: vault, Mode: "mixed", PublicBaseURL: appBase})
	must(t, e)
	f := &fixture{t: t, db: db, admin: a, platform: platform, ctx: ctx, providers: pv, auth: auth, local: passwordauth.New(db, true)}
	for _, noEndpoint := range modes {
		server := httptest.NewUnstartedServer(nil)
		users := oidcfixture.NewUsers(oidcfixture.User{ID: "same-sub", Username: "external", Password: oldPassword, FirstName: "外部", LastName: "人员", Email: "same@fixture.test", EmailVerified: true})
		op, e := oidcfixture.New("http://"+server.Listener.Addr().String(), "fixture-client", "fixture-secret", appBase+"/placeholder", users, noEndpoint)
		must(t, e)
		server.Config.Handler = op.Handler
		server.Start()
		t.Cleanup(server.Close)
		check, e := pv.Test(ctx, providers.TestInput{Connection: oidcclient.Connection{Issuer: server.URL, ClientID: "fixture-client", ClientSecret: "fixture-secret", Scopes: scopes}})
		must(t, e)
		row, e := pv.Save(ctx, check.ProviderID, providers.SaveInput{CheckID: check.CheckID, Name: "测试提供方", AllowJIT: true, DisplayNameClaim: "name", EmailClaim: "email", EmailVerifiedClaim: "email_verified", Reason: "disposable fixture"}, false)
		must(t, e)
		op.SetCallback(auth.callback(row.ID))
		f.op = append(f.op, op)
		f.rows = append(f.rows, row)
		f.servers = append(f.servers, server)
	}
	return f
}

// Browser-side redirects only touch our disposable OP. The final application
// callback is captured, then passed to the service with its matching flow cookie.
func (f *fixture) code(start StartResult, index int) string {
	f.t.Helper()
	client := &http.Client{Timeout: 5 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, e := client.Get(start.AuthorizationURL)
	must(f.t, e)
	response.Body.Close()
	loginURL, e := response.Location()
	must(f.t, e)
	if !strings.HasPrefix(loginURL.String(), f.servers[index].URL) {
		loginURL, e = url.Parse(f.servers[index].URL + loginURL.String())
		must(f.t, e)
	}
	id := loginURL.Query().Get("authRequestID")
	if id == "" {
		f.t.Fatalf("no auth request: %s (%d)", loginURL, response.StatusCode)
	}
	values := url.Values{"id": {id}, "username": {"external"}, "password": {oldPassword}}
	response, e = client.PostForm(loginURL.String(), values)
	must(f.t, e)
	for count := 0; count < 5; count++ {
		io.Copy(io.Discard, response.Body)
		response.Body.Close()
		location, e := response.Location()
		must(f.t, e)
		if strings.HasPrefix(location.String(), appBase) {
			if location.Query().Get("state") != start.State || location.Query().Get("code") == "" {
				f.t.Fatalf("OP callback error %s", location)
			}
			return location.Query().Get("code")
		}
		response, e = client.Get(location.String())
		must(f.t, e)
	}
	f.t.Fatal("OP redirect limit")
	return ""
}
func (f *fixture) login(index int) CallbackResult {
	f.t.Helper()
	start, e := f.auth.Start(context.Background(), f.rows[index].ID, "login", "")
	must(f.t, e)
	code := f.code(start, index)
	result, e := f.auth.Callback(context.Background(), f.rows[index].ID, start.State, start.State, code)
	must(f.t, e)
	return result
}
func (f *fixture) row(raw string) identitystore.Session {
	f.t.Helper()
	var row identitystore.Session
	must(f.t, f.db.Where("token_hash=?", passwordauth.Hash(raw)).Take(&row).Error)
	return row
}
func (f *fixture) expire(raw string) {
	f.t.Helper()
	old := identitystore.Now().Add(-2 * time.Minute)
	must(f.t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(raw)).Updates(map[string]any{"created_at": old.Add(-time.Hour), "expires_at": old}).Error)
}
func (f *fixture) localContext() context.Context {
	f.t.Helper()
	login, e := f.local.Login(context.Background(), "platform", oldPassword)
	must(f.t, e)
	ctx, _, e := f.local.Authenticate(context.Background(), login.Token, true)
	must(f.t, e)
	must(f.t, f.local.ChangePassword(ctx, oldPassword, newPassword))
	login, e = f.local.Login(context.Background(), "platform", newPassword)
	must(f.t, e)
	ctx, _, e = f.local.Authenticate(context.Background(), login.Token, false)
	must(f.t, e)
	return ctx
}

func TestRealOPMultiIssuerJITAndLiveRevocation(t *testing.T) {
	f := setup(t, true, false)
	first := f.login(0)
	second := f.login(1)
	a := f.row(first.Token)
	b := f.row(second.Token)
	if a.AccountID == b.AccountID {
		t.Fatal("same email/sub across issuer merged")
	}
	var count int64
	must(t, f.db.Model(&identitystore.PasswordCredential{}).Where("account_id IN ?", []string{a.AccountID, b.AccountID}).Count(&count).Error)
	if count != 0 {
		t.Fatal("OIDC invented usernames")
	}
	ctx, _, e := f.auth.Authenticate(context.Background(), first.Token)
	must(t, e)
	caps, e := f.admin.Capabilities(ctx)
	must(t, e)
	if len(caps.Spaces) != 0 {
		t.Fatal("JIT granted access")
	}
	before := f.op[1].IntrospectionCalls.Load()
	_, _, e = f.auth.Authenticate(context.Background(), second.Token)
	must(t, e)
	_, _, e = f.auth.Authenticate(context.Background(), second.Token)
	must(t, e)
	if f.op[1].IntrospectionCalls.Load() != before+2 {
		t.Fatal("introspection cached")
	}
	if f.op[0].IntrospectionCalls.Load() != 0 {
		t.Fatal("absent introspection called")
	}
	f.op[1].Users.Disable("same-sub", true)
	_, _, e = f.auth.Authenticate(context.Background(), second.Token)
	if !errors.Is(e, oidcclient.ErrUnauthenticated) {
		t.Fatalf("disabled OP user: %v", e)
	}
	var account identitystore.Account
	must(t, f.db.Where("id=?", a.AccountID).Take(&account).Error)
	_, e = f.admin.SetAccountEnabled(f.ctx, account.ID, identityadmin.AccountStateInput{Version: account.Version, Enabled: false, Reason: "local revocation"})
	must(t, e)
	_, _, e = f.auth.Authenticate(context.Background(), first.Token)
	if !errors.Is(e, ErrUnauthenticated) {
		t.Fatalf("local disabled account: %v", e)
	}
}
func TestRealOPDefaultScopesReportsMissingRefreshBeforeExpiry(t *testing.T) {
	// ZITADEL requires offline_access. Do not teach the fixture to mint a
	// refresh token its maintained protocol implementation would not issue.
	f := setupScopes(t, []string{"openid", "profile", "email"}, true)
	login := f.login(0)
	row := f.row(login.Token)
	if strings.Join(f.rows[0].Scopes, " ") != "openid profile email" || row.RefreshCipher != nil {
		t.Fatal("default scopes unexpectedly granted offline access")
	}
	provider, e := f.providers.Get(f.ctx, f.rows[0].ID)
	must(t, e)
	var observations int64
	must(t, f.db.Table("starter_identity_audit_events").Where("action='provider.renewal_observed' AND resource_id=?", provider.ID).Count(&observations).Error)
	if provider.RenewalStatus != "unavailable" || provider.RenewalObservedAt == nil || observations != 1 {
		t.Fatal("provider did not persist and audit missing refresh token")
	}
	ctx, _, e := f.auth.Authenticate(context.Background(), login.Token)
	must(t, e)
	self, e := f.admin.Self(ctx)
	must(t, e)
	if self.ExternalSession == nil || self.ExternalSession.CheckMode != "refresh" || self.ExternalSession.RenewalAvailable || !self.ExternalSession.ExpiresAt.Equal(row.ExpiresAt) {
		t.Fatal("missing refresh was not visible immediately after login")
	}
	raw, e := json.Marshal(self)
	must(t, e)
	if strings.Contains(string(raw), *row.AccessCipher) || strings.Contains(string(raw), row.TokenHash) {
		t.Fatal("session presentation leaked token storage")
	}
	f.expire(login.Token)
	_, _, e = f.auth.Authenticate(context.Background(), login.Token)
	if !errors.Is(e, ErrUnauthenticated) || f.op[0].RefreshCalls.Load() != 0 {
		t.Fatal("missing refresh permitted renewal or expired access")
	}
}

func TestRealOPCapabilityDefaultScopes(t *testing.T) {
	f := setupScopes(t, nil, true, false)
	if strings.Join(f.rows[0].Scopes, " ") != "openid profile email offline_access" || strings.Join(f.rows[1].Scopes, " ") != "openid profile email" {
		t.Fatal("scope defaults did not follow introspection capability")
	}
	login := f.login(0)
	provider, e := f.providers.Get(f.ctx, f.rows[0].ID)
	must(t, e)
	if provider.RenewalStatus != "available" || provider.Version != f.rows[0].Version || provider.AuthRevision != f.rows[0].AuthRevision {
		t.Fatal("login observation changed configuration version or lost capability")
	}
	saved, e := f.providers.Save(f.ctx, provider.ID, providers.SaveInput{ExpectedVersion: provider.Version, Name: "Renamed", AllowJIT: true, Reason: "metadata only"}, false)
	must(t, e)
	if saved.RenewalStatus != "available" || saved.RenewalObservedAt == nil {
		t.Fatal("name edit discarded observation")
	}
	before := f.row(login.Token)
	if before.RefreshCipher == nil {
		t.Fatal("capability default did not obtain refresh token")
	}
	old, e := f.auth.vault.Open("oidc-refresh", sessionOwner(before), *before.RefreshCipher)
	must(t, e)
	f.expire(login.Token)
	_, after, e := f.auth.Authenticate(context.Background(), login.Token)
	must(t, e)
	if after.RefreshCipher == nil {
		t.Fatal("refresh response lost rotation")
	}
	rotated, e := f.auth.vault.Open("oidc-refresh", sessionOwner(after), *after.RefreshCipher)
	must(t, e)
	if string(old) == string(rotated) || f.op[0].RefreshCalls.Load() != 1 {
		t.Fatal("capability default did not rotate refresh token")
	}
	check, e := f.providers.Test(f.ctx, providers.TestInput{ID: saved.ID, ExpectedVersion: saved.Version, Connection: oidcclient.Connection{Issuer: saved.Issuer, ClientID: saved.ClientID, Scopes: []string{"openid", "profile", "email"}}})
	must(t, e)
	saved, e = f.providers.Save(f.ctx, saved.ID, providers.SaveInput{ExpectedVersion: saved.Version, CheckID: check.CheckID, Name: "Changed scope", AllowJIT: true, Reason: "explicit minimal scopes"}, false)
	must(t, e)
	if saved.RenewalStatus != "unverified" || saved.RenewalObservedAt != nil || saved.AuthRevision != provider.AuthRevision+1 {
		t.Fatal("connection edit retained stale observation")
	}
}

func TestProviderRenewalObservationAuditFailureRollsBackLogin(t *testing.T) {
	for _, scopes := range [][]string{nil, {"openid", "profile", "email"}} {
		f := setupScopes(t, scopes, true)
		start, e := f.auth.Start(context.Background(), f.rows[0].ID, "login", "")
		must(t, e)
		code := f.code(start, 0)
		const hook = "renewal:rollback"
		must(t, f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
			if tx.Statement.Table == "starter_identity_audit_events" {
				tx.AddError(errors.New("fixture audit failure"))
			}
		}))
		_, e = f.auth.Callback(context.Background(), f.rows[0].ID, start.State, start.State, code)
		must(t, f.db.Callback().Create().Remove(hook))
		if e == nil {
			t.Fatal("audit failure allowed login")
		}
		provider, e := f.providers.Get(f.ctx, f.rows[0].ID)
		must(t, e)
		if provider.RenewalStatus != "unverified" || provider.RenewalObservedAt != nil {
			t.Fatal("failed login retained observation")
		}
		for _, table := range []string{"starter_sessions", "starter_external_identities"} {
			var n int64
			must(t, f.db.Table(table).Count(&n).Error)
			if n != 0 {
				t.Fatal("failed login committed identity or session")
			}
		}
	}
}

func TestRealOPRefreshRotationNoIdTokenAndFailureClosed(t *testing.T) {
	f := setup(t, true)
	login := f.login(0)
	before := f.row(login.Token)
	if before.RefreshCipher == nil {
		t.Fatal("OP did not return refresh")
	}
	beforeToken, e := f.auth.vault.Open("oidc-refresh", sessionOwner(before), *before.RefreshCipher)
	must(t, e)
	f.expire(login.Token)
	_, after, e := f.auth.Authenticate(context.Background(), login.Token)
	must(t, e)
	if after.RefreshCipher == nil || *after.RefreshCipher == *before.RefreshCipher || !after.ExpiresAt.After(identitystore.Now()) || !after.AbsoluteExpiresAt.Equal(before.AbsoluteExpiresAt) {
		t.Fatal("refresh rotation/absolute expiry")
	}
	afterToken, e := f.auth.vault.Open("oidc-refresh", sessionOwner(after), *after.RefreshCipher)
	must(t, e)
	if string(beforeToken) == string(afterToken) {
		t.Fatal("OP did not rotate the actual refresh token")
	}
	if _, _, e := f.op[0].Store.GetRefreshTokenInfo(context.Background(), "fixture-client", string(beforeToken)); e == nil {
		t.Fatal("OP accepted consumed refresh token")
	}
	f.op[0].OmitRefreshIDToken.Store(true)
	f.expire(login.Token)
	_, _, e = f.auth.Authenticate(context.Background(), login.Token)
	must(t, e)
	f.op[0].Users.Disable("same-sub", true)
	f.expire(login.Token)
	_, _, e = f.auth.Authenticate(context.Background(), login.Token)
	if !errors.Is(e, oidcclient.ErrUnauthenticated) {
		t.Fatalf("disabled next refresh: %v", e)
	}
	var count int64
	must(t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", before.TokenHash).Count(&count).Error)
	if count != 0 {
		t.Fatal("rejected session survived")
	}
	f.op[0].Users.Disable("same-sub", false)
	login = f.login(0)
	f.expire(login.Token)
	f.op[0].Unavailable.Store(true)
	_, _, e = f.auth.Authenticate(context.Background(), login.Token)
	if !errors.Is(e, ErrUnavailable) {
		t.Fatalf("network failure: %v", e)
	}
	must(t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(login.Token)).Count(&count).Error)
	if count != 0 {
		t.Fatal("uncertain refresh survived")
	}
}
func TestRealOPRefreshLeaseConcurrentLogoutWins(t *testing.T) {
	f := setup(t, true)
	login := f.login(0)
	f.expire(login.Token)
	entered := make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	f.op[0].SetBeforeRefresh(func() { once.Do(func() { close(entered) }); <-release })
	done := make(chan error, 1)
	go func() { _, _, e := f.auth.Authenticate(context.Background(), login.Token); done <- e }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("refresh did not start")
	}
	_, _, e := f.auth.Authenticate(context.Background(), login.Token)
	if !errors.Is(e, ErrUnavailable) {
		t.Fatalf("concurrent refresh duplicated: %v", e)
	}
	must(t, f.auth.Logout(context.Background(), login.Token))
	close(release)
	if e := <-done; !errors.Is(e, ErrUnauthenticated) {
		t.Fatalf("logout lost: %v", e)
	}
	if f.op[0].RefreshCalls.Load() != 1 {
		t.Fatal("refresh token consumed twice")
	}
	var count int64
	must(t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(login.Token)).Count(&count).Error)
	if count != 0 {
		t.Fatal("deleted session resurrected")
	}
}
func TestRealOPExplicitLinkPurposeAndTombstone(t *testing.T) {
	f := setup(t, true)
	ctx := f.localContext()
	if _, e := f.auth.Start(ctx, f.rows[0].ID, "link", "incorrect-password"); !errors.Is(e, passwordauth.ErrInvalidCurrentPassword) {
		t.Fatal("wrong reauthentication classification", e)
	}
	var count int64
	must(t, f.db.Model(&identitystore.Session{}).Where("token_hash=?", identity.Authentication(ctx).SessionHash).Count(&count).Error)
	if count != 1 {
		t.Fatal("wrong reauthentication removed local session")
	}
	start, e := f.auth.Start(ctx, f.rows[0].ID, "link", newPassword)
	must(t, e)
	code := f.code(start, 0)
	// A callback cannot use a different provider or a missing browser cookie.
	_, e = f.auth.Callback(context.Background(), f.rows[0].ID, start.State, "", code)
	if !errors.Is(e, ErrUnauthenticated) {
		t.Fatal("missing state cookie accepted")
	}
	result, e := f.auth.Callback(context.Background(), f.rows[0].ID, start.State, start.State, code)
	must(t, e)
	if !result.LinkPending || result.Token != "" {
		t.Fatal("link issued login session")
	}
	must(t, f.auth.Complete(ctx, start.State))
	if e := f.auth.Complete(ctx, start.State); !errors.Is(e, ErrUnauthenticated) {
		t.Fatal("complete replay")
	}
	login := f.login(0)
	row := f.row(login.Token)
	if row.AccountID != f.platform.ID {
		t.Fatal("explicit link changed UUID")
	}
	var external identitystore.ExternalIdentity
	must(t, f.db.Where("id=?", *row.ExternalIdentityID).Take(&external).Error)
	var account identitystore.Account
	must(t, f.db.Where("id=?", f.platform.ID).Take(&account).Error)
	must(t, f.admin.Unlink(ctx, account.ID, external.ID, identityadmin.UnlinkInput{Version: external.Version, AccountVersion: account.Version, Reason: "fixture unlink"}))
	_, _, e = f.auth.Authenticate(context.Background(), login.Token)
	if !errors.Is(e, ErrUnauthenticated) {
		t.Fatal("unlink retained session")
	}
	start, e = f.auth.Start(context.Background(), f.rows[0].ID, "login", "")
	must(t, e)
	code = f.code(start, 0)
	_, e = f.auth.Callback(context.Background(), f.rows[0].ID, start.State, start.State, code)
	if !errors.Is(e, ErrUnauthenticated) {
		t.Fatalf("unlinked pair JIT recreated: %v", e)
	}
}
func TestProviderReceiptsSecretAndNonConnectionEdits(t *testing.T) {
	f := setup(t, true)
	row := f.rows[0]
	raw, e := json.Marshal(row)
	must(t, e)
	if strings.Contains(string(raw), "fixture-secret") || strings.Contains(string(raw), "cipher") || strings.Contains(string(raw), "keyId") {
		t.Fatal("provider leaked secret material")
	}
	saved, e := f.providers.Save(f.ctx, row.ID, providers.SaveInput{ExpectedVersion: row.Version, Name: "新名称", AllowJIT: false, Reason: "metadata only"}, false)
	must(t, e)
	if saved.AuthRevision != row.AuthRevision {
		t.Fatal("metadata revoked credentials")
	}
	changed := oidcclient.Connection{Issuer: row.Issuer, ClientID: "changed", ClientSecret: "changed-secret"}
	_, e = f.providers.Save(f.ctx, row.ID, providers.SaveInput{ExpectedVersion: saved.Version, Name: "绕过测试", Reason: "attempt", Connection: &changed}, false)
	if !errors.Is(e, access.ErrConflict) {
		t.Fatalf("untested connection accepted: %v", e)
	}
	must(t, f.providers.Disable(f.ctx, row.ID, providers.StateInput{Version: saved.Version, Reason: "offline disable"}))
	_, e = f.providers.Save(f.ctx, row.ID, providers.SaveInput{ExpectedVersion: saved.Version + 1, Name: "enable", Reason: "attempt"}, true)
	if !errors.Is(e, access.ErrConflict) {
		t.Fatalf("enable without fresh test: %v", e)
	}
}

func TestProviderReceiptActorCandidateExpiryReplayAndAuditRollback(t *testing.T) {
	f := setup(t, true)
	connection := oidcclient.Connection{Issuer: f.servers[0].URL, ClientID: "fixture-client", ClientSecret: "fixture-secret"}
	original := f.rows[0]
	test := func() providers.CheckResult {
		check, e := f.providers.Test(f.ctx, providers.TestInput{ID: original.ID, ExpectedVersion: original.Version, Connection: connection})
		must(t, e)
		return check
	}
	input := func(check providers.CheckResult) providers.SaveInput {
		return providers.SaveInput{ExpectedVersion: original.Version, CheckID: check.CheckID, Name: "Receipt checked", AllowJIT: true, Reason: "explicit receipt acceptance"}
	}
	other, e := f.admin.CreateAccount(f.ctx, "", identityadmin.AccountInput{Username: "second.platform", DisplayName: "Second platform", TemporaryPassword: oldPassword, Reason: "receipt actor fixture"})
	must(t, e)
	roles, e := f.admin.PlatformRoles(f.ctx)
	must(t, e)
	_, e = f.admin.SetPlatformAssignments(f.ctx, other.ID, identityadmin.PlatformSetInput{RoleIDs: []string{roles[0].ID}, AssignmentVersion: 1, Reason: "second actor"})
	must(t, e)
	otherCtx := identity.WithPrincipal(context.Background(), identity.GVA(other.ID))
	check := test()
	if _, e = f.providers.Save(otherCtx, original.ID, input(check), false); !errors.Is(e, access.ErrConflict) {
		t.Fatalf("cross-actor receipt accepted: %v", e)
	}
	changed := input(check)
	different := connection
	different.ClientID = "other-client"
	changed.Connection = &different
	if _, e = f.providers.Save(f.ctx, original.ID, changed, false); !errors.Is(e, access.ErrConflict) {
		t.Fatalf("candidate substitution accepted: %v", e)
	}
	must(t, f.db.Model(&identitystore.ProviderCheck{}).Where("id=?", check.CheckID).Updates(map[string]any{"checked_at": identitystore.Now().Add(-2 * time.Minute), "expires_at": identitystore.Now().Add(-time.Minute)}).Error)
	if _, e = f.providers.Save(f.ctx, original.ID, input(check), false); !errors.Is(e, access.ErrConflict) {
		t.Fatalf("expired receipt accepted: %v", e)
	}
	check = test()
	const hook = "provider:audit-rollback"
	must(t, f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == "starter_identity_audit_events" {
			tx.AddError(errors.New("fixture audit failure"))
		}
	}))
	_, e = f.providers.Save(f.ctx, original.ID, input(check), false)
	if e == nil {
		t.Fatal("audit failure accepted provider update")
	}
	must(t, f.db.Callback().Create().Remove(hook))
	var retained int64
	must(t, f.db.Model(&identitystore.ProviderCheck{}).Where("id=?", check.CheckID).Count(&retained).Error)
	if retained != 1 {
		t.Fatal("failed transaction consumed receipt")
	}
	current, e := f.providers.Get(f.ctx, original.ID)
	must(t, e)
	if current.Version != original.Version {
		t.Fatal("failed transaction changed provider")
	}
	_, e = f.providers.Save(f.ctx, original.ID, input(check), false)
	must(t, e)
	if _, e = f.providers.Save(f.ctx, original.ID, input(check), false); !errors.Is(e, access.ErrConflict) {
		t.Fatalf("receipt replay accepted: %v", e)
	}
}

func TestConcurrentProvidersCannotRemoveLastAdministratorLogin(t *testing.T) {
	f := setup(t, true, false)
	roles, e := f.admin.PlatformRoles(f.ctx)
	must(t, e)
	for i := range f.rows {
		login := f.login(i)
		account := f.row(login.Token).AccountID
		_, e = f.admin.SetPlatformAssignments(f.ctx, account, identityadmin.PlatformSetInput{RoleIDs: []string{roles[0].ID}, AssignmentVersion: 1, Reason: "verified external administrator"})
		must(t, e)
	}
	key := []byte(strings.Repeat("o", identitystore.EncryptionKeyBytes))
	vault, e := identitystore.NewVault(key)
	must(t, e)
	strict := identityadmin.New(f.db, access.CoreCatalog(), "oidc", false)
	service, e := providers.New(strict, vault, oidchttp.Policy{Development: true})
	must(t, e)
	start := make(chan struct{})
	results := make(chan error, 2)
	for _, p := range f.rows {
		go func(p identitystore.Provider) {
			<-start
			results <- service.Disable(f.ctx, p.ID, providers.StateInput{Version: p.Version, Reason: "concurrent disable"})
		}(p)
	}
	close(start)
	passed, denied := 0, 0
	for range f.rows {
		e := <-results
		if e == nil {
			passed++
		} else if errors.Is(e, access.ErrConflict) {
			denied++
		} else {
			t.Fatal(e)
		}
	}
	if passed != 1 || denied != 1 {
		t.Fatalf("last login path lost: accepted=%d refused=%d", passed, denied)
	}
	var remaining int64
	must(t, f.db.Model(&identitystore.Provider{}).Where("enabled=TRUE").Count(&remaining).Error)
	if remaining != 1 {
		t.Fatal("provider disable rollback did not preserve login path")
	}
}

func TestExternalEmailVerificationControlsDirectoryMatching(t *testing.T) {
	f := setup(t, true)
	result := f.login(0)
	session := f.row(result.Token)
	_, e := f.admin.CreateTenant(f.ctx, identityadmin.TenantInput{ID: "email-test", DisplayName: "Email test", InitialOwnerAccountID: f.platform.ID, Reason: "directory fixture"})
	must(t, e)
	for _, verified := range []*bool{nil, ptrBool(false), ptrBool(true)} {
		must(t, identitystore.Locked(context.Background(), f.db, func(tx *gorm.DB) error {
			if e := tx.Model(&identitystore.ExternalIdentity{}).Where("id=?", *session.ExternalIdentityID).Update("external_email_verified", verified).Error; e != nil {
				return e
			}
			return identityadmin.ProjectProfile(tx, session.AccountID)
		}))
		expected := 0
		if verified != nil && *verified {
			expected = 1
		}
		platform, e := f.admin.Accounts(f.ctx, "same@fixture.test", 100, 0)
		must(t, e)
		tenant, e := f.admin.SearchAccounts(f.ctx, "email-test", "same@fixture.test", 100, 0)
		must(t, e)
		if len(platform) != expected || len(tenant) != expected {
			t.Fatal("unverified email directory match", len(platform), len(tenant), expected)
		}
		byName, e := f.admin.Accounts(f.ctx, "外部", 100, 0)
		must(t, e)
		if len(byName) != 1 || byName[0].EmailUnverified != (expected == 0) {
			t.Fatal("profile projection missing verification status", byName)
		}
		byNameTenant, e := f.admin.SearchAccounts(f.ctx, "email-test", "外部", 100, 0)
		must(t, e)
		if len(byNameTenant) != 1 || byNameTenant[0].EmailUnverified != (expected == 0) {
			t.Fatal("directory projection missing verification status")
		}
		selfCtx := identity.WithPrincipal(context.Background(), identity.GVA(session.AccountID))
		self, e := f.admin.Self(selfCtx)
		must(t, e)
		if self.Account.EmailUnverified != (expected == 0) {
			t.Fatal("self projection missing verification status")
		}
		detail, e := f.admin.Account(f.ctx, session.AccountID)
		must(t, e)
		if detail.EmailUnverified != (expected == 0) {
			t.Fatal("detail projection missing verification status")
		}
	}
}
func ptrBool(v bool) *bool { return &v }

func TestRealOPIndependentCallbacks(t *testing.T) {
	f := setup(t, false, false)
	ctx := context.Background()
	a, err := f.auth.Start(ctx, f.rows[0].ID, "login", "")
	must(t, err)
	b, err := f.auth.Start(ctx, f.rows[1].ID, "login", "")
	must(t, err)
	codeA, codeB := f.code(a, 0), f.code(b, 1)
	reject := func(provider, state, cookie, code string) {
		t.Helper()
		if _, err := f.auth.Callback(ctx, provider, state, cookie, code); !errors.Is(err, ErrUnauthenticated) {
			t.Fatalf("unexpected callback result: %v", err)
		}
	}
	reject(f.rows[0].ID, a.State, b.State, codeA)
	reject(f.rows[1].ID, a.State, a.State, codeA)
	// Complete in reverse order. Neither the rejected mismatch nor the other
	// provider's completed callback should consume A's valid pending flow.
	second, err := f.auth.Callback(ctx, f.rows[1].ID, b.State, b.State, codeB)
	must(t, err)
	first, err := f.auth.Callback(ctx, f.rows[0].ID, a.State, a.State, codeA)
	must(t, err)
	if f.row(first.Token).AccountID == f.row(second.Token).AccountID {
		t.Fatal("issuer bindings merged")
	}
	reject(f.rows[0].ID, a.State, a.State, codeA)
	reject(f.rows[1].ID, b.State, b.State, codeB)
}

func TestLiveIdentityReadUnavailablePreservesSession(t *testing.T) {
	f := setup(t, false)
	login := f.login(0)
	ctx, _, err := f.auth.Authenticate(context.Background(), login.Token)
	must(t, err)
	var fail string
	must(t, f.db.Callback().Query().Before("gorm:query").Register("unavailable", func(tx *gorm.DB) {
		if fail != "" && tx.Statement.Schema != nil && tx.Statement.Schema.Table == fail {
			tx.AddError(errors.New("temporary read failure"))
		}
	}))
	fail = "starter_external_identities"
	if _, _, err := f.auth.Authenticate(context.Background(), login.Token); !errors.Is(err, ErrUnavailable) {
		t.Errorf("external identity unavailable, got %v", err)
	}
	for _, table := range []string{"starter_sessions", "starter_oidc_providers"} {
		fail = table
		if _, err := f.admin.Self(ctx); !errors.Is(err, identitystore.ErrUnavailable) {
			t.Errorf("profile %s unavailable, got %v", table, err)
		}
	}
	fail = ""
	ctx, _, err = f.auth.Authenticate(context.Background(), login.Token)
	must(t, err)
	_, err = f.admin.Self(ctx)
	must(t, err)
}
