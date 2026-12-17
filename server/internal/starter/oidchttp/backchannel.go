package oidchttp

import (
	"bytes"
	"crypto/sha256"
	"crypto/subtle"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

type sdkTransport struct {
	tr                           *http.Transport
	base, client, callback, mode string
	secretHash                   [32]byte
}

var (
	callbackPath    = regexp.MustCompile(`^/api/starter/auth/oidc/[a-f0-9]{8}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{4}-[a-f0-9]{12}/callback$`)
	verifierPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{43}$`)
)

func (p Policy) sdkTransport(c SDKApproval) (*sdkTransport, error) {
	u, err := url.Parse(c.Callback)
	if err != nil || len(c.Callback) > 512 || u.Hostname() == "" || u.User != nil || !callbackPath.MatchString(u.Path) || c.Callback != "https://"+u.Host+u.Path ||
		!validCallbackHost(u) || c.Mode != "introspection" && c.Mode != "refresh" || c.SecretHash == [32]byte{} || c.SecretHash == sha256.Sum256(nil) {
		return nil, ErrTarget
	}
	tr, err := p.pinnedRealm(c.Issuer, c.Address, c.CA)
	if err != nil {
		return nil, err
	}
	return &sdkTransport{tr, c.Issuer + "/protocol/openid-connect/", c.Binding.ClientID, c.Callback, c.Mode, c.SecretHash}, nil
}

func validCallbackHost(u *url.URL) bool {
	host := u.Hostname()
	if len(host) > 253 || !strings.Contains(host, ".") {
		return false
	}
	for _, label := range strings.Split(host, ".") {
		if !dnsLabel.MatchString(label) {
			return false
		}
	}
	if u.Port() == "" {
		return u.Host == host
	}
	n, err := strconv.Atoi(u.Port())
	return err == nil && n > 0 && n <= 65535 && u.Host == host+":"+strconv.Itoa(n)
}

func (t *sdkTransport) roundTrip(r *http.Request) (*http.Response, error) {
	if r.URL == nil || r.Host != r.URL.Host || len(r.TransferEncoding) != 0 || len(r.Trailer) != 0 {
		return nil, ErrTarget
	}
	raw := r.URL.String()
	if r.Method == http.MethodGet && raw == t.base+"certs" && len(r.Header) == 1 && len(r.Header.Values("Cache-Control")) == 1 && r.Header.Get("Cache-Control") == "no-cache" && r.Body == nil && r.ContentLength == 0 {
		req, err := http.NewRequestWithContext(r.Context(), http.MethodGet, raw, nil)
		if err != nil {
			return nil, ErrTarget
		}
		req.Header.Set("Cache-Control", "no-cache")
		return boundedRoundTrip(t.tr, req)
	}
	const maxForm = 16 << 10
	const formType = "application/x-www-form-urlencoded"
	if r.Method != http.MethodPost || r.Body == nil || r.ContentLength <= 0 || r.ContentLength > maxForm ||
		(raw != t.base+"token" && (t.mode != "introspection" || raw != t.base+"token/introspect")) ||
		len(r.Header) != 2 || len(r.Header.Values("Content-Type")) != 1 || r.Header.Get("Content-Type") != formType ||
		len(r.Header.Values("Authorization")) != 1 || len(r.Header.Get("Authorization")) > 8192 {
		return nil, ErrTarget
	}
	user, pass, ok := r.BasicAuth()
	secret, err := url.QueryUnescape(pass)
	hash := sha256.Sum256([]byte(secret))
	if !ok || user != url.QueryEscape(t.client) || err != nil || url.QueryEscape(secret) != pass || subtle.ConstantTimeCompare(hash[:], t.secretHash[:]) != 1 {
		return nil, ErrTarget
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxForm+1))
	if err != nil || int64(len(body)) != r.ContentLength || !t.permits(raw, string(body)) {
		return nil, ErrTarget
	}
	// Reconstruct only the SDK's validated method, form and Basic credentials.
	req, err := http.NewRequestWithContext(r.Context(), http.MethodPost, raw, bytes.NewReader(body))
	if err != nil {
		return nil, ErrTarget
	}
	req.Header.Set("Content-Type", formType)
	req.SetBasicAuth(user, pass)
	return boundedRoundTrip(t.tr, req)
}

func (t *sdkTransport) permits(raw, body string) bool {
	v, err := url.ParseQuery(body)
	if err != nil || v.Encode() != body {
		return false
	}
	for _, values := range v {
		if len(values) != 1 || values[0] == "" || strings.ContainsAny(values[0], "\x00\r\n") {
			return false
		}
	}
	if raw == t.base+"token/introspect" {
		return len(v) == 1 && v.Get("token") != ""
	}
	switch v.Get("grant_type") {
	case "authorization_code":
		return len(v) == 4 && v.Get("code") != "" && v.Get("redirect_uri") == t.callback && verifierPattern.MatchString(v.Get("code_verifier"))
	case "refresh_token":
		return t.mode == "refresh" && len(v) == 2 && v.Get("refresh_token") != ""
	}
	return false
}
