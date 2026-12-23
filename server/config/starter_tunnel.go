package config

// StarterTunnel is trusted deployment configuration. A client cannot select the
// control cookie profile, virtual hosts, upstream CA or gateway encryption key.
type StarterTunnel struct {
	GatewayAdmissionMilliseconds int               `mapstructure:"gateway-admission-milliseconds" json:"gatewayAdmissionMilliseconds" yaml:"gateway-admission-milliseconds"`
	SharedEntryDigests           map[string]string `mapstructure:"shared-entry-digests" json:"sharedEntryDigests" yaml:"shared-entry-digests"`
	AgentCatalogFile             string            `mapstructure:"agent-catalog-file" json:"agentCatalogFile" yaml:"agent-catalog-file"`
	AgentBundleDirectory         string            `mapstructure:"agent-bundle-directory" json:"agentBundleDirectory" yaml:"agent-bundle-directory"`
	Enabled                      bool              `mapstructure:"enabled" json:"enabled" yaml:"enabled"`
	ConsoleURL                   string            `mapstructure:"console-url" json:"consoleURL" yaml:"console-url"`
	ApplicationHosts             []string          `mapstructure:"application-hosts" json:"applicationHosts" yaml:"application-hosts"`
	// OnlineToggle lets the built-in platform administrator enable or disable the
	// prepared tunnel at runtime. The initial state is off and a disabled tunnel
	// runs no workers; the deployment still owns topology, migrations and grants.
	OnlineToggle bool `mapstructure:"online-toggle" json:"onlineToggle" yaml:"online-toggle"`
}
