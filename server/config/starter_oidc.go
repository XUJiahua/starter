package config

import (
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/oidchttp"
	"net"
	"net/url"
	"strings"
)

type StarterOIDC struct {
	ProviderSecretKeyEnv string          `mapstructure:"provider-secret-key-env" json:"provider-secret-key-env" yaml:"provider-secret-key-env"`
	MaxSessionSeconds    int             `mapstructure:"max-session-seconds" json:"max-session-seconds" yaml:"max-session-seconds"`
	SSRF                 oidchttp.Policy `mapstructure:"ssrf" json:"ssrf" yaml:"ssrf"`
	PublicBaseURL        string          `mapstructure:"public-base-url" json:"public-base-url" yaml:"public-base-url"`
	SessionKeyEnv        string          `mapstructure:"session-key-env" json:"session-key-env" yaml:"session-key-env"`
	SessionTTLSeconds    int             `mapstructure:"session-ttl-seconds" json:"session-ttl-seconds" yaml:"session-ttl-seconds"`
}

func (s Server) validateOIDC() error {
	cfg := s.Starter.OIDC
	mode := s.Starter.Auth.EffectiveMode()
	if mode != "local" && mode != "oidc" && mode != "mixed" {
		return fmt.Errorf("starter.auth.mode must be local, oidc or mixed")
	}
	if mode == "local" && !s.Starter.Auth.LocalAllowed() {
		return fmt.Errorf("local mode requires local password login")
	}
	if cfg.SessionTTLSeconds != 0 && (cfg.SessionTTLSeconds < 60 || cfg.SessionTTLSeconds > 3600) {
		return fmt.Errorf("OIDC session-ttl-seconds must be 60..3600")
	}
	ttl := cfg.SessionTTLSeconds
	if ttl == 0 {
		ttl = 900
	}
	if cfg.MaxSessionSeconds != 0 && (cfg.MaxSessionSeconds < ttl || cfg.MaxSessionSeconds > 86400) {
		return fmt.Errorf("OIDC max-session-seconds must be TTL..86400")
	}
	if mode != "local" || cfg.PublicBaseURL != "" {
		base, e := url.Parse(cfg.PublicBaseURL)
		if e != nil || base.Host == "" || base.User != nil || base.RawQuery != "" || base.Fragment != "" || strings.HasSuffix(cfg.PublicBaseURL, "/") {
			return fmt.Errorf("invalid OIDC public-base-url")
		}
		ip := net.ParseIP(base.Hostname())
		loop := base.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
		if base.Scheme != "https" && !(!s.Starter.IsProduction() && loop && base.Scheme == "http") {
			return fmt.Errorf("OIDC public-base-url requires HTTPS (development loopback exception only)")
		}
	}
	policy := cfg.SSRF
	policy.Development = !s.Starter.IsProduction()
	if _, e := oidchttp.New(policy); e != nil {
		return fmt.Errorf("invalid OIDC SSRF policy")
	}
	return nil
}
