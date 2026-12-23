package edge

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"sort"
	"strconv"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

// Runtime admission binds the effective control URL, local rules and egress
// proxy to the configuration digest. TLS uses the operating system trust store;
// Starter does not manage CA bundles. File paths and credentials are excluded.
func runtimeMetadata(cfg Config, info agentmeta.Info) (*url.URL, *Policy, agentmeta.Hello, error) {
	u, policy, err := cfg.validate()
	if err != nil {
		return nil, nil, agentmeta.Hello{}, err
	}
	if !info.Valid() {
		return nil, nil, agentmeta.Hello{}, agentmeta.ErrMetadata
	}
	hello := agentmeta.Hello{Info: info, ConfigHash: configurationDigest(u, policy, cfg.TunnelProxy)}
	return u, policy, hello, nil
}

// SecurityDigest compares the same effective security set across an explicit
// local layout relocation. It grants no admission and never reads credentials.
func SecurityDigest(cfg Config) (string, error) {
	u, policy, err := cfg.validate()
	if err != nil {
		return "", ErrAgentConfig
	}
	return configurationDigest(u, policy, cfg.TunnelProxy), nil
}

func configurationDigest(u *url.URL, policy *Policy, tunnelProxy string) string {
	// Encode normalized effective local rules, not their display order.
	rules := make([]string, 0, len(policy.rules))
	for _, r := range policy.rules {
		ports := make([]int, 0, len(r.ports))
		for port := range r.ports {
			n, _ := strconv.Atoi(port)
			ports = append(ports, n)
		}
		sort.Ints(ports)
		b, _ := json.Marshal(struct {
			CIDR, Host string
			Ports      []int
		}{r.prefix.String(), r.host, ports})
		rules = append(rules, string(b))
	}
	sort.Strings(rules)
	unique := rules[:0]
	for _, r := range rules {
		if len(unique) == 0 || unique[len(unique)-1] != r {
			unique = append(unique, r)
		}
	}
	u.Host = strings.ToLower(u.Host)
	b, _ := json.Marshal(struct {
		ControlURL  string
		Rules       []string
		TunnelProxy string `json:"TunnelProxy,omitempty"`
	}{u.String(), unique, tunnelProxy})
	return digestBytes(append([]byte("starter-edge-config/2\x00"), b...))
}

func digestBytes(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
