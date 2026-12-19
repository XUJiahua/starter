package tunnel

import (
	"context"
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/audit"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
)

func fixtureReference() SessionReference {
	return SessionReference{Kind: "oidc", Reference: strings.Repeat("a", 64), ExpiresAt: time.Now().UTC().Add(10 * time.Minute)}
}
func launchToken(t *testing.T, launch Launch) string {
	t.Helper()
	u, e := url.Parse(launch.EntryURL)
	if e != nil {
		t.Fatal("invalid entry URL")
	}
	token, e := EntryToken(u.RequestURI())
	if e != nil {
		t.Fatal("entry parser rejected minted ticket")
	}
	return token
}
func TestGatewayTicketSingleUseOwnerHostSessionAndVersion(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	ref := fixtureReference()
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, ref)
	if e != nil {
		t.Fatal(e)
	}
	token := launchToken(t, launch)
	if _, e = f.s.EntryReference(context.Background(), token, "other.example"); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatal("entry swapped host")
	}
	_, e = f.s.ConsumeEntry(f.bob, token, "edge.example")
	requireError(t, e, ErrGatewayAuthentication)
	loaded, e := f.s.EntryReference(context.Background(), token, "edge.example")
	if e != nil || loaded.Reference != ref.Reference || loaded.Kind != "oidc" {
		t.Fatal("entry lost exact authenticated session binding")
	}
	secret, e := f.s.ConsumeEntry(f.alice, token, "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	_, e = f.s.ConsumeEntry(f.alice, token, "edge.example")
	requireError(t, e, ErrGatewayAuthentication)
	grant, e := f.s.AuthorizeGateway(f.alice, secret, "edge.example")
	if e != nil || grant.Application.ID != app.ID || grant.Reference.Reference != ref.Reference {
		t.Fatal("gateway binding wrong")
	}
	_, e = f.s.AuthorizeGateway(f.bob, secret, "edge.example")
	requireError(t, e, ErrGatewayAuthentication)
	_, e = f.s.AuthorizeGateway(f.alice, secret, "other.example")
	requireError(t, e, ErrGatewayAuthentication)
	_, e = f.s.AuthorizeGateway(context.Background(), secret, "edge.example")
	requireError(t, e, identity.ErrUnauthenticated)
	changedTarget := appInput(site, "edge.example")
	changedTarget.TargetURL = "http://private.example:9090"
	if _, e = f.s.UpdateApplication(f.alice, "alpha", app.ID, changedTarget, 1); e != nil {
		t.Fatal(e)
	}
	_, e = f.s.AuthorizeGateway(f.alice, secret, "edge.example")
	requireError(t, e, ErrGatewayAuthentication)
}
func TestGatewayConnectIsIndependentAndLiveForEveryRequest(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	token := launchToken(t, launch)
	secret, e := f.s.ConsumeEntry(f.alice, token, "edge.example")
	if e != nil {
		t.Fatal(e)
	}
	f.removePermission(t, "tunnel.applications.connect")
	if _, e = f.s.GetApplication(f.alice, "alpha", app.ID); e != nil {
		t.Fatal("connect revocation removed read")
	}
	_, e = f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	requireError(t, e, ErrForbidden)
	_, e = f.s.AuthorizeGateway(f.alice, secret, "edge.example")
	requireError(t, e, ErrForbidden)
	if _, e = f.s.ApplicationAccess(f.alice, "alpha", app.ID, "probe"); e != nil {
		t.Fatal("connect inferred probe")
	}
	f.removePermission(t, "tunnel.applications.probe")
	_, e = f.s.ApplicationAccess(f.alice, "alpha", app.ID, "probe")
	requireError(t, e, ErrForbidden)
}
func TestGatewayExpiryAuditRollbackAndStrictEntryQuery(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	token := launchToken(t, launch)
	for _, query := range []string{"?ticket=" + token + "&ticket=" + token, "?ticket=" + token + "&other=x", "?ticket=" + token + ";other=x"} {
		if _, e = EntryToken("/_starter/entry" + query); e == nil {
			t.Fatal("ambiguous ticket query accepted")
		}
	}
	if e = f.db.Model(&ticket{}).Where("token_hash = ?", tokenHash("entry", token)).Update("expires_at", time.Now().UTC().Add(-time.Second)).Error; e != nil {
		t.Fatal(e)
	}
	_, e = f.s.ConsumeEntry(f.alice, token, "edge.example")
	requireError(t, e, ErrGatewayAuthentication)
	launch, e = f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	token = launchToken(t, launch)
	if e = f.db.Migrator().DropTable(&audit.Event{}); e != nil {
		t.Fatal(e)
	}
	if _, e = f.s.ConsumeEntry(f.alice, token, "edge.example"); e == nil {
		t.Fatal("unaudited ticket consumption succeeded")
	}
	var row ticket
	if e = f.db.Where("token_hash = ?", tokenHash("entry", token)).Take(&row).Error; e != nil || row.Consumed {
		t.Fatal("ticket consumption did not roll back")
	}
	var n int64
	f.db.Model(&gatewaySession{}).Count(&n)
	if n != 0 {
		t.Fatal("unaudited gateway session persisted")
	}
	if _, e = f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference()); e == nil {
		t.Fatal("unaudited launch persisted")
	}
}

func TestLogoutCallbackApplicationIsNarrowAndDoesNotNeedPrincipal(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	// No principal is required: the fixed callback route validates its own
	// server-issued state/session binding; only this enabled/approved app host
	// can be resolved. Other hosts and disabled resources fail closed.
	got, e := f.s.LogoutCallbackApplication(context.Background(), "edge.example")
	if e != nil || got.ID != app.ID || got.PublicHost != "edge.example" {
		t.Fatalf("enabled host did not resolve for fixed logout callback: %+v %v", got, e)
	}
	if _, e = f.s.LogoutCallbackApplication(context.Background(), "other.example"); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("other host resolved: %v", e)
	}
	if _, e = f.s.LogoutCallbackApplication(context.Background(), ""); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("empty host resolved: %v", e)
	}
	if err := f.db.Model(&Application{}).Where("id=?", app.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, e = f.s.LogoutCallbackApplication(context.Background(), "edge.example"); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("disabled app resolved: %v", e)
	}
	if err := f.db.Model(&Application{}).Where("id=?", app.ID).Update("enabled", true).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&Site{}).Where("id=?", site.ID).Update("enabled", false).Error; err != nil {
		t.Fatal(err)
	}
	if _, e = f.s.LogoutCallbackApplication(context.Background(), "edge.example"); !errors.Is(e, ErrGatewayAuthentication) {
		t.Fatalf("disabled site resolved: %v", e)
	}
}
