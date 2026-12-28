package config

import "fmt"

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

// RuntimeRole chooses a static HTTP assembly. The zero value keeps the
// integrated deployment used by existing configurations.
type RuntimeRole string

const (
	Combined RuntimeRole = "combined"
	Core     RuntimeRole = "core"
	Gateway  RuntimeRole = "gateway"
)

func (s Server) ValidateRuntimeRole() error {
	switch s.Starter.RuntimeRole {
	case "", Combined:
		return nil
	case Core, Gateway:
		if s.System.DbType != "pgsql" || s.System.RouterPrefix != "/api" || s.Starter.Tunnel.ConsoleURL == "" {
			return fmt.Errorf("split runtime requires PostgreSQL and the canonical /api console")
		}
		if len(s.Starter.Tunnel.SharedEntryDigests) != 0 {
			return fmt.Errorf("shared entries require the combined runtime")
		}
		return nil
	default:
		return fmt.Errorf("runtime role must be combined, core or gateway")
	}
}
