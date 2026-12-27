package agentmeta

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
)

const (
	ScopeHeader    = "X-Starter-Edge-Target-Scope"
	MaxScopeHeader = 4096
	MaxTargets     = 32
)

// TargetScope is per connection. Only canonical TCP endpoint digests travel
// over the upgrade. It cannot introduce a local CIDR, proxy or trust root.
type TargetScope struct {
	Version      int      `json:"version"`
	Nonce        string   `json:"nonce"`
	AgentID      string   `json:"agentId"`
	Generation   int64    `json:"generation"`
	SiteRevision int64    `json:"siteRevision"`
	Targets      []string `json:"targets"`
}

func TargetAddress(u url.URL) string {
	port := u.Port()
	if port == "" {
		switch u.Scheme {
		case "https":
			port = "443"
		case "http":
			port = "80"
		default:
			return ""
		}
	}
	return net.JoinHostPort(u.Hostname(), port)
}

func targetDigest(address string) (string, error) {
	host, port, err := net.SplitHostPort(address)
	if err != nil || host == "" || port == "" || strings.Trim(port, "0123456789") != "" {
		return "", ErrMetadata
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return "", ErrMetadata
	}
	host = strings.ToLower(host)
	if ip, err := netip.ParseAddr(host); err == nil {
		if ip.Zone() != "" {
			return "", ErrMetadata
		}
		host = ip.Unmap().String()
	} else if u, e := ParseOrigin("http://" + host); e != nil || u.Hostname() != host {
		return "", ErrMetadata
	}
	sum := sha256.Sum256([]byte(net.JoinHostPort(host, strconv.Itoa(n))))
	return base64.RawURLEncoding.EncodeToString(sum[:]), nil
}

func ScopeValue(nonce, id string, generation, revision int64, addresses []string) (string, error) {
	if len(addresses) > MaxTargets {
		return "", ErrMetadata
	}
	s := TargetScope{Version: 1, Nonce: nonce, AgentID: id, Generation: generation, SiteRevision: revision, Targets: make([]string, 0, len(addresses))}
	for _, address := range addresses {
		digest, err := targetDigest(address)
		if err != nil {
			return "", err
		}
		s.Targets = append(s.Targets, digest)
	}
	slices.Sort(s.Targets)
	s.Targets = slices.Compact(s.Targets)
	return s.headerValue()
}

func (s TargetScope) headerValue() (string, error) {
	if s.Version != 1 || !CanonicalUUID(s.Nonce) || !CanonicalUUID(s.AgentID) || s.Generation < 1 || s.SiteRevision < 1 || s.Targets == nil || len(s.Targets) > MaxTargets {
		return "", ErrMetadata
	}
	for i, d := range s.Targets {
		if i > 0 && d <= s.Targets[i-1] || len(d) != 43 {
			return "", ErrMetadata
		}
		raw, err := base64.RawURLEncoding.Strict().DecodeString(d)
		if err != nil || len(raw) != sha256.Size {
			return "", ErrMetadata
		}
	}
	raw, err := json.Marshal(s)
	if err != nil || base64.RawURLEncoding.EncodedLen(len(raw)) > MaxScopeHeader {
		return "", ErrMetadata
	}
	return base64.RawURLEncoding.EncodeToString(raw), nil
}

func ReadScope(headers http.Header, nonce, id string, generation int64) (TargetScope, error) {
	values := headers.Values(ScopeHeader)
	if len(values) != 1 || len(values[0]) > MaxScopeHeader {
		return TargetScope{}, ErrMetadata
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(values[0])
	var s TargetScope
	if err != nil || httpinput.Decode(raw, &s) != nil || s.Nonce != nonce || s.AgentID != id || s.Generation != generation {
		return TargetScope{}, ErrMetadata
	}
	// Both peers use this canonical encoding. This also rejects case aliases.
	if encoded, err := s.headerValue(); err != nil || encoded != values[0] {
		return TargetScope{}, ErrMetadata
	}
	return s, nil
}

func (s TargetScope) Allows(network, address string) bool {
	if network != "tcp" && network != "tcp4" && network != "tcp6" {
		return false
	}
	digest, err := targetDigest(address)
	if err != nil {
		return false
	}
	_, ok := slices.BinarySearch(s.Targets, digest)
	return ok
}
