package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/testfixture"
)

func TestAgentPreparationIsNonSecretAndDoesNotExpandLocalHostnameACL(t *testing.T) {
	f := setupService(t)
	saved, err := f.s.CreateSetup(f.alice, "alpha", setupInput(registerEntries(t, f)))
	if err != nil {
		t.Fatal(err)
	}
	f.removePermission(t, "tunnel.agents.credential")
	f.removePermission(t, "tunnel.applications.probe")
	m := &Module{service: f.s, options: ModuleOptions{ConsoleURL: f.s.options.ConsoleURL, Build: testConnectionHello().Info}}
	prep, err := m.prepareAgent(f.alice, "alpha", saved.Setup.ID)
	if err != nil || !prep.RequiresLocalApproval || !prep.ACL.NeedsLocalDNS || prep.ACL.SuggestedCIDR != "" || len(prep.Config.Rules) != 1 || prep.Config.Rules[0].CIDR != "" {
		t.Fatal("preparation silently broadened unresolved private ACL", err)
	}
	if prep.Artifact != nil || prep.Code != "approved_artifact_unavailable" {
		t.Fatal("unavailable release claimed ready")
	}
	if _, err = f.s.RegistrationStatus(f.alice, "alpha", saved.Agent.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("preparation inferred credential permission")
	}
	if _, err = m.prepareAgent(f.bob, "alpha", saved.Setup.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("same tenant foreign owner's preparation exposed")
	}
	if _, err = m.prepareAgent(f.alice, "beta", saved.Setup.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign tenant preparation exposed")
	}
	if _, err = m.prepareAgent(context.Background(), "alpha", saved.Setup.ID); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatal("anonymous preparation exposed")
	}
	f.removePermission(t, "tunnel.agents.artifact")
	if _, err = m.prepareAgent(f.alice, "alpha", saved.Setup.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("artifact action inferred from ordinary read")
	}
}

func TestRegistrationSeparatesRetainedCredentialsFromDisabledResources(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	check := func(state string, siteEnabled, agentEnabled bool) {
		t.Helper()
		got, err := f.s.RegistrationStatus(f.alice, "alpha", agent.ID)
		if err != nil || got.State != state || got.SiteEnabled != siteEnabled || got.AgentEnabled != agentEnabled {
			t.Fatalf("registration and availability disagree for %s: %v", state, err)
		}
	}
	setSite := func(enabled bool) {
		t.Helper()
		var err error
		site, err = f.s.UpdateSite(f.alice, "alpha", site.ID, SiteInput{Title: site.Title, Enabled: enabled}, site.Version)
		if err != nil {
			t.Fatal(err)
		}
	}
	material, err := f.s.RotateAgent(f.alice, "alpha", agent.ID, agent.Version)
	if err != nil {
		t.Fatal(err)
	}
	check("issued", true, true)
	setSite(false)
	check("issued", false, true)
	m := &Module{service: f.s}
	if status, err := m.agentStatus(f.alice, agent); err != nil || status.State != "site_disabled" || status.Online {
		t.Fatal("disabled site masked by unregistered device")
	}
	if _, err = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, material.Token); !errors.Is(err, ErrDeviceAuthentication) {
		t.Fatal("registration accepted at a disabled site")
	}
	setSite(true)
	if _, err = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, material.Token); err != nil {
		t.Fatal(err)
	}
	check("registered", true, true)
	setSite(false)
	check("registered", false, true)
	setSite(true)
	check("registered", true, true)
	if _, err = f.s.UpdateAgent(f.alice, "alpha", agent.ID, AgentInput{Title: agent.Title, Enabled: false}, material.Version+1); err != nil {
		t.Fatal(err)
	}
	check("not_issued", true, false)
}

func TestRegistrationConfirmationNeverReissuesOneTimeMaterial(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	material, err := f.s.RotateAgent(f.alice, "alpha", agent.ID, agent.Version)
	if err != nil {
		t.Fatal(err)
	}
	status, err := f.s.RegistrationStatus(f.alice, "alpha", agent.ID)
	if err != nil || status.State != "issued" || status.ControlOrigin == "" || status.ControlOrigin != f.s.options.ConsoleURL || material.ControlOrigin != status.ControlOrigin || status.AgentVersion != material.Version || status.Generation != material.Generation || status.ExpiresAt == nil {
		t.Fatal("unknown issuance cannot be authoritatively confirmed")
	}
	b, _ := json.Marshal(status)
	if strings.Contains(string(b), material.Token) || strings.Contains(string(b), "token") || strings.Contains(string(b), "secret") {
		t.Fatal("confirmation exposed one-time material")
	}
	if _, err = f.s.RegistrationStatus(f.bob, "alpha", agent.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign owner inspected registration")
	}
	if err = f.db.Model(&enrollment{}).Where("agent_id = ?", agent.ID).Update("expires_at", time.Now().UTC().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	status, err = f.s.RegistrationStatus(f.alice, "alpha", agent.ID)
	if err != nil || status.State != "expired" {
		t.Fatal("expired material not distinguishable")
	}
	next, err := f.s.RotateAgent(f.alice, "alpha", agent.ID, status.AgentVersion)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, material.Token); !errors.Is(err, ErrDeviceAuthentication) {
		t.Fatal("old material accepted after explicit new generation")
	}
	if _, err = f.s.RegisterAgent(context.Background(), "alpha", site.ID, agent.ID, next.Token); err != nil {
		t.Fatal(err)
	}
	status, err = f.s.RegistrationStatus(f.alice, "alpha", agent.ID)
	if err != nil || status.State != "registered" || status.AgentVersion != next.Version+1 {
		t.Fatal("server result did not distinguish registered from local file success")
	}
}

func TestPreparationAndCredentialHandoffUseComplementaryLivePermissions(t *testing.T) {
	f := setupService(t)
	saved, err := f.s.CreateSetup(f.alice, "alpha", setupInput(registerEntries(t, f)))
	if err != nil {
		t.Fatal(err)
	}
	catalog := access.CoreCatalog()
	catalog.Modules = append(catalog.Modules, Spec)
	reads := func() map[string]string {
		return map[string]string{"tunnel.sites.read": "tenant", "tunnel.agents.read": "tenant", "tunnel.applications.read": "tenant"}
	}
	preparer := reads()
	preparer["tunnel.agents.artifact"] = "tenant"
	registrar := reads()
	registrar["tunnel.agents.credential"] = "tenant"
	first, _ := identity.FromContext(f.alice)
	second, _ := identity.FromContext(f.bob)
	if _, err = testfixture.SetPermissions(f.alice, f.db, catalog, "alpha", first.Subject, preparer); err != nil {
		t.Fatal(err)
	}
	if _, err = testfixture.SetPermissions(f.bob, f.db, catalog, "alpha", second.Subject, registrar); err != nil {
		t.Fatal(err)
	}
	m := &Module{service: f.s, options: ModuleOptions{ConsoleURL: f.s.options.ConsoleURL, Build: testConnectionHello().Info}}
	if _, err = m.prepareAgent(f.alice, "alpha", saved.Setup.ID); err != nil {
		t.Fatal("preparer cannot prepare without credential", err)
	}
	if _, err = f.s.RotateAgent(f.alice, "alpha", saved.Agent.ID, saved.Agent.Version); !errors.Is(err, ErrForbidden) {
		t.Fatal("preparation granted credential authority")
	}
	if _, err = m.prepareAgent(f.bob, "alpha", saved.Setup.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("credential authority granted artifact permission")
	}
	if _, err = f.s.RegistrationStatus(f.bob, "alpha", saved.Agent.ID); err != nil {
		t.Fatal("registrar cannot confirm material state", err)
	}
	if _, err = f.s.RotateAgent(f.bob, "alpha", saved.Agent.ID, saved.Agent.Version); err != nil {
		t.Fatal("complementary registrar cannot independently issue material", err)
	}
}

// TIMESTAMP stores wall-clock fields, so every fixture write follows the same
// UTC contract as the production enrollment writer, independent of host TZ.
func TestRegistrationExpiryTimestampRoundTripUsesUTC(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	if _, err := f.s.RotateAgent(f.alice, "alpha", agent.ID, agent.Version); err != nil {
		t.Fatal(err)
	}
	expired := time.Now().UTC().Add(-time.Hour).Truncate(time.Microsecond)
	local := expired.In(time.FixedZone("synthetic-east-eight", 8*60*60))
	if f.db.Dialector.Name() == "postgres" {
		if err := f.db.Model(&enrollment{}).Where("agent_id = ?", agent.ID).Update("expires_at", local).Error; err != nil {
			t.Fatal(err)
		}
		var stored enrollment
		if err := f.db.Where("agent_id = ?", agent.ID).Take(&stored).Error; err != nil {
			t.Fatal(err)
		}
		if stored.ExpiresAt.Equal(expired) || !stored.ExpiresAt.After(time.Now()) {
			t.Fatal("counterexample did not expose PostgreSQL wall-clock timestamp fields")
		}
		status, err := f.s.RegistrationStatus(f.alice, "alpha", agent.ID)
		if err != nil || status.State != "issued" {
			t.Fatal("noncanonical fixture counterexample not observable")
		}
	}
	if err := f.db.Model(&enrollment{}).Where("agent_id = ?", agent.ID).Update("expires_at", local.UTC()).Error; err != nil {
		t.Fatal(err)
	}
	var stored enrollment
	if err := f.db.Where("agent_id = ?", agent.ID).Take(&stored).Error; err != nil {
		t.Fatal(err)
	}
	if !stored.ExpiresAt.Equal(expired) {
		t.Fatal("UTC fixture did not preserve expired instant")
	}
	status, err := f.s.RegistrationStatus(f.alice, "alpha", agent.ID)
	if err != nil || status.State != "expired" {
		t.Fatal("canonical expired fixture not observable")
	}
}

func TestRegistrationConcurrentExchangeCommitsOneCredentialAndAudit(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	code, err := f.s.RotateAgent(f.alice, "alpha", agent.ID, agent.Version)
	if err != nil {
		t.Fatal(err)
	}
	peer := onboardingPeer(t, f) // Independent PG connections, normal single-writer pool on SQLite.
	type receipt struct {
		credential DeviceCredential
		err        error
	}
	start := make(chan struct{})
	results := make(chan receipt, 2)
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for _, svc := range []*Service{f.s, peer} {
		go func() {
			<-start
			credential, err := svc.RegisterAgent(ctx, "alpha", site.ID, agent.ID, code.Token)
			results <- receipt{credential, err}
		}()
	}
	close(start)
	a, b := <-results, <-results
	if b.err == nil {
		a, b = b, a
	}
	if a.err != nil || a.credential.Generation != code.Generation || a.credential.AgentID != agent.ID ||
		!errors.Is(b.err, ErrDeviceAuthentication) || b.credential != (DeviceCredential{}) {
		t.Fatal("concurrent exchange did not produce exactly one successful receipt")
	}
	if current, err := f.s.AuthenticateAgent(ctx, a.credential.Secret); err != nil || current.AgentID != agent.ID || current.Generation != code.Generation {
		t.Fatal("winning credential unavailable")
	}
	state, err := f.s.RegistrationStatus(f.alice, "alpha", agent.ID)
	if err != nil || state.State != "registered" || state.AgentVersion != code.Version+1 || state.Generation != code.Generation {
		t.Fatal("registration version advanced more than once")
	}
	var count int64
	if f.db.Model(&audit.Event{}).Where("tenant_id = ? AND resource_id = ? AND action = ?", "alpha", agent.ID, "tunnel.agents.register").Count(&count).Error != nil || count != 1 {
		t.Fatal("registration must write exactly one audit event")
	}
}
