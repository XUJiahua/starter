package main

import (
	"context"
	"encoding/json"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	starterdb "github.com/XUJiahua/starter/server/internal/starter/dbopen"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestOfflineIdentityResetCommandRequiresStoppedAcknowledgement(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "identity.sqlite")
	t.Setenv("STARTER_DATABASE_DSN", path)
	oldArgs, oldOut := os.Args, os.Stdout
	t.Cleanup(func() { os.Args = oldArgs; os.Stdout = oldOut })
	report, e := os.Create(filepath.Join(root, "reset-report.json"))
	if e != nil {
		t.Fatal(e)
	}
	defer report.Close()
	os.Stdout = report
	invoke := func(args ...string) error {
		os.Args = append([]string{"starterctl", "identity-sessions-reset", "-driver", "sqlite"}, args...)
		return run()
	}
	os.Args = []string{"starterctl", "install", "-driver", "sqlite"}
	if e = run(); e != nil {
		t.Fatal(e)
	}
	db, e := gorm.Open(starterdb.SQLite(path), &gorm.Config{Logger: logger.Discard})
	if e != nil {
		t.Fatal(e)
	}
	pool, e := db.DB()
	if e != nil {
		t.Fatal(e)
	}
	defer pool.Close()
	seedResetIdentity(t, db)
	if e = invoke(); e == nil {
		t.Fatal("reset without acknowledgement accepted")
	}
	var count int64
	if e = db.Table("starter_sessions").Count(&count).Error; e != nil || count != 3 {
		t.Fatal("rejected reset mutated sessions")
	}
	if e = invoke("-ack-stopped"); e != nil {
		t.Fatal(e)
	}
	if e = db.Table("starter_sessions").Count(&count).Error; e != nil || count != 0 {
		t.Fatal("sessions survived reset")
	}
	if e = db.Table("starter_oidc_provider_checks").Count(&count).Error; e != nil || count != 0 {
		t.Fatal("provider checks survived reset")
	}
	if e = db.Table("starter_oidc_providers").Where("client_secret_cipher=? AND secret_key_id=?", "preserved-cipher", "preserved-key").Count(&count).Error; e != nil || count != 1 {
		t.Fatal("provider secret configuration was destroyed")
	}
	if e = db.Table("starter_oidc_flows").Count(&count).Error; e != nil || count != 0 {
		t.Fatal("flows survived reset")
	}
	if _, e = report.Seek(0, 0); e != nil {
		t.Fatal(e)
	}
	var result struct {
		Sessions       int64  `json:"revokedSessions"`
		Flows          int64  `json:"revokedFlows"`
		ProviderChecks int64  `json:"revokedProviderChecks"`
		AuditID        string `json:"auditId"`
	}
	if e = json.NewDecoder(report).Decode(&result); e != nil || result.Sessions != 3 || result.Flows != 2 || result.ProviderChecks != 1 || result.AuditID == "" {
		t.Fatal("invalid structured reset report")
	}
}

// Explicit disposable records, not an authentication implementation or public seed.
func seedResetIdentity(t *testing.T, db *gorm.DB) {
	t.Helper()
	now := time.Now().UTC()
	account := identitystore.Account{ID: uuid.NewString(), Enabled: true, Version: 1, PlatformAssignmentVersion: 1, CreatedAt: now, UpdatedAt: now}
	provider := identitystore.Provider{ID: uuid.NewString(), Name: "Reset fixture", Issuer: "https://reset.invalid", ClientID: "fixture", ClientSecretCipher: "preserved-cipher", SecretKeyID: "preserved-key", Enabled: true, AllowJIT: true, DisplayNameClaim: "name", EmailClaim: "email", EmailVerifiedClaim: "email_verified", ScopesJSON: `["openid"]`, TokenAuthMethod: "client_secret_basic", SigningAlgsJSON: `["RS256"]`, AuthParamsJSON: `{}`, DiscoveryJSON: `{}`, JWKSJSON: `{}`, SessionCheckMode: "refresh", RenewalStatus: "unverified", Version: 1, AuthRevision: 1, LastCheckedAt: now, CreatedBy: "operator:fixture", CreatedAt: now, UpdatedAt: now}
	nowHash := strings.Repeat("a", 64)
	external := identitystore.ExternalIdentity{ID: uuid.NewString(), AccountID: &account.ID, ProviderID: provider.ID, Issuer: provider.Issuer, ExternalSubject: "fixture-subject", LinkState: "bound", Version: 1, CreatedAt: now, LinkedAt: now}
	cipher, refresh, mode, nonce := "fixture-access", "fixture-refresh", "refresh", "fixture-nonce"
	revision := int64(1)
	for _, row := range []any{&account, &provider, &external, &identitystore.Session{TokenHash: strings.Repeat("a", 64), AccountID: account.ID, Kind: "local", Version: 1, CreatedAt: now, ExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(time.Hour)}, &identitystore.Flow{StateHash: strings.Repeat("b", 64), ProviderID: provider.ID, ProviderVersion: 1, Nonce: "fixture-nonce", Verifier: "fixture-verifier", Purpose: "login", ExpiresAt: now.Add(time.Hour)}, &identitystore.Session{TokenHash: strings.Repeat("e", 64), AccountID: account.ID, Kind: "password_change", Version: 1, CreatedAt: now, ExpiresAt: now.Add(time.Hour), AbsoluteExpiresAt: now.Add(time.Hour)}, &identitystore.Session{TokenHash: strings.Repeat("f", 64), AccountID: account.ID, Kind: "oidc", AuthProfile: "control", ExternalIdentityID: &external.ID, ProviderID: &provider.ID, ProviderAuthRevision: &revision, AccessCipher: &cipher, RefreshCipher: &refresh, OIDCCheckMode: &mode, OIDCNonce: &nonce, Version: 1, CreatedAt: now, ExpiresAt: now.Add(time.Minute), AbsoluteExpiresAt: now.Add(time.Hour)}, &identitystore.Flow{StateHash: strings.Repeat("1", 64), AuthProfile: "control", ProviderID: provider.ID, ProviderVersion: 1, Nonce: "link-nonce", Verifier: "link-verifier", Purpose: "link", InitiatorAccountID: &account.ID, InitiatorSessionHash: &nowHash, InitiatorCredentialVersion: &revision, ReauthenticatedAt: &now, ExpiresAt: now.Add(time.Hour)}, &identitystore.ProviderCheck{ID: uuid.NewString(), ActorAccountID: account.ID, CandidateProviderID: uuid.NewString(), CandidateHMAC: strings.Repeat("c", 64), CandidateCipher: "check-cipher", SecretKeyID: "preserved-key", SSRFPolicyHash: strings.Repeat("d", 64), CheckedAt: now, ExpiresAt: now.Add(time.Hour)}} {
		if e := db.WithContext(context.Background()).Create(row).Error; e != nil {
			t.Fatal("current identity fixture failed", e)
		}
	}
}
