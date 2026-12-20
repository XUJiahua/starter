package oidcclient

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net/http"
	"net/url"
	"testing"
	"time"

	core "github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/go-jose/go-jose/v4/jwt"
	"golang.org/x/oauth2"
)

// Isolate the RP's claim checks from discovery. Even a valid signature under the
// same realm key must not make one deployment's ID token valid at another.
func TestDeploymentIDTokenBinding(t *testing.T) {
	const issuer = "https://idp.example.test/realms/business"
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	keys := &core.StaticKeySet{PublicKeys: []crypto.PublicKey{&key.PublicKey}}
	client := Client{Connection: Connection{Issuer: issuer, ClientID: "a"}, HTTP: http.DefaultClient,
		Verifier: core.NewVerifier(issuer, keys, &core.Config{ClientID: "a"})}
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: key}, nil)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, tc := range []struct {
		name   string
		change map[string]any
		accept bool
	}{
		{"own", nil, true},
		{"multiple with authorized party", map[string]any{"aud": []string{"a", "other"}, "azp": "a"}, true},
		{"other client", map[string]any{"aud": "b"}, false},
		{"other authorized party", map[string]any{"azp": "b"}, false},
		{"ambiguous", map[string]any{"aud": []string{"a", "b"}}, false},
		{"other realm", map[string]any{"iss": issuer + "-other"}, false},
		{"other nonce", map[string]any{"nonce": "other"}, false},
		{"missing nonce", map[string]any{"nonce": ""}, false},
		{"other identity", map[string]any{"sub": "other"}, false},
		{"expired", map[string]any{"exp": now.Add(-time.Minute).Unix()}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			claims := map[string]any{"iss": issuer, "aud": "a", "sub": "person", "nonce": "once", "iat": now.Unix(), "exp": now.Add(time.Minute).Unix()}
			for k, v := range tc.change {
				claims[k] = v
			}
			raw, err := jwt.Signed(signer).Claims(claims).Serialize()
			if err != nil {
				t.Fatal(err)
			}
			token := new(oauth2.Token).WithExtra(map[string]any{"id_token": raw})
			_, err = client.Verify(context.Background(), token, "person", "once", false)
			if tc.accept && err != nil || !tc.accept && !errors.Is(err, ErrUnauthenticated) {
				t.Fatalf("unexpected verification result: %v", err)
			}
		})
	}
}

func TestLogoutURLUsesOnlyFixedEndpointAndRedirect(t *testing.T) {
	const callback = "https://app.example.test/api/starter/auth/logout/callback"
	const state = "0123456789abcdef0123456789abcdef0123456789a"
	client := Client{Connection: Connection{ClientID: "a"}, Metadata: Metadata{EndSessionEndpoint: "https://idp.example.test/realms/r/protocol/openid-connect/logout"}}
	raw, err := client.LogoutURL(callback, state)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	if u.Scheme != "https" || u.Host != "idp.example.test" || u.Path != "/realms/r/protocol/openid-connect/logout" {
		t.Fatalf("unexpected logout endpoint: %s", raw)
	}
	q := u.Query()
	if q.Get("client_id") != "a" || q.Get("post_logout_redirect_uri") != callback || q.Get("state") != state || q.Has("id_token_hint") {
		t.Fatalf("unexpected logout parameters: %v", q)
	}
	if len(q) != 3 {
		t.Fatalf("unexpected extra query parameters: %v", q)
	}
	for _, tc := range []struct {
		name   string
		client Client
		redir  string
		state  string
	}{
		{"missing endpoint", Client{Connection: Connection{ClientID: "a"}}, callback, state},
		{"endpoint query", Client{Connection: Connection{ClientID: "a"}, Metadata: Metadata{EndSessionEndpoint: "https://idp.example.test/logout?x=1"}}, callback, state},
		{"endpoint fragment", Client{Connection: Connection{ClientID: "a"}, Metadata: Metadata{EndSessionEndpoint: "https://idp.example.test/logout#x"}}, callback, state},
		{"endpoint userinfo", Client{Connection: Connection{ClientID: "a"}, Metadata: Metadata{EndSessionEndpoint: "https://user@idp.example.test/logout"}}, callback, state},
		{"redirect query", client, "https://app.example.test/callback?next=https://evil.example", state},
		{"redirect fragment", client, "https://app.example.test/callback#x", state},
		{"redirect userinfo", client, "https://user@app.example.test/callback", state},
		{"missing state", client, callback, ""},
		{"short state", client, callback, "short"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := tc.client.LogoutURL(tc.redir, tc.state); !errors.Is(err, ErrInvalid) {
				t.Fatalf("accepted invalid logout input: %v", err)
			}
		})
	}
}
