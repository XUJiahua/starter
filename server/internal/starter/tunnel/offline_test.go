package tunnel

import (
	"context"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"testing"
	"time"
)

func TestOfflineGatewayResetInvalidatesReferencesAndRetainsDevices(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	app := createApp(t, f, f.alice, site, "edge.example")
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	token := launchToken(t, launch)
	cookie, e := f.s.ConsumeEntry(f.alice, token, "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	issued := time.Now().UTC()
	if e = f.s.RecordGatewayLogoutPending(context.Background(), cookie, "edge.example", app, "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", issued, issued.Add(time.Minute)); e != nil {
		t.Fatal(e)
	}
	launch, e = f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	pending := launchToken(t, launch)
	if _, e = ResetGatewaySessions(context.Background(), f.db, false); e == nil {
		t.Fatal("missing stopped acknowledgement accepted")
	}
	report, e := ResetGatewaySessions(context.Background(), f.db, true)
	if e != nil || report.Tickets != 2 || report.Sessions != 1 || report.LogoutPending != 1 || report.AuditID == "" {
		t.Fatal("offline gateway reset incomplete")
	}
	if _, e = f.s.GatewayReference(context.Background(), cookie, "edge.example"); e == nil {
		t.Fatal("old gateway reference revived")
	}
	if _, e = f.s.VerifyGatewayLogoutPending(context.Background(), cookie, "edge.example", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA", ""); e == nil {
		t.Fatal("old pending logout context revived")
	}
	if _, e = f.s.EntryReference(context.Background(), pending, "edge.example"); e == nil {
		t.Fatal("old launch entry survived")
	}
	if _, e = f.s.GetAgent(f.alice, "alpha", agent.ID); e != nil {
		t.Fatal("reset removed persistent device")
	}
	launch, e = f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	if e = f.db.Migrator().DropTable(&audit.Event{}); e != nil {
		t.Fatal(e)
	}
	if _, e = ResetGatewaySessions(context.Background(), f.db, true); e == nil {
		t.Fatal("unaudited offline reset committed")
	}
	if _, e = f.s.EntryReference(context.Background(), launchToken(t, launch), "edge.example"); e != nil {
		t.Fatal("failed audit did not roll back reset")
	}
}
