package config

// StarterTunnel is trusted deployment configuration. A client cannot select the
// control cookie profile, virtual hosts, upstream CA or gateway encryption key.
type StarterTunnel struct {
	GatewayAdmissionMilliseconds int               `mapstructure:"gateway-admission-milliseconds" json:"gatewayAdmissionMilliseconds" yaml:"gateway-admission-milliseconds"`
	SharedEntryDigests           map[string]string `mapstructure:"shared-entry-digests" json:"sharedEntryDigests" yaml:"shared-entry-digests"`
	AgentCatalogFile             string            `mapstructure:"agent-catalog-file" json:"agentCatalogFile" yaml:"agent-catalog-file"`
	AgentBundleDirectory         string            `mapstructure:"agent-bundle-directory" json:"agentBundleDirectory" yaml:"agent-bundle-directory"`
	ApplicationHosts             []string          `mapstructure:"application-hosts" json:"applicationHosts" yaml:"application-hosts"`
	// ConsoleURL is the control console origin. It is never read from the tunnel
	// file; starterd derives it from STARTER_PUBLIC_URL.
	ConsoleURL string `mapstructure:"-" json:"-" yaml:"-"`
}

// Prepared reports whether the deployment prepared the tunnel. Whether it runs
// is a platform administrator decision stored online; it starts disabled.
func (t StarterTunnel) Prepared() bool { return len(t.ApplicationHosts) > 0 }
