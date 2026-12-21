package edge

import (
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"net/url"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

// Runtime admission pins one explicit CA bundle to the actual TLS pool and
// configuration digest. It may be a provisioned copy of the normal system CA
// bundle; it never installs roots globally. Register/diagnose retain their
// independent existing trust behavior. File paths and credentials are excluded.
func runtimeMetadata(cfg Config, info agentmeta.Info) (*url.URL, *Policy, *x509.CertPool, agentmeta.Hello, error) {
	u, policy, err := cfg.validate()
	if err != nil {
		return nil, nil, nil, agentmeta.Hello{}, err
	}
	if !info.Valid() {
		return nil, nil, nil, agentmeta.Hello{}, agentmeta.ErrMetadata
	}
	if !filepath.IsAbs(cfg.CAFile) {
		return nil, nil, nil, agentmeta.Hello{}, ErrAgentConfig
	}
	ca, err := readLimited(cfg.CAFile, 1<<20)
	if err != nil {
		return nil, nil, nil, agentmeta.Hello{}, err
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(ca) {
		return nil, nil, nil, agentmeta.Hello{}, ErrAgentConfig
	}
	hello := agentmeta.Hello{Info: info, ConfigHash: configurationDigest(u, policy, ca, cfg.TunnelProxy)}
	return u, policy, pool, hello, nil
}

// SecurityDigest compares the same effective security set across an explicit
// local layout relocation. It grants no admission and never reads credentials.
func SecurityDigest(cfg Config, ca []byte) (string, error) {
	u, policy, err := cfg.validate()
	if err != nil || len(ca) < 1 || len(ca) > 1<<20 || !filepath.IsAbs(cfg.CAFile) {
		return "", ErrAgentConfig
	}
	if !x509.NewCertPool().AppendCertsFromPEM(ca) {
		return "", ErrAgentConfig
	}
	return configurationDigest(u, policy, ca, cfg.TunnelProxy), nil
}

func configurationDigest(u *url.URL, policy *Policy, ca []byte, tunnelProxy string) string {
	// Encode normalized effective local rules, not their display order. Exact
	// bytes of the trusted CA bundle are hashed before creating the actual pool.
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
		ControlURL, CAHash string
		Rules              []string
		TunnelProxy        string `json:"TunnelProxy,omitempty"`
	}{u.String(), digestBytes(ca), unique, tunnelProxy})
	return digestBytes(append([]byte("starter-edge-config/1\x00"), b...))
}

func digestBytes(b []byte) string { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
