package config

// StarterTunnel contains internal wiring for the public console and optional
// operator-pinned artifacts. The application namespace is governed in the DB.
type StarterTunnel struct {
	NoAgentBuild                 bool
	ConsoleURL                   string
	AgentBundleDirectory         string
	AgentCatalogFile             string
	SharedEntryDigests           map[string]string
	GatewayAdmissionMilliseconds int
}
