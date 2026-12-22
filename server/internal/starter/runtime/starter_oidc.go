package runtime

import (
	"encoding/base64"
	"fmt"
	"os"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/identityhttp"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/modules"
	"github.com/XUJiahua/starter/server/internal/starter/oidcauth"
	"github.com/XUJiahua/starter/server/internal/starter/passwordauth"
	"github.com/XUJiahua/starter/server/internal/starter/providers"
)

func vaultFromEnv(name string, required bool) (*identitystore.Vault, error) {
	raw := os.Getenv(name)
	if raw == "" && !required {
		return nil, nil
	}
	key, e := base64.StdEncoding.DecodeString(raw)
	if e != nil || len(key) != identitystore.EncryptionKeyBytes {
		return nil, fmt.Errorf("identity encryption key environment variable %s must contain base64 of %d bytes", name, identitystore.EncryptionKeyBytes)
	}
	return identitystore.NewVault(key)
}
func (r *Runtime) identityServices() (*identityhttp.Auth, *identityadmin.Service, *providers.Service, error) {
	cfg := r.Config.Starter
	mode := cfg.Auth.EffectiveMode()
	local := cfg.Auth.LocalAllowed()
	oidc := cfg.OIDC
	admin := identityadmin.New(r.DB, modules.Catalog(), mode, local)
	providerKey := oidc.ProviderSecretKeyEnv
	if providerKey == "" {
		providerKey = "STARTER_PROVIDER_SECRET_KEY"
	}
	sessionKey := oidc.SessionKeyEnv
	if sessionKey == "" {
		sessionKey = "STARTER_SESSION_KEY"
	}
	secret, e := vaultFromEnv(providerKey, mode != "local")
	if e != nil {
		return nil, nil, nil, e
	}
	session, e := vaultFromEnv(sessionKey, mode != "local")
	if e != nil {
		return nil, nil, nil, e
	}
	if secret != nil && session != nil && secret.KeyID() == session.KeyID() {
		return nil, nil, nil, fmt.Errorf("provider and session encryption keys must differ")
	}
	policy := oidc.SSRF
	policy.Development = !cfg.IsProduction()
	ps, e := providers.New(admin, secret, policy)
	if e != nil {
		return nil, nil, nil, e
	}
	external, e := oidcauth.New(oidcauth.Options{ControlPlane: cfg.Tunnel.Enabled, Admin: admin, Providers: ps, Vault: session, Mode: mode, PublicBaseURL: oidc.PublicBaseURL, TTL: time.Duration(oidc.SessionTTLSeconds) * time.Second, Maximum: time.Duration(oidc.MaxSessionSeconds) * time.Second})
	if e != nil {
		return nil, nil, nil, e
	}
	auth := identityhttp.NewAuth(identityhttp.AuthOptions{Admin: admin, Local: passwordauth.New(r.DB, local), External: external, Mode: mode, AllowLocal: local, Secure: cfg.IsProduction(), ControlPlane: cfg.Tunnel.Enabled, PublicBase: oidc.PublicBaseURL, Log: r.Log})
	return auth, admin, ps, nil
}
