package providers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcfixture"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
	"gorm.io/gorm"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

type fixture struct {
	db     *gorm.DB
	s      *Service
	ctx    context.Context
	issuer string
	conn   oidcclient.Connection
}

// mode "oidc" leaves the platform administrator no local login path.
func setup(t *testing.T, mode string) fixture {
	t.Helper()
	db := testutil.Open(t)
	must(t, migrate.Install(context.Background(), db))
	admin := identityadmin.New(db, access.CoreCatalog(), "mixed", true)
	platform, err := admin.Init(context.Background(), identityadmin.AccountInput{Username: "platform", DisplayName: "平台", TemporaryPassword: "fixture-password-123!", Reason: "disposable fixture"})
	must(t, err)
	if mode != "mixed" {
		admin = identityadmin.New(db, access.CoreCatalog(), mode, false)
	}
	vault, err := identitystore.NewVault([]byte(strings.Repeat("p", identitystore.EncryptionKeyBytes)))
	must(t, err)
	s, err := New(admin, vault, oidchttp.Policy{Development: true})
	must(t, err)
	server := httptest.NewUnstartedServer(nil)
	op, err := oidcfixture.New("http://"+server.Listener.Addr().String(), "fixture-client", "fixture-secret", "http://127.0.0.1:1/cb", oidcfixture.NewUsers(), false)
	must(t, err)
	server.Config.Handler = op.Handler
	server.Start()
	t.Cleanup(server.Close)
	ctx := identity.WithAuthentication(identity.WithPrincipal(context.Background(), identity.GVA(platform.ID)), identity.AuthenticationInfo{Kind: "local"})
	return fixture{db: db, s: s, ctx: ctx, issuer: server.URL, conn: oidcclient.Connection{Issuer: server.URL, ClientID: "fixture-client", ClientSecret: "fixture-secret"}}
}

func (f fixture) saved(t *testing.T) identitystore.Provider {
	t.Helper()
	check, err := f.s.Test(f.ctx, TestInput{Connection: f.conn})
	must(t, err)
	p, err := f.s.Save(f.ctx, check.ProviderID, SaveInput{CheckID: check.CheckID, Name: "测试", Reason: "fixture"}, true)
	must(t, err)
	return p
}

func TestReceiptBindsSubmittedConnection(t *testing.T) {
	f := setup(t, "mixed")
	check, err := f.s.Test(f.ctx, TestInput{Connection: f.conn})
	must(t, err)
	tampered := f.conn
	tampered.ClientID = "other-client"
	if _, err := f.s.Save(f.ctx, check.ProviderID, SaveInput{CheckID: check.CheckID, Name: "测试", Reason: "tamper", Connection: &tampered}, true); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("tampered connection accepted with receipt: %v", err)
	}
	var stored identitystore.ProviderCheck
	must(t, f.db.Where("id=?", check.CheckID).Take(&stored).Error)
	must(t, f.db.Model(&stored).Update("candidate_hmac", strings.Repeat("0", 64)).Error)
	if _, err := f.s.Save(f.ctx, check.ProviderID, SaveInput{CheckID: check.CheckID, Name: "测试", Reason: "forged mac"}, true); !errors.Is(err, access.ErrConflict) {
		t.Fatalf("forged receipt MAC accepted: %v", err)
	}
	var n int64
	must(t, f.db.Model(&identitystore.Provider{}).Count(&n).Error)
	if n != 0 {
		t.Fatal("provider saved from a rejected receipt")
	}
}

func TestIssuerIsImmutableAndPolicyReasons(t *testing.T) {
	f := setup(t, "mixed")
	p := f.saved(t)
	moved := f.conn
	moved.Issuer = f.issuer + "/elsewhere"
	if _, err := f.s.Test(f.ctx, TestInput{ID: p.ID, ExpectedVersion: p.Version, Connection: moved}); access.ReasonCode(err) != "issuer_immutable" {
		t.Fatalf("issuer change on test: %v", err)
	}
	if _, err := f.s.Save(f.ctx, p.ID, SaveInput{ExpectedVersion: p.Version, Name: "测试", Reason: "move", Connection: &moved}, false); !errors.Is(err, access.ErrConflict) && !errors.Is(err, access.ErrInvalid) {
		t.Fatalf("issuer change on save: %v", err)
	}
	strict, err := New(f.s.admin, f.s.vault, oidchttp.Policy{})
	must(t, err)
	if _, err := strict.Test(f.ctx, TestInput{Connection: f.conn}); access.ReasonCode(err) != "issuer_policy" || !errors.Is(err, oidcclient.ErrInvalid) {
		t.Fatalf("plain-http loopback issuer under production policy: %v", err)
	}
	slash := f.conn
	slash.Issuer += "/"
	if _, err := f.s.Test(f.ctx, TestInput{Connection: slash}); access.ReasonCode(err) != "issuer_mismatch" || !errors.Is(err, oidcclient.ErrInvalid) {
		t.Fatalf("issuer mismatch: %v", err)
	}
	broken := f.conn
	broken.ClientSecret = ""
	if _, err := f.s.Test(f.ctx, TestInput{Connection: broken}); access.ReasonCode(err) != "connection_invalid" {
		t.Fatalf("missing secret: %v", err)
	}
}

func TestDisableKeepsLastPlatformLoginPath(t *testing.T) {
	f := setup(t, "mixed")
	p := f.saved(t)
	// Bind the platform administrator to this provider as its only login path.
	account := mustAccount(t, f)
	now := identitystore.Now()
	must(t, f.db.Create(&identitystore.ExternalIdentity{ID: "4d6f1c0e-8a43-4ad2-9d54-1b0d7a2b8a11", AccountID: &account, ProviderID: p.ID, Issuer: p.Issuer, ExternalSubject: "admin-sub", LinkState: "bound", AuthenticatedAuthRevision: &p.AuthRevision, AuthenticatedAt: &now, Version: 1, CreatedAt: now}).Error)
	oidcOnly := setupService(t, f, "oidc")
	err := oidcOnly.Disable(f.ctx, p.ID, StateInput{Version: p.Version, Reason: "would lock out"})
	var protection *identityadmin.ProtectionError
	if !errors.As(err, &protection) || !protection.LoginPath {
		t.Fatalf("disabled the last platform login path: %v", err)
	}
	if err := f.s.Disable(f.ctx, p.ID, StateInput{Version: p.Version, Reason: "local login remains"}); err != nil {
		t.Fatalf("mixed mode keeps local login: %v", err)
	}
}

func mustAccount(t *testing.T, f fixture) string {
	t.Helper()
	var a identitystore.Account
	must(t, f.db.Take(&a).Error)
	return a.ID
}

func setupService(t *testing.T, f fixture, mode string) *Service {
	t.Helper()
	s, err := New(identityadmin.New(f.db, access.CoreCatalog(), mode, false), f.s.vault, oidchttp.Policy{Development: true})
	must(t, err)
	return s
}

func TestDiscoveryPersistsOptionalEndSessionEndpoint(t *testing.T) {
	f := setup(t, "mixed")
	p := f.saved(t)
	var metadata oidcclient.Metadata
	must(t, json.Unmarshal([]byte(p.DiscoveryJSON), &metadata))
	if metadata.EndSessionEndpoint == "" {
		t.Fatal("supported fixture did not persist end_session_endpoint")
	}
	server := httptest.NewUnstartedServer(nil)
	users := oidcfixture.NewUsers(oidcfixture.User{ID: "no-end", Username: "external", Password: "fixture-password-123!", FirstName: "No", LastName: "End", Email: "no@end.test", EmailVerified: true})
	op, err := oidcfixture.NewWithOptions("http://"+server.Listener.Addr().String(), "no-end-client", "no-end-secret", "http://127.0.0.1:1/cb", users, false, true)
	must(t, err)
	server.Config.Handler = op.Handler
	server.Start()
	t.Cleanup(server.Close)
	check, err := f.s.Test(f.ctx, TestInput{Connection: oidcclient.Connection{Issuer: server.URL, ClientID: "no-end-client", ClientSecret: "no-end-secret"}})
	must(t, err)
	saved, err := f.s.Save(f.ctx, check.ProviderID, SaveInput{CheckID: check.CheckID, Name: "无统一退出", Reason: "fixture"}, true)
	must(t, err)
	metadata = oidcclient.Metadata{}
	must(t, json.Unmarshal([]byte(saved.DiscoveryJSON), &metadata))
	if metadata.EndSessionEndpoint != "" {
		t.Fatal("unsupported provider unexpectedly persisted end_session_endpoint")
	}
}
