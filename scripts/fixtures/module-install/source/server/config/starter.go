package config

import (
	"fmt"
)

// Starter controls the downstream application boundary. The zero value is production.
type Starter struct {
	Tunnel           StarterTunnel `mapstructure:"tunnel" json:"tunnel" yaml:"tunnel"`
	Operations       bool          `mapstructure:"operations" json:"operations" yaml:"operations"`
	ObserveTokenEnv  string        `mapstructure:"observe-token-env" json:"observe-token-env" yaml:"observe-token-env"`
	WebUI            bool          `mapstructure:"web-ui" json:"web-ui" yaml:"web-ui"`
	HeaderOnly       bool          `mapstructure:"header-only" json:"header-only" yaml:"header-only"`
	TrustedProxies   []string      `mapstructure:"trusted-proxies" json:"trusted-proxies" yaml:"trusted-proxies"`
	Customers        bool          `mapstructure:"customers" json:"customers" yaml:"customers"`
	Attachments      bool          `mapstructure:"attachments" json:"attachments" yaml:"attachments"`
	MemberManagement bool          `mapstructure:"member-management" json:"member-management" yaml:"member-management"`
	Modules          []string      `mapstructure:"modules" json:"modules" yaml:"modules"`
	Auth             StarterAuth   `mapstructure:"auth" json:"auth" yaml:"auth"`
	OIDC             StarterOIDC   `mapstructure:"oidc" json:"oidc" yaml:"oidc"`
	Environment      string        `mapstructure:"environment" json:"environment" yaml:"environment"`
	Projects         bool          `mapstructure:"projects" json:"projects" yaml:"projects"`
}

func (s Starter) IsProduction() bool { return s.Environment == "" || s.Environment == "production" }

func (s Server) ValidateStarter() error {
	if ms := s.Starter.Tunnel.GatewayAdmissionMilliseconds; ms != 0 && (ms < 2000 || ms > 5000) {
		return fmt.Errorf("tunnel gateway admission milliseconds must be zero or 2000..5000")
	}
	if s.Starter.Environment != "" && s.Starter.Environment != "development" && s.Starter.Environment != "production" {
		return fmt.Errorf("starter.environment must be development or production")
	}
	if s.Starter.IsProduction() {
		if !s.System.DisableAutoMigrate {
			return fmt.Errorf("production requires system.disable-auto-migrate: true")
		}
	}
	if s.System.DbType != "pgsql" && s.System.DbType != "sqlite" {
		return fmt.Errorf("Starter current schema supports pgsql and sqlite only")
	}
	if !s.System.DisableAutoMigrate {
		return fmt.Errorf("current schema requires disable-auto-migrate")
	}
	prefix, singular := s.Sqlite.Prefix, s.Sqlite.Singular
	if s.System.DbType == "pgsql" {
		prefix, singular = s.Pgsql.Prefix, s.Pgsql.Singular
	}
	if prefix != "" || singular {
		return fmt.Errorf("current schema requires standard table names (no prefix/singular)")
	}

	if s.Starter.Operations && (!s.Starter.Projects || s.Starter.ObserveTokenEnv == "") {
		return fmt.Errorf("operations requires projects and observe-token-env")
	}
	if s.Starter.WebUI && (!s.Starter.Projects || s.System.RouterPrefix != "/api") {
		return fmt.Errorf("web-ui requires projects and /api router prefix")
	}
	if s.Starter.Customers && !s.Starter.Projects {
		return fmt.Errorf("starter.customers requires starter.projects")
	}
	if s.Starter.Attachments && !s.Starter.Projects {
		return fmt.Errorf("starter.attachments requires starter.projects")
	}
	if s.Starter.MemberManagement && !s.Starter.Projects {
		return fmt.Errorf("starter.member-management requires starter.projects")
	}
	if len(s.Starter.Modules) > 0 && !s.Starter.Projects {
		return fmt.Errorf("starter.modules requires starter.projects for shared membership discovery")
	}
	seen := map[string]bool{}
	for _, name := range s.Starter.Modules {
		if name != "workorders" || seen[name] {
			return fmt.Errorf("unknown or duplicate starter module: %s", name)
		}
		seen[name] = true
	}
	return s.validateOIDC()
}
