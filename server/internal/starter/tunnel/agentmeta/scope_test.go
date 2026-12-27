package agentmeta

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

const scopeAgent = "11111111-1111-4111-8111-111111111111"
const scopeNonce = "22222222-2222-4222-8222-222222222222"

func TestScopeExactEndpointsAndHeaderBudget(t *testing.T) {
	vectors := map[string]string{
		"app.example:443":  "w-5dyvd9EnWy8N2dXFNtFnx-mEekCNQBR52WT-0gKNA",
		"[2001:db8::1]:80": "3yc1cnokYsFQ1xeaVYrxmLg7njNj7koWfomgr6t99Fo",
		"127.0.0.1:8080":   "tnj6d93kQvawui-joPSvI431eQZmv7JBRAXy78AcksY",
	}
	for addr, want := range vectors {
		if got, err := targetDigest(addr); err != nil || got != want {
			t.Fatal("endpoint digest changed", addr)
		}
	}
	var addresses []string
	for _, origin := range []string{"https://app.example", "https://app.example:443", "http://[2001:db8:0::1]", "http://127.0.0.1:8080"} {
		u, err := ParseOrigin(origin)
		if err != nil {
			t.Fatal(err)
		}
		addresses = append(addresses, TargetAddress(*u))
	}
	read := func(addrs []string) TargetScope {
		t.Helper()
		value, err := ScopeValue(scopeNonce, scopeAgent, 3, 5, addrs)
		if err != nil || len(value) > MaxScopeHeader {
			t.Fatal("scope outside response budget")
		}
		s, err := ReadScope(http.Header{ScopeHeader: {value}}, scopeNonce, scopeAgent, 3)
		if err != nil || s.SiteRevision != 5 {
			t.Fatal("invalid round trip")
		}
		return s
	}
	scope := read(addresses)
	if len(scope.Targets) != 3 || !scope.Allows("tcp", "APP.EXAMPLE:443") || !scope.Allows("tcp6", "[2001:db8::1]:80") || !scope.Allows("tcp4", "127.0.0.1:8080") {
		t.Fatal("canonical scope mismatch")
	}
	for _, address := range []string{"app.example:80", "app.example.:443", "other.app.example:443", "[2001:db8::1%zone]:80", "127.0.0.2:8080", "http://app.example:443", "app.example", "app.example:65536", "*.example:443"} {
		if scope.Allows("tcp", address) {
			t.Fatal("unapproved endpoint accepted", address)
		}
	}
	if scope.Allows("udp", addresses[0]) || read(nil).Allows("tcp", addresses[0]) {
		t.Fatal("unsupported network or empty scope accepted")
	}
	addresses = nil
	for i := range MaxTargets {
		addresses = append(addresses, fmt.Sprintf("app%d.internal:8080", i))
	}
	if len(read(addresses).Targets) != MaxTargets {
		t.Fatal("scope truncated")
	}
	if _, err := ScopeValue(scopeNonce, scopeAgent, 3, 5, append(addresses, addresses[0])); err == nil {
		t.Fatal("oversize site accepted")
	}
}

func TestScopeRequiresOneStrictCanonicalGenerationBoundHeader(t *testing.T) {
	value, _ := ScopeValue(scopeNonce, scopeAgent, 4, 10, []string{"app.example:443"})
	raw, _ := base64.RawURLEncoding.DecodeString(value)
	bad := func(from, to string) string {
		return base64.RawURLEncoding.EncodeToString([]byte(strings.Replace(string(raw), from, to, 1)))
	}
	for _, values := range [][]string{nil, {value, value}, {value + "="}, {strings.Repeat("A", MaxScopeHeader+1)},
		{bad("version", "Version")}, {bad("{", `{"version":1,`)}, {bad("{", `{"foreign":true,`)},
		{bad(`"version":1`, `"version":2`)}, {bad(`"siteRevision":10`, `"siteRevision":0`)},
		{bad(scopeNonce, scopeAgent)}, {bad(scopeAgent, scopeNonce)}, {bad(`"generation":4`, `"generation":5`)},
		{bad(`"targets":[`, `"targets":["bad",`)}} {
		if _, err := ReadScope(http.Header{ScopeHeader: values}, scopeNonce, scopeAgent, 4); err == nil {
			t.Fatal("invalid target scope accepted")
		}
	}
}
