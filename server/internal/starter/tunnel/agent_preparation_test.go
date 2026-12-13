package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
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

func TestRegistrationConfirmationNeverReissuesOneTimeMaterial(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	material, err := f.s.RotateAgent(f.alice, "alpha", agent.ID, agent.Version)
	if err != nil {
		t.Fatal(err)
	}
	status, err := f.s.RegistrationStatus(f.alice, "alpha", agent.ID)
	if err != nil || status.State != "issued" || status.AgentVersion != material.Version || status.Generation != material.Generation || status.ExpiresAt == nil {
		t.Fatal("unknown issuance cannot be authoritatively confirmed")
	}
	b, _ := json.Marshal(status)
	if strings.Contains(string(b), material.Token) || strings.Contains(string(b), "token") || strings.Contains(string(b), "secret") {
		t.Fatal("confirmation exposed one-time material")
	}
	if _, err = f.s.RegistrationStatus(f.bob, "alpha", agent.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign owner inspected registration")
	}
	if err = f.db.Model(&enrollment{}).Where("agent_id = ?", agent.ID).Update("expires_at", time.Now().Add(-time.Second)).Error; err != nil {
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
