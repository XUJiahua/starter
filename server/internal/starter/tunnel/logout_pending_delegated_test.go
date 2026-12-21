package tunnel

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testfixture"
)

func TestGatewayLogoutPendingDelegatedConnectOwner(t *testing.T) {
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	app := createApp(t, f, f.alice, site, "edge.example")
	if _, err := f.s.Launch(f.bob, "alpha", app.ID, 1, fixtureReference()); err == nil {
		t.Fatal("own-scoped user connected to another owner's application")
	}
	bob, _ := identity.FromContext(f.bob)
	catalog := access.CoreCatalog()
	catalog.Modules = append(catalog.Modules, Spec)
	if _, err := testfixture.SetPermissions(context.Background(), f.db, catalog, "alpha", bob.Subject, map[string]string{
		"tunnel.sites.read": "tenant", "tunnel.applications.read": "tenant", "tunnel.applications.connect": "tenant",
	}); err != nil {
		t.Fatal(err)
	}
	launch, err := f.s.Launch(f.bob, "alpha", app.ID, 1, fixtureReference())
	if err != nil {
		t.Fatal(err)
	}
	gateway, err := f.s.ConsumeEntry(f.bob, launchToken(t, launch), app.PublicHost)
	if err != nil {
		t.Fatal(err)
	}
	grant, err := f.s.AuthorizeGateway(f.bob, gateway, app.PublicHost)
	if err != nil || grant.Application.OwnerID != app.OwnerID || grant.OwnerID != bob.Subject || grant.OwnerID == app.OwnerID {
		t.Fatal("normal delegated gateway authorization did not preserve distinct owners", err)
	}
	if _, err = f.s.AuthorizeGateway(f.alice, gateway, app.PublicHost); !errors.Is(err, ErrGatewayAuthentication) {
		t.Fatal("resource owner could reuse the launcher's gateway cookie", err)
	}
	state := strings.Repeat("A", 43)
	issued := time.Now().UTC()
	body := []byte(`{"data":{"redirectUrl":"https://idp.example/logout?client_id=starter&post_logout_redirect_uri=https%3A%2F%2Fedge.example%2Fapi%2Fstarter%2Fauth%2Flogout%2Fcallback&state=` + state + `","issuedAt":"` + issued.Format(time.RFC3339Nano) + `","expiresAt":"` + issued.Add(2*time.Minute).Format(time.RFC3339Nano) + `"}}`)
	module := &Module{service: f.s}
	response := &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body))}
	if err = module.observeUnifiedLogoutResponse(context.Background(), gateway, app.PublicHost, grant.Application)(response); err != nil {
		t.Fatal("authorized delegated logout response rejected", err)
	}
	replay, err := io.ReadAll(response.Body)
	if err != nil || !bytes.Equal(replay, body) {
		t.Fatal("observer changed successful delegated response", err)
	}
	var row gatewayLogoutPending
	if err = f.db.Where("state_hash=?", logoutStateHash(state)).Take(&row).Error; err != nil {
		t.Fatal(err)
	}
	if row.OwnerID != app.OwnerID || row.GatewaySessionHash != tokenHash("gateway", gateway) {
		t.Fatal("pending lost independent resource owner or launcher session binding")
	}
	if _, err = f.s.VerifyGatewayLogoutPending(context.Background(), gateway, app.PublicHost, state, ""); err != nil {
		t.Fatal(err)
	}
	// A second valid connection by the same caller cannot replay the first one.
	launch2, err := f.s.Launch(f.bob, "alpha", app.ID, 1, fixtureReference())
	if err != nil {
		t.Fatal(err)
	}
	otherGateway, err := f.s.ConsumeEntry(f.bob, launchToken(t, launch2), app.PublicHost)
	if err != nil {
		t.Fatal(err)
	}
	request := strings.Repeat("a", 64)
	if _, err = f.s.VerifyGatewayLogoutPending(context.Background(), otherGateway, app.PublicHost, state, ""); !errors.Is(err, ErrGatewayAuthentication) {
		t.Fatal("cross-session pending accepted", err)
	}
	if err = f.s.ConsumeGatewayLogoutPending(context.Background(), otherGateway, app.PublicHost, state, request); !errors.Is(err, ErrGatewayAuthentication) {
		t.Fatal("cross-session pending consumed", err)
	}
	forged := grant.Application
	forged.OwnerID = bob.Subject
	if err = f.s.RecordGatewayLogoutPending(context.Background(), gateway, app.PublicHost, forged, strings.Repeat("B", 43), issued.Add(time.Second), issued.Add(2*time.Minute)); !errors.Is(err, ErrGatewayAuthentication) {
		t.Fatal("forged resource owner accepted", err)
	}
	// Even changing the resource owner to the legitimate launcher cannot change
	// the ownership already pinned by this pending record.
	if err = f.db.Model(&Application{}).Where("id=?", app.ID).Update("owner_id", bob.Subject).Error; err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.VerifyGatewayLogoutPending(context.Background(), gateway, app.PublicHost, state, ""); !errors.Is(err, ErrGatewayAuthentication) {
		t.Fatal("resource owner drift accepted", err)
	}
	if err = f.s.ConsumeGatewayLogoutPending(context.Background(), gateway, app.PublicHost, state, request); !errors.Is(err, ErrGatewayAuthentication) {
		t.Fatal("resource owner drift consumed", err)
	}
	if err = f.db.Model(&Application{}).Where("id=?", app.ID).Update("owner_id", app.OwnerID).Error; err != nil {
		t.Fatal(err)
	}
	if err = f.s.ConsumeGatewayLogoutPending(context.Background(), gateway, app.PublicHost, state, request); err != nil {
		t.Fatal(err)
	}
	if _, err = f.s.VerifyGatewayLogoutPending(context.Background(), gateway, app.PublicHost, state, request); err != nil {
		t.Fatal("same request's lease could not renew", err)
	}
	if _, err = f.s.VerifyGatewayLogoutPending(context.Background(), gateway, app.PublicHost, state, ""); !errors.Is(err, ErrGatewayAuthentication) {
		t.Fatal("consumed state replay accepted", err)
	}
}
