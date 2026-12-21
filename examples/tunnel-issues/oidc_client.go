package main

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	core "github.com/coreos/go-oidc/v3/oidc"
	"github.com/zitadel/oidc/v3/pkg/client/rs"
	zhttp "github.com/zitadel/oidc/v3/pkg/http"
	zoidc "github.com/zitadel/oidc/v3/pkg/oidc"
	"golang.org/x/oauth2"
)

type nativeOIDCConfig struct {
	Issuer       string          `json:"issuer"`
	ClientID     string          `json:"clientId"`
	ClientSecret string          `json:"clientSecret"`
	CallbackURL  string          `json:"callbackURL"`
	CAFile       string          `json:"caFile,omitempty"`
	EgressProxy  string          `json:"egressProxy,omitempty"`
	AllowedIPs   []string        `json:"allowedIPs"`
	Subjects     map[string]bool `json:"subjects"`
}

type nativeOIDC struct {
	config   nativeOIDCConfig
	http     *http.Client
	oauth    oauth2.Config
	verifier *core.IDTokenVerifier
	mu       sync.Mutex
	flows    map[links]*nativeAttempt
}

type externalSession struct{ subject, accessToken string }

// Private configuration uses closed fields, rejects duplicate JSON keys/null,
// and never includes or returns secrets in public errors.
func uniqueNativeJSON(d *json.Decoder, depth int) error {
	if depth > 4 {
		return errNativeOIDC
	}
	t, err := d.Token()
	if err != nil {
		return errNativeOIDC
	}
	if t == nil {
		return errNativeOIDC
	}
	if delim, ok := t.(json.Delim); ok {
		if delim != '{' && delim != '[' {
			return errNativeOIDC
		}
		seen := map[string]bool{}
		for d.More() {
			if delim == '{' {
				key, e := d.Token()
				if e != nil {
					return errNativeOIDC
				}
				name, ok := key.(string)
				if !ok || seen[name] {
					return errNativeOIDC
				}
				seen[name] = true
			}
			if err := uniqueNativeJSON(d, depth+1); err != nil {
				return err
			}
		}
		end, e := d.Token()
		if e != nil || delim == '{' && end != json.Delim('}') || delim == '[' && end != json.Delim(']') {
			return errNativeOIDC
		}
	}
	return nil
}

func newNativeOIDC(ctx context.Context, path, origin string) (*nativeOIDC, error) {
	info, err := os.Lstat(path)
	if err != nil || !filepath.IsAbs(path) || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 || info.Size() > 16384 {
		return nil, errNativeOIDC
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errNativeOIDC
	}
	check := json.NewDecoder(strings.NewReader(string(data)))
	if uniqueNativeJSON(check, 0) != nil {
		return nil, errNativeOIDC
	}
	if _, err = check.Token(); err != io.EOF {
		return nil, errNativeOIDC
	}
	var c nativeOIDCConfig
	decode := json.NewDecoder(strings.NewReader(string(data)))
	decode.DisallowUnknownFields()
	if decode.Decode(&c) != nil {
		return nil, errNativeOIDC
	}
	u, err := url.Parse(c.CallbackURL)
	if err != nil || u.Scheme != "https" || u.Scheme+"://"+u.Host != origin || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.RawPath != "" || strings.Contains(c.CallbackURL, "#") || !strings.HasPrefix(u.Path, "/_starter/oidc/callback/") || !nativeUUID(strings.TrimPrefix(u.Path, "/_starter/oidc/callback/")) || !nativeName(c.ClientID) || len(c.ClientSecret) < 20 || len(c.ClientSecret) > 4096 || len(c.Subjects) < 1 || len(c.Subjects) > 64 {
		return nil, errNativeOIDC
	}
	for sub := range c.Subjects {
		if len(sub) < 1 || len(sub) > 255 || strings.ContainsAny(sub, "\r\n\x00") {
			return nil, errNativeOIDC
		}
	}
	httpClient, err := nativeHTTP(c)
	if err != nil {
		return nil, err
	}
	ctx = core.ClientContext(ctx, httpClient)
	provider, err := core.NewProvider(ctx, c.Issuer)
	if err != nil {
		return nil, errNativeUnavailable
	}
	var m struct {
		Issuer        string `json:"issuer"`
		Auth          string `json:"authorization_endpoint"`
		Token         string `json:"token_endpoint"`
		Keys          string `json:"jwks_uri"`
		Introspection string `json:"introspection_endpoint"`
	}
	if provider.Claims(&m) != nil || m.Issuer != c.Issuer || m.Auth != c.Issuer+"/protocol/openid-connect/auth" || m.Token != c.Issuer+"/protocol/openid-connect/token" || m.Keys != c.Issuer+"/protocol/openid-connect/certs" || m.Introspection != c.Issuer+"/protocol/openid-connect/token/introspect" {
		return nil, errNativeOIDC
	}
	endpoint := provider.Endpoint()
	endpoint.AuthStyle = oauth2.AuthStyleInHeader
	keys := core.NewRemoteKeySet(core.ClientContext(context.Background(), httpClient), m.Keys)
	return &nativeOIDC{config: c, http: httpClient, oauth: oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, Endpoint: endpoint, RedirectURL: c.CallbackURL, Scopes: []string{"openid", "profile", "email"}}, verifier: core.NewVerifier(c.Issuer, keys, &core.Config{ClientID: c.ClientID, SupportedSigningAlgs: []string{"RS256"}}), flows: map[links]*nativeAttempt{}}, nil
}

func nativeUUID(value string) bool {
	if len(value) != 36 {
		return false
	}
	for i, c := range value {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
			continue
		}
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func (n *nativeOIDC) exchange(ctx context.Context, flow *nativeAttempt, code string) (externalSession, time.Time, error) {
	ctx = core.ClientContext(ctx, n.http)
	token, err := n.oauth.Exchange(ctx, code, oauth2.VerifierOption(flow.verifier))
	if err != nil || token.AccessToken == "" || len(token.AccessToken) > 8192 || !strings.EqualFold(token.TokenType, "bearer") {
		return externalSession{}, time.Time{}, errNativeOIDC
	}
	raw, ok := token.Extra("id_token").(string)
	if !ok || len(raw) > 16384 {
		return externalSession{}, time.Time{}, errNativeOIDC
	}
	id, err := n.verifier.Verify(ctx, raw)
	if err != nil || id.Subject == "" || len(id.Subject) > 255 || id.Issuer != n.config.Issuer || id.IssuedAt.IsZero() || id.IssuedAt.After(time.Now().Add(time.Minute)) || id.Nonce == "" || subtle.ConstantTimeCompare([]byte(id.Nonce), []byte(flow.nonce)) != 1 {
		return externalSession{}, time.Time{}, errNativeOIDC
	}
	var claims struct {
		AZP string `json:"azp"`
	}
	if id.Claims(&claims) != nil || len(id.Audience) > 1 && claims.AZP == "" || claims.AZP != "" && claims.AZP != n.config.ClientID {
		return externalSession{}, time.Time{}, errNativeOIDC
	}
	if id.AccessTokenHash != "" && id.VerifyAccessToken(token.AccessToken) != nil {
		return externalSession{}, time.Time{}, errNativeOIDC
	}
	if _, allowed := n.config.Subjects[id.Subject]; !allowed {
		return externalSession{}, time.Time{}, errNativeOIDC
	}
	session := externalSession{id.Subject, token.AccessToken}
	expiry, err := n.check(ctx, session)
	if err != nil {
		return externalSession{}, time.Time{}, err
	}
	until := time.Now().Add(5 * time.Minute)
	for _, deadline := range []time.Time{id.Expiry, token.Expiry, expiry} {
		if !deadline.IsZero() && deadline.Before(until) {
			until = deadline
		}
	}
	if !time.Now().Before(until) {
		return externalSession{}, time.Time{}, errNativeOIDC
	}
	return session, until, nil
}

type nativeResource struct{ client *nativeOIDC }

func (r nativeResource) IntrospectionURL() string {
	return r.client.config.Issuer + "/protocol/openid-connect/token/introspect"
}
func (r nativeResource) TokenEndpoint() string    { return r.client.oauth.Endpoint.TokenURL }
func (r nativeResource) HttpClient() *http.Client { return r.client.http }
func (r nativeResource) AuthFn() (any, error) {
	return zhttp.AuthorizeBasic(r.client.config.ClientID, r.client.config.ClientSecret), nil
}

func (n *nativeOIDC) check(ctx context.Context, s externalSession) (time.Time, error) {
	r, err := rs.Introspect[*zoidc.IntrospectionResponse](ctx, nativeResource{n}, s.accessToken)
	if err != nil {
		return time.Time{}, errNativeUnavailable
	}
	if r == nil || !r.Active || r.Subject != s.subject || r.Issuer != "" && r.Issuer != n.config.Issuer || r.ClientID != "" && r.ClientID != n.config.ClientID || r.ClientID == "" && !slices.Contains([]string(r.Audience), n.config.ClientID) {
		return time.Time{}, errNativeOIDC
	}
	if _, ok := n.config.Subjects[s.subject]; !ok {
		return time.Time{}, errNativeOIDC
	}
	expiry := r.Expiration.AsTime()
	if !expiry.IsZero() && !time.Now().Before(expiry) {
		return time.Time{}, errNativeOIDC
	}
	return expiry, nil
}
