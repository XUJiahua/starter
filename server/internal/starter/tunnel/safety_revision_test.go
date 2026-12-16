package tunnel

import (
	"testing"
)

func TestTargetSafetyRevisionSeparatesDisplayAndPreventsABA(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	app := createApp(t, f, f.alice, site, "edge.example")
	current, err := f.s.GetSite(f.alice, "alpha", site.ID)
	if err != nil || current.SafetyRevision <= site.SafetyRevision {
		t.Fatal("new target did not advance safety revision")
	}
	start := current.SafetyRevision
	renamed, err := f.s.UpdateSite(f.alice, "alpha", site.ID, SiteInput{Title: "renamed site", Enabled: true}, site.Version)
	if err != nil || renamed.SafetyRevision != start {
		t.Fatal("display-only site rename invalidated safety")
	}
	newAgent, err := f.s.UpdateAgent(f.alice, "alpha", agent.ID, AgentInput{Title: "renamed device", Enabled: true}, agent.Version)
	if err != nil || newAgent.Generation != agent.Generation {
		t.Fatal("device rename changed machine identity")
	}
	in := appInput(renamed, "edge.example")
	in.Title = "renamed app"
	renamedApp, err := f.s.UpdateApplication(f.alice, "alpha", app.ID, in, app.Version)
	if err != nil || renamedApp.RoutingRevision != app.RoutingRevision {
		t.Fatal("app rename changed routing revision")
	}
	for _, change := range f.changes {
		if change.ID == renamed.ID || change.ID == newAgent.ID || change.ID == renamedApp.ID && change.Version > 0 {
			if !change.DisplayOnly {
				t.Fatal("display-only mutation notified teardown")
			}
		}
	}
	current, _ = f.s.GetSite(f.alice, "alpha", site.ID)
	if current.SafetyRevision != start {
		t.Fatal("display changes advanced target safety")
	}
	in.TargetURL = "http://private.example:9090"
	changed, err := f.s.UpdateApplication(f.alice, "alpha", app.ID, in, renamedApp.Version)
	if err != nil || changed.RoutingRevision <= app.RoutingRevision {
		t.Fatal("target change retained old route")
	}
	after, _ := f.s.GetSite(f.alice, "alpha", site.ID)
	if after.SafetyRevision <= start {
		t.Fatal("target change retained old safety")
	}
	in.TargetURL = app.TargetURL
	back, err := f.s.UpdateApplication(f.alice, "alpha", app.ID, in, changed.Version)
	if err != nil || back.RoutingRevision <= changed.RoutingRevision {
		t.Fatal("target ABA reused route")
	}
	final, _ := f.s.GetSite(f.alice, "alpha", site.ID)
	if final.SafetyRevision <= after.SafetyRevision {
		t.Fatal("target ABA reused safety approval")
	}
}

func TestGatewayRoutingBindingSurvivesRenameButNotTargetChange(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	launch, err := f.s.Launch(f.alice, "alpha", app.ID, app.Version, fixtureReference())
	if err != nil {
		t.Fatal(err)
	}
	// Rename between minting and consuming the ticket. The user's identity and
	// the route did not change, so neither the ticket nor session is revoked.
	in := appInput(site, app.PublicHost)
	in.Title = "new display name"
	app, err = f.s.UpdateApplication(f.alice, "alpha", app.ID, in, app.Version)
	if err != nil {
		t.Fatal(err)
	}
	secret, err := f.s.ConsumeEntry(f.alice, launchToken(t, launch), app.PublicHost)
	if err != nil {
		t.Fatal("rename rejected already minted route")
	}
	grant, err := f.s.AuthorizeGateway(f.alice, secret, app.PublicHost)
	if err != nil || grant.Application.Title != in.Title {
		t.Fatal("rename lost valid route or current display")
	}
	in.TargetURL = "http://private.example:9090"
	if _, err = f.s.UpdateApplication(f.alice, "alpha", app.ID, in, app.Version); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.AuthorizeGateway(f.alice, secret, app.PublicHost); err == nil {
		t.Fatal("old route accepted changed target")
	}
}
