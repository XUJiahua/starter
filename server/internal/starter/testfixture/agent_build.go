package testfixture

import (
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"runtime"
	"strings"
)

// AgentBuild is an explicit synthetic unit/integration identity. Production
// commands use compiled release metadata, never this fixture or a fallback.
func AgentBuild() agentmeta.Info {
	return agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: "11111111-1111-4111-8111-111111111111", GOOS: "linux", GOARCH: runtime.GOARCH, Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
}
