package oidcclient

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"errors"
	"net/http"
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
