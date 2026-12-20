// Package oidcclient composes mature OIDC/OAuth/JOSE clients. It contains no token
// signing, JWT parsing, PKCE implementation or HTTP request codec of its own.
package oidcclient

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	core "github.com/coreos/go-oidc/v3/oidc"
	jose "github.com/go-jose/go-jose/v4"
	"github.com/zitadel/oidc/v3/pkg/client/rs"
	zhttp "github.com/zitadel/oidc/v3/pkg/http"
	zoidc "github.com/zitadel/oidc/v3/pkg/oidc"
	"golang.org/x/oauth2"
)

var ErrInvalid = errors.New("invalid OIDC provider configuration")
var ErrUnauthenticated = errors.New("external authentication rejected")
var ErrUnavailable = errors.New("external authentication unavailable")

// Discovery refinements; each still matches ErrInvalid or ErrUnavailable.
var (
	ErrConnection     = fmt.Errorf("%w: connection settings", ErrInvalid)
	ErrIssuerPolicy   = fmt.Errorf("%w: issuer not permitted", ErrInvalid)
	ErrEndpointPolicy = fmt.Errorf("%w: endpoint not permitted", ErrInvalid)
	ErrIssuerMismatch = fmt.Errorf("%w: metadata issuer mismatch", ErrInvalid)
	ErrUnreachable    = fmt.Errorf("%w: discovery failed", ErrUnavailable)
)

type Metadata struct {
	Issuer                   string   `json:"issuer"`
	AuthorizationEndpoint    string   `json:"authorization_endpoint"`
	TokenEndpoint            string   `json:"token_endpoint"`
	JWKSURI                  string   `json:"jwks_uri"`
	IntrospectionEndpoint    string   `json:"introspection_endpoint,omitempty"`
	EndSessionEndpoint       string   `json:"end_session_endpoint,omitempty"`
	SigningAlgs              []string `json:"id_token_signing_alg_values_supported"`
	TokenAuthMethods         []string `json:"token_endpoint_auth_methods_supported"`
	IntrospectionAuthMethods []string `json:"introspection_endpoint_auth_methods_supported,omitempty"`
}
type Connection struct {
	Issuer          string            `json:"issuer"`
	ClientID        string            `json:"clientId"`
	ClientSecret    string            `json:"clientSecret"`
	Scopes          []string          `json:"scopes"`
	TokenAuthMethod string            `json:"tokenAuthMethod"`
	SigningAlgs     []string          `json:"signingAlgs"`
	AuthParams      map[string]string `json:"authParams"`
}

func (c *Connection) Defaults() {
	if c.Scopes == nil {
		c.Scopes = []string{"openid", "profile", "email"}
	}
	if c.SigningAlgs == nil {
		c.SigningAlgs = []string{"RS256"}
	}
	if c.TokenAuthMethod == "" {
		c.TokenAuthMethod = "client_secret_basic"
	}
	if c.AuthParams == nil {
		c.AuthParams = map[string]string{}
	}
}
func contains(items []string, s string) bool {
	for _, item := range items {
		if item == s {
			return true
		}
	}
	return false
}
func (c Connection) Validate() error {
	u, err := url.Parse(c.Issuer)
	if err != nil || u.Host == "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil || len(c.Issuer) > 512 || c.ClientID == "" || len(c.ClientID) > 255 || c.ClientSecret == "" || len(c.ClientSecret) > 4096 {
		return ErrInvalid
	}
	if c.TokenAuthMethod != "client_secret_basic" && c.TokenAuthMethod != "client_secret_post" {
		return ErrInvalid
	}
	if !contains(c.Scopes, "openid") || len(c.Scopes) > 16 || len(c.SigningAlgs) < 1 || len(c.SigningAlgs) > 10 {
		return ErrInvalid
	}
	seen := map[string]bool{}
	for _, scope := range c.Scopes {
		if len(scope) == 0 || len(scope) > 100 || seen[scope] {
			return ErrInvalid
		}
		seen[scope] = true
		for _, r := range scope {
			if r < 0x21 || r > 0x7e || r == '"' || r == '\\' {
				return ErrInvalid
			}
		}
	}
	for _, alg := range c.SigningAlgs {
		if !contains([]string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512", "EdDSA"}, alg) {
			return ErrInvalid
		}
	}
	for k, v := range c.AuthParams {
		switch k {
		case "access_type":
			if v != "offline" {
				return ErrInvalid
			}
		case "prompt":
			if v != "consent" && v != "select_account" {
				return ErrInvalid
			}
		default:
			return ErrInvalid
		}
	}
	return nil
}

type CheckURL func(context.Context, string) error

// Discover uses coreos discovery and go-jose public-key parsing; all outbound
// paths receive the SAME bounded, SSRF-protected client from the composition root.
func Discover(ctx context.Context, c Connection, httpClient *http.Client, check CheckURL) (Metadata, string, error) {
	var m Metadata
	if err := c.Validate(); err != nil {
		return m, "", ErrConnection
	}
	if err := check(ctx, c.Issuer); err != nil {
		return m, "", ErrIssuerPolicy
	}
	provider, err := core.NewProvider(core.ClientContext(ctx, httpClient), c.Issuer)
	var mismatch *core.IssuerMismatchError
	if errors.As(err, &mismatch) {
		return m, "", ErrIssuerMismatch
	}
	if err != nil {
		return m, "", ErrUnreachable
	}
	if err := provider.Claims(&m); err != nil || m.Issuer != c.Issuer {
		return m, "", ErrIssuerMismatch
	}
	for _, target := range []string{m.AuthorizationEndpoint, m.TokenEndpoint, m.JWKSURI} {
		if target == "" {
			return m, "", ErrInvalid
		}
		if err := check(ctx, target); err != nil {
			return m, "", ErrEndpointPolicy
		}
	}
	if m.IntrospectionEndpoint != "" {
		if err := check(ctx, m.IntrospectionEndpoint); err != nil {
			return m, "", ErrEndpointPolicy
		}
	}
	if m.EndSessionEndpoint != "" {
		if err := check(ctx, m.EndSessionEndpoint); err != nil {
			return m, "", ErrEndpointPolicy
		}
	}
	if len(m.TokenAuthMethods) > 0 && !contains(m.TokenAuthMethods, c.TokenAuthMethod) {
		return m, "", ErrInvalid
	}
	if m.IntrospectionEndpoint != "" && len(m.IntrospectionAuthMethods) > 0 && !contains(m.IntrospectionAuthMethods, c.TokenAuthMethod) {
		return m, "", ErrInvalid
	}
	for _, alg := range c.SigningAlgs {
		if !contains(m.SigningAlgs, alg) {
			return m, "", ErrInvalid
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.JWKSURI, nil)
	if err != nil {
		return m, "", ErrInvalid
	}
	response, err := httpClient.Do(req)
	if err != nil {
		return m, "", ErrUnavailable
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return m, "", ErrUnavailable
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, (1<<20)+1))
	if err != nil || len(data) > 1<<20 {
		return m, "", ErrInvalid
	}
	var keys jose.JSONWebKeySet
	if err := json.Unmarshal(data, &keys); err != nil {
		return m, "", ErrInvalid
	}
	usable := false
	for _, key := range keys.Keys {
		if !key.Valid() || !key.IsPublic() {
			return m, "", ErrInvalid
		}
		if (key.Use == "" || key.Use == "sig") && (key.Algorithm == "" || contains(c.SigningAlgs, key.Algorithm)) {
			usable = true
		}
	}
	if !usable {
		return m, "", ErrInvalid
	}
	return m, string(data), nil
}

type Client struct {
	Connection Connection
	Metadata   Metadata
	OAuth      oauth2.Config
	Verifier   *core.IDTokenVerifier
	HTTP       *http.Client
}

func New(ctx context.Context, c Connection, m Metadata, httpClient *http.Client, callback string) (*Client, error) {
	if err := c.Validate(); err != nil || m.Issuer != c.Issuer {
		return nil, ErrInvalid
	}
	style := oauth2.AuthStyleInHeader
	if c.TokenAuthMethod == "client_secret_post" {
		style = oauth2.AuthStyleInParams
	}
	keyset := core.NewRemoteKeySet(core.ClientContext(ctx, httpClient), m.JWKSURI)
	return &Client{Connection: c, Metadata: m, HTTP: httpClient, OAuth: oauth2.Config{ClientID: c.ClientID, ClientSecret: c.ClientSecret, RedirectURL: callback, Scopes: c.Scopes, Endpoint: oauth2.Endpoint{AuthURL: m.AuthorizationEndpoint, TokenURL: m.TokenEndpoint, AuthStyle: style}}, Verifier: core.NewVerifier(c.Issuer, keyset, &core.Config{ClientID: c.ClientID, SupportedSigningAlgs: c.SigningAlgs})}, nil
}
func (c *Client) Context(ctx context.Context) context.Context { return core.ClientContext(ctx, c.HTTP) }
func (c *Client) AuthorizationURL(state, nonce, verifier string) string {
	opts := []oauth2.AuthCodeOption{core.Nonce(nonce), oauth2.S256ChallengeOption(verifier)}
	for k, v := range c.Connection.AuthParams {
		opts = append(opts, oauth2.SetAuthURLParam(k, v))
	}
	return c.OAuth.AuthCodeURL(state, opts...)
}

// LogoutURL builds the standard OpenID Connect RP-Initiated Logout URL from
// validated discovery metadata. It uses client_id only, never id_token_hint or
// a request-supplied redirect, and sets the exact fixed callback/state values.
func (c *Client) LogoutURL(postLogoutRedirectURI, state string) (string, error) {
	if c.Metadata.EndSessionEndpoint == "" || postLogoutRedirectURI == "" || len(state) < 16 || len(state) > 512 {
		return "", ErrInvalid
	}
	endpoint, err := url.Parse(c.Metadata.EndSessionEndpoint)
	if err != nil || endpoint.Host == "" || endpoint.User != nil || endpoint.Fragment != "" || endpoint.RawQuery != "" || (endpoint.Scheme != "https" && endpoint.Scheme != "http") {
		return "", ErrInvalid
	}
	redirect, err := url.Parse(postLogoutRedirectURI)
	if err != nil || redirect.Host == "" || redirect.User != nil || redirect.Fragment != "" || redirect.RawQuery != "" || (redirect.Scheme != "https" && redirect.Scheme != "http") {
		return "", ErrInvalid
	}
	q := endpoint.Query()
	q.Set("client_id", c.Connection.ClientID)
	q.Set("post_logout_redirect_uri", redirect.String())
	q.Set("state", state)
	endpoint.RawQuery = q.Encode()
	return endpoint.String(), nil
}

func (c *Client) Exchange(ctx context.Context, code, verifier string) (*oauth2.Token, error) {
	token, err := c.OAuth.Exchange(c.Context(ctx), code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, ErrUnauthenticated
	}
	if token.AccessToken == "" || !strings.EqualFold(token.TokenType, "bearer") {
		return nil, ErrUnauthenticated
	}
	return token, nil
}

// Refresh forces a real refresh call: it does not use request-driven sliding TTL.
// Cross-instance rotation leases/CAS are owned by the Starter session service.
func (c *Client) Refresh(ctx context.Context, refresh string) (*oauth2.Token, error) {
	token, err := c.OAuth.TokenSource(c.Context(ctx), &oauth2.Token{RefreshToken: refresh}).Token()
	if err != nil {
		var retrieve *oauth2.RetrieveError
		if errors.As(err, &retrieve) && retrieve.Response != nil && retrieve.Response.StatusCode < 500 {
			return nil, ErrUnauthenticated
		}
		return nil, ErrUnavailable
	}
	if token.AccessToken == "" || !strings.EqualFold(token.TokenType, "bearer") {
		return nil, ErrUnauthenticated
	}
	return token, nil
}

type Proof struct {
	Subject  string
	Claims   map[string]json.RawMessage
	Expiry   time.Time
	Nonce    string
	AuthTime *time.Time
}

func (c *Client) Verify(ctx context.Context, token *oauth2.Token, expectedSubject, nonce string, refresh bool) (Proof, error) {
	var out Proof
	raw, ok := token.Extra("id_token").(string)
	if !ok || raw == "" {
		return out, ErrUnauthenticated
	}
	verified, err := c.Verifier.Verify(c.Context(ctx), raw)
	if err != nil {
		return out, ErrUnauthenticated
	}
	if verified.Issuer != c.Connection.Issuer || verified.Subject == "" || len(verified.Subject) > 255 || verified.IssuedAt.IsZero() || verified.IssuedAt.After(time.Now().Add(time.Minute)) || expectedSubject != "" && verified.Subject != expectedSubject {
		return out, ErrUnauthenticated
	}
	if !refresh && verified.Nonce == "" || verified.Nonce != "" && subtle.ConstantTimeCompare([]byte(verified.Nonce), []byte(nonce)) != 1 {
		return out, ErrUnauthenticated
	}
	claims := map[string]json.RawMessage{}
	if err := verified.Claims(&claims); err != nil {
		return out, ErrUnauthenticated
	}
	var azp string
	if data, ok := claims["azp"]; ok {
		if err := json.Unmarshal(data, &azp); err != nil {
			return out, ErrUnauthenticated
		}
	}
	if len(verified.Audience) > 1 && azp == "" || azp != "" && azp != c.Connection.ClientID {
		return out, ErrUnauthenticated
	}
	if verified.AccessTokenHash != "" {
		if err := verified.VerifyAccessToken(token.AccessToken); err != nil {
			return out, ErrUnauthenticated
		}
	}
	var authTime *time.Time
	if data, ok := claims["auth_time"]; ok {
		var seconds int64
		if err := json.Unmarshal(data, &seconds); err != nil || seconds <= 0 {
			return out, ErrUnauthenticated
		}
		value := time.Unix(seconds, 0).UTC()
		authTime = &value
	}
	return Proof{Subject: verified.Subject, Claims: claims, Expiry: verified.Expiry, Nonce: verified.Nonce, AuthTime: authTime}, nil
}

type resource struct{ client *Client }

func (r resource) IntrospectionURL() string { return r.client.Metadata.IntrospectionEndpoint }
func (r resource) TokenEndpoint() string    { return r.client.Metadata.TokenEndpoint }
func (r resource) HttpClient() *http.Client { return r.client.HTTP }
func (r resource) AuthFn() (any, error) {
	c := r.client.Connection
	if c.TokenAuthMethod == "client_secret_post" {
		return zhttp.FormAuthorization(func(v url.Values) { v.Set("client_id", c.ClientID); v.Set("client_secret", c.ClientSecret) }), nil
	}
	return zhttp.AuthorizeBasic(c.ClientID, c.ClientSecret), nil
}

// Introspect uses ZITADEL's RFC7662 codec and injected client for either standard
// client authentication method. Starter enforces identity/client binding claims.
func (c *Client) Introspect(ctx context.Context, token, subject string) (time.Time, error) {
	if c.Metadata.IntrospectionEndpoint == "" {
		return time.Time{}, ErrInvalid
	}
	result, err := rs.Introspect[*zoidc.IntrospectionResponse](ctx, resource{c}, token)
	if err != nil {
		return time.Time{}, ErrUnavailable
	}
	if result == nil || !result.Active || result.Subject != subject {
		return time.Time{}, ErrUnauthenticated
	}
	if result.Issuer != "" && result.Issuer != c.Connection.Issuer {
		return time.Time{}, ErrUnauthenticated
	}
	if result.ClientID != "" {
		if result.ClientID != c.Connection.ClientID {
			return time.Time{}, ErrUnauthenticated
		}
	} else if !contains([]string(result.Audience), c.Connection.ClientID) {
		return time.Time{}, ErrUnauthenticated
	}
	expiry := result.Expiration.AsTime()
	if !expiry.IsZero() && !expiry.After(time.Now()) {
		return time.Time{}, ErrUnauthenticated
	}
	return expiry, nil
}
