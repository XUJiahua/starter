// Package oidcfixture is disposable test infrastructure, never application
// runtime wiring. ZITADEL implements discovery, PKCE, signing, code exchange,
// introspection and rotating refresh tokens; this package supplies test people,
// a tiny login form and controlled failure injection.
package oidcfixture

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"html/template"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/zitadel/oidc/v3/example/server/storage"
	"github.com/zitadel/oidc/v3/pkg/op"
)

type Users struct {
	mu       sync.RWMutex
	people   map[string]storage.User
	disabled map[string]bool
}

func NewUsers(people ...storage.User) *Users {
	u := &Users{people: map[string]storage.User{}, disabled: map[string]bool{}}
	for _, p := range people {
		u.people[p.ID] = p
	}
	return u
}
func (u *Users) GetUserByID(id string) *storage.User {
	u.mu.RLock()
	defer u.mu.RUnlock()
	v, ok := u.people[id]
	if !ok || u.disabled[id] {
		return nil
	}
	return &v
}
func (u *Users) GetUserByUsername(name string) *storage.User {
	u.mu.RLock()
	defer u.mu.RUnlock()
	for _, v := range u.people {
		if v.Username == name && !u.disabled[v.ID] {
			copy := v
			return &copy
		}
	}
	return nil
}
func (u *Users) ExampleClientID() string { return "fixture" }
func (u *Users) Disable(id string, disabled bool) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.disabled[id] = disabled
}

type Store struct {
	*storage.Storage
	users    *Users
	Provider *Provider
}

func (s *Store) TokenRequestByRefreshToken(ctx context.Context, raw string) (op.RefreshTokenRequest, error) {
	s.Provider.RefreshCalls.Add(1)
	s.Provider.mu.RLock()
	before := s.Provider.BeforeRefresh
	s.Provider.mu.RUnlock()
	if before != nil {
		before()
	}
	request, e := s.Storage.TokenRequestByRefreshToken(ctx, raw)
	if e != nil {
		return nil, e
	}
	if s.users.GetUserByID(request.GetSubject()) == nil {
		return nil, errors.New("fixture user disabled")
	}
	return request, nil
}

type client struct {
	op.Client
	provider *Provider
}

func (c client) RedirectURIs() []string {
	c.provider.mu.RLock()
	defer c.provider.mu.RUnlock()
	return []string{c.provider.callback}
}

func (c client) IDTokenUserinfoClaimsAssertion() bool { return true }
func (s *Store) GetClientByClientID(ctx context.Context, id string) (op.Client, error) {
	c, e := s.Storage.GetClientByClientID(ctx, id)
	if e != nil {
		return nil, e
	}
	return client{c, s.Provider}, nil
}

type Provider struct {
	Store                            *Store
	Users                            *Users
	Handler                          http.Handler
	NoIntrospection                  bool
	NoEndSession                     bool
	IntrospectionCalls, RefreshCalls atomic.Int64
	Unavailable                      atomic.Bool
	OmitRefreshIDToken               atomic.Bool
	mu                               sync.RWMutex
	BeforeRefresh                    func()
	callback                         string
}

func (p *Provider) SetCallback(value string) { p.mu.Lock(); defer p.mu.Unlock(); p.callback = value }

func (p *Provider) SetBeforeRefresh(f func()) { p.mu.Lock(); defer p.mu.Unlock(); p.BeforeRefresh = f }
func New(issuer, clientID, secret, callback string, users *Users, noIntrospection bool) (*Provider, error) {
	return NewWithOptions(issuer, clientID, secret, callback, users, noIntrospection, false)
}

func NewWithOptions(issuer, clientID, secret, callback string, users *Users, noIntrospection, noEndSession bool) (*Provider, error) {
	p := &Provider{Users: users, NoIntrospection: noIntrospection, NoEndSession: noEndSession, callback: callback}
	s := &Store{Storage: storage.NewStorageWithClients(users, map[string]*storage.Client{clientID: storage.WebClient(clientID, secret, callback)}), users: users, Provider: p}
	p.Store = s
	var key [32]byte
	if _, e := rand.Read(key[:]); e != nil {
		return nil, e
	}
	config := &op.Config{CryptoKey: key, CryptoKeyId: "disposable", CodeMethodS256: true, AuthMethodPost: true, GrantTypeRefreshToken: true}
	options := []op.Option{}
	if strings.HasPrefix(issuer, "http://127.0.0.1:") || strings.HasPrefix(issuer, "http://localhost:") {
		options = append(options, op.WithAllowInsecure())
	}
	provider, e := op.NewProvider(config, s, op.StaticIssuer(issuer), options...)
	if e != nil {
		return nil, e
	}
	callbackURL := op.AuthCallbackURL(provider)
	interceptor := op.NewIssuerInterceptor(provider.IssuerFromRequest)
	mux := http.NewServeMux()
	mux.HandleFunc("/login/username", interceptor.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			login.Execute(w, r.URL.Query().Get("authRequestID"))
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 8192)
		if r.Method != http.MethodPost || r.ParseForm() != nil || s.CheckUsernamePassword(r.Form.Get("username"), r.Form.Get("password"), r.Form.Get("id")) != nil {
			http.Error(w, "fixture login rejected", http.StatusUnauthorized)
			return
		}
		http.Redirect(w, r, callbackURL(r.Context(), r.Form.Get("id")), http.StatusFound)
	}))
	mux.Handle("/", provider)
	p.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if p.Unavailable.Load() {
			http.Error(w, "fixture unavailable", http.StatusServiceUnavailable)
			return
		}
		if strings.Contains(r.URL.Path, "introspect") {
			p.IntrospectionCalls.Add(1)
			if p.NoIntrospection {
				http.NotFound(w, r)
				return
			}
		}
		discovery := strings.HasSuffix(r.URL.Path, "/.well-known/openid-configuration")
		filterToken := p.OmitRefreshIDToken.Load() && r.Method == http.MethodPost && r.URL.Path == "/oauth/token" && r.ParseForm() == nil && r.PostForm.Get("grant_type") == "refresh_token"
		if discovery && (p.NoIntrospection || p.NoEndSession) || filterToken {
			recorder := httptest.NewRecorder()
			mux.ServeHTTP(recorder, r)
			data := map[string]json.RawMessage{}
			if recorder.Code == http.StatusOK && json.Unmarshal(recorder.Body.Bytes(), &data) == nil {
				if discovery {
					if p.NoIntrospection {
						delete(data, "introspection_endpoint")
						delete(data, "introspection_endpoint_auth_methods_supported")
					}
					if p.NoEndSession {
						delete(data, "end_session_endpoint")
					}
				} else {
					delete(data, "id_token")
				}
				for k, v := range recorder.Header() {
					w.Header()[k] = v
				}
				w.Header().Del("Content-Length")
				json.NewEncoder(w).Encode(data)
				return
			}
			for k, v := range recorder.Header() {
				w.Header()[k] = v
			}
			w.WriteHeader(recorder.Code)
			w.Write(recorder.Body.Bytes())
			return
		}
		mux.ServeHTTP(w, r)
	})
	return p, nil
}

var login = template.Must(template.New("login").Parse(`<!doctype html><html lang="en"><title>Disposable OIDC fixture</title><form method="post"><input name="id" type="hidden" value="{{.}}"><label>Username<input name="username" autocomplete="username"></label><label>Password<input name="password" type="password" autocomplete="current-password"></label><button>Sign in</button></form></html>`))

// User is an alias to the library example's test-only directory record.
type User = storage.User
