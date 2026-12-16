//go:build oidcisolation

package edge

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"io"
	"mime"
	"net"
	"net/http"
	"net/url"
	"os"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identityadmin"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcauth"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidcclient"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/oidchttp"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/providers"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/testutil"
)

// This listener only reads the two metadata documents. Never pass through
// upstream response headers, redirects or content other than bounded JSON.
func serveMetadata(w http.ResponseWriter, r *http.Request, tr http.RoundTripper) bool {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	for k, v := range r.Header {
		if len(v) != 1 || !(k == "User-Agent" && v[0] == "Go-http-client/1.1" || k == "Connection" && v[0] == "close") {
			w.WriteHeader(400)
			return false
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+opName+":8443"+r.RequestURI, nil)
	if err != nil {
		w.WriteHeader(400)
		return false
	}
	res, err := tr.RoundTrip(req)
	if err != nil {
		w.WriteHeader(502)
		return false
	}
	defer res.Body.Close()
	typ, _, err := mime.ParseMediaType(res.Header.Get("Content-Type"))
	if err != nil || res.StatusCode != 200 || len(res.Header.Values("Content-Type")) != 1 || (typ != "application/json" && typ != "application/jwk-set+json") {
		w.WriteHeader(502)
		return false
	}
	body, err := io.ReadAll(res.Body)
	if err != nil || ctx.Err() != nil {
		w.WriteHeader(502)
		return false
	}
	w.Header().Set("Content-Type", "application/json")
	_, err = w.Write(body)
	return err == nil
}

func proveRealm(t *testing.T, c compartment, connect func(context.Context) (net.Conn, error)) {
	ctx := t.Context()
	check(t, "disposable database", os.Getenv("STARTER_TEST_POSTGRES_DSN") == "")
	db := testutil.Open(t)
	check(t, "migration", migrate.Install(ctx, db) == nil)
	admin := identityadmin.New(db, access.CoreCatalog(), "mixed", true)
	operator, err := admin.Init(ctx, identityadmin.AccountInput{Username: "operator", DisplayName: "Fixture", TemporaryPassword: rand.Text() + "!2a", Reason: "isolated provider test"})
	check(t, "operator", err == nil)
	governance := identity.WithAuthentication(identity.WithPrincipal(ctx, identity.GVA(operator.ID)), identity.AuthenticationInfo{Kind: "local"})
	key := make([]byte, identitystore.EncryptionKeyBytes)
	rand.Read(key)
	vault, err := identitystore.NewVault(key)
	check(t, "vault", err == nil)
	policy := oidchttp.Policy{AllowedHTTPSPorts: []int{8443}, AllowedPrivateTargets: []oidchttp.PrivateTarget{{Host: opName, Port: 8443, CIDRs: []string{c.OP.String() + "/32"}}}}
	approval := oidchttp.SDKApproval{Enabled: true, Issuer: issuer, Callback: callback, Address: c.OP, CA: c.RealmRoot, Mode: "introspection", Binding: oidchttp.SDKBinding{Caller: "control-sdk", Deployment: "isolated", ClientID: clientID}, SecretHash: sha256.Sum256([]byte(c.Secret))}
	service, closeGrant, err := providers.NewIsolatedRealm(admin, vault, policy, approval, c.SDK.pair(), c.roots(t), connect)
	check(t, "trusted assembly", err == nil)
	defer closeGrant()
	conn := oidcclient.Connection{ClientID: clientID, Issuer: issuer, ClientSecret: c.Secret}
	wrong := conn
	wrong.ClientID = "another"
	_, err = service.Test(governance, providers.TestInput{Connection: wrong})
	check(t, "wrong client refused", err != nil)
	checked, err := service.Test(governance, providers.TestInput{Connection: conn})
	check(t, "online discovery and JWKS", err == nil && checked.SessionCheckMode == "introspection" && !checked.CredentialVerified)
	input := providers.SaveInput{CheckID: checked.CheckID, Name: "Isolated", Reason: "test configuration", AllowJIT: true}
	another, closeOther, err := providers.NewIsolatedRealm(admin, vault, policy, approval, c.SDK.pair(), c.roots(t), connect)
	check(t, "second generation", err == nil)
	_, err = another.Save(governance, checked.ProviderID, input, true)
	defer closeOther()
	check(t, "cross generation receipt", errors.Is(err, access.ErrConflict))
	p, err := service.Save(governance, checked.ProviderID, input, true)
	check(t, "online enable", err == nil && p.Enabled && p.Version == 1)
	_, _, err = another.Runtime(ctx, p.ID, callback)
	check(t, "no inherited runtime", err != nil)
	_, _, err = service.Runtime(ctx, p.ID, callback+"/other")
	check(t, "wrong callback refused", err != nil)
	_, client, err := service.Runtime(ctx, p.ID, callback)
	check(t, "runtime", err == nil)
	rand.Read(key)
	sessions, err := identitystore.NewVault(key)
	check(t, "session vault", err == nil)
	auth, err := oidcauth.New(oidcauth.Options{Admin: admin, Providers: service, Vault: sessions, Mode: "mixed", PublicBaseURL: "https://control.example.test/api"})
	check(t, "RP", err == nil)
	start, err := auth.Start(ctx, p.ID, "login", "")
	check(t, "start", err == nil)
	u, err := url.Parse(start.AuthorizationURL)
	check(t, "fixed authorization", err == nil && u.Scheme+"://"+u.Host+u.Path == issuer+"/protocol/openid-connect/auth")
	q := u.Query()
	check(t, "authorization parameters", q.Get("client_id") == clientID && q.Get("redirect_uri") == callback && q.Get("response_type") == "code" && q.Get("scope") == "openid profile email" && start.State != "" && q.Get("state") == start.State && q.Get("nonce") != "" && q.Get("code_challenge_method") == "S256" && len(q.Get("code_challenge")) == 43)
	_, err = client.Introspect(ctx, c.Token, "nobody")
	check(t, "live inactive", errors.Is(err, oidcclient.ErrUnauthenticated))
	check(t, "disable", service.Disable(governance, p.ID, providers.StateInput{Version: p.Version, Reason: "retire fixture"}) == nil)
	_, err = client.Introspect(ctx, c.Token, "nobody")
	check(t, "previous SDK retired", errors.Is(err, oidcclient.ErrUnavailable))
	_, err = auth.Start(ctx, p.ID, "login", "")
	check(t, "disabled", err != nil)
	var count int64
	check(t, "no pending flow", db.Model(&identitystore.Flow{}).Count(&count).Error == nil && count == 0)
	check(t, "no session", db.Model(&identitystore.Session{}).Count(&count).Error == nil && count == 0)
}
