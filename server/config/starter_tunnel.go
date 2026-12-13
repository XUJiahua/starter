package config

// StarterTunnel is trusted deployment configuration. A client cannot select the
// control cookie profile, virtual hosts, upstream CA or gateway encryption key.
type StarterTunnel struct {
	AgentBundleDirectory string   `mapstructure:"agent-bundle-directory" json:"agentBundleDirectory" yaml:"agent-bundle-directory"`
	Enabled              bool     `mapstructure:"enabled" json:"enabled" yaml:"enabled"`
	ConsoleURL           string   `mapstructure:"console-url" json:"consoleURL" yaml:"console-url"`
	ApplicationHosts     []string `mapstructure:"application-hosts" json:"applicationHosts" yaml:"application-hosts"`
	UpstreamCAFile       string   `mapstructure:"upstream-ca-file" json:"upstreamCAFile" yaml:"upstream-ca-file"`
}
