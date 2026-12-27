package edge

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

const CredentialFormat = "starter-edge-credential/v1"
const MaxCodeBytes = 2048

var tenantIDPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`)

// Reject alternate case spellings as well as duplicate, missing and unknown fields.
// encoding/json alone permits case-insensitive aliases for the same destination.
func exactFields(data []byte, dst any, names ...string) bool {
	var fields map[string]json.RawMessage
	if httpinput.Decode(data, dst) != nil || json.Unmarshal(data, &fields) != nil || len(names) != len(fields) {
		return false
	}
	for _, name := range names {
		if v, ok := fields[name]; !ok || bytes.Equal(bytes.TrimSpace(v), []byte("null")) {
			return false
		}
	}
	return true
}

func validOrigin(origin string) bool {
	u, err := agentmeta.ConsoleOrigin(origin)
	return err == nil && u.Scheme == "https" && u.String() == origin
}

// DecodeEnrollmentCode only checks an operator-selected identity and origin.
// Never use the code to choose a network destination or a filesystem path.
func DecodeEnrollmentCode(line []byte, id, origin string) (Registration, error) {
	var m Registration
	if len(line) > MaxCodeBytes || !bytes.HasPrefix(line, []byte("se1.")) || bytes.ContainsAny(line, "\r\n") {
		return m, ErrAgentConfig
	}
	data, err := base64.RawURLEncoding.Strict().DecodeString(string(line[4:]))
	if err != nil || !exactFields(data, &m, "controlOrigin", "tenantId", "siteId", "agentId", "generation", "version", "expiresAt", "token") ||
		!validOrigin(origin) || origin != m.ControlOrigin || !agentmeta.CanonicalUUID(id) || m.AgentID != id ||
		!agentmeta.CanonicalUUID(m.SiteID) || !tenantIDPattern.MatchString(m.TenantID) || m.Generation < 1 || m.Version < 1 ||
		!validOpaque(m.Token) || !m.ExpiresAt.After(time.Now()) {
		return Registration{}, ErrAgentConfig
	}
	return m, nil
}

// ParseCredential validates local private storage against the independently
// selected instance and current protected configuration, including on restart.
func ParseCredential(data []byte, id, origin string) (Credential, error) {
	var c Credential
	if len(data) > 4096 || !exactFields(data, &c, "format", "agentId", "generation", "controlOrigin", "secret") ||
		c.Format != CredentialFormat || !agentmeta.CanonicalUUID(id) || c.AgentID != id || !validOrigin(c.ControlOrigin) ||
		c.ControlOrigin != origin || c.Generation < 1 || !validOpaque(c.Secret) {
		return Credential{}, ErrAgentConfig
	}
	return c, nil
}

func validOpaque(s string) bool {
	if len(s) != 43 || strings.ContainsAny(s, "\r\n") {
		return false
	}
	_, err := base64.RawURLEncoding.Strict().DecodeString(s)
	return err == nil
}
