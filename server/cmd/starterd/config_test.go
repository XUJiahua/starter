package main

import (
	"encoding/base64"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGatewayAdmissionBudgetDeploymentFile(t *testing.T) {
	base := map[string]string{"STARTER_PUBLIC_URL": "https://starter.example", "STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=verify-full", "STARTER_OBSERVE_TOKEN": strings.Repeat("o", 40)}
	path := filepath.Join(t.TempDir(), "tunnel.json")
	base["STARTER_TUNNEL_CONFIG"] = path
	for _, tc := range []struct {
		raw   string
		want  int
		valid bool
	}{
		{`{"applicationHosts":["edge.example"]}`, 0, true}, {`{}`, 0, false}, {`{"enabled":true,"applicationHosts":["edge.example"]}`, 0, false}, {`{"consoleURL":"https://x.example","applicationHosts":["edge.example"]}`, 0, false}, {`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":0}`, 0, true},
		{`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":2000}`, 2000, true}, {`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":5000}`, 5000, true},
		{`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":1999}`, 0, false}, {`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":5001}`, 0, false},
		{`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":-1}`, 0, false}, {`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":2000.5}`, 0, false},
		{`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":"5000"}`, 0, false}, {`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":true}`, 0, false},
		{`{"applicationHosts":["edge.example"],"gatewayAdmissionMilliseconds":null}`, 0, false},
	} {
		if err := os.WriteFile(path, []byte(tc.raw), 0600); err != nil {
			t.Fatal(err)
		}
		r, err := readConfig(func(k string) string { return base[k] })
		if (err == nil) != tc.valid {
			t.Fatalf("deployment file validity mismatch: %s", tc.raw)
		}
		if err == nil && (r.Server.Starter.Tunnel.GatewayAdmissionMilliseconds != tc.want || r.Server.Starter.Tunnel.ConsoleURL != base["STARTER_PUBLIC_URL"]) {
			t.Fatal("trusted budget not preserved")
		}
	}
}

func TestProductionConfigFailsClosed(t *testing.T) {
	base := map[string]string{"STARTER_PUBLIC_URL": "https://starter.example", "STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=verify-full", "STARTER_OBSERVE_TOKEN": strings.Repeat("o", 40)}
	read := func(over map[string]string) error {
		env := func(k string) string {
			if v, ok := over[k]; ok {
				return v
			}
			return base[k]
		}
		r, e := readConfig(env)
		if e == nil {
			if !r.Server.Starter.HeaderOnly || !r.Server.System.DisableAutoMigrate {
				t.Fatal("unsafe profile")
			}
		}
		return e
	}
	if e := read(nil); e != nil {
		t.Fatal(e)
	}
	// Starter does not manage database certificates; the deployment chooses sslmode.
	for _, mode := range []string{"disable", "require"} {
		if e := read(map[string]string{"STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=" + mode}); e != nil {
			t.Fatalf("rejected sslmode=%s: %v", mode, e)
		}
	}
	for _, override := range []map[string]string{
		{"STARTER_PUBLIC_URL": "http://starter.example"}, {"STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=require&sslrootcert=/tmp/root.crt"}, {"STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=require&sslcert=/tmp/client.crt"}, {"STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=verify-full&host=127.0.0.1"}, {"STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=verify-full&sslmode=disable"}, {"STARTER_OBSERVE_TOKEN": "short"}, {"STARTER_AUTH_MODE": "unsupported"}, {"STARTER_ALLOW_LOCAL_PASSWORD_LOGIN": "no"}, {"STARTER_LOOPBACK_TEST": "1"}, {"STARTER_TRUSTED_PROXIES": "*"}, {"STARTER_PUBLIC_URL": "https://user:secret@starter.example"}, {"STARTER_PUBLIC_URL": "https://starter.example/"},
	} {
		if e := read(override); e == nil {
			t.Fatalf("accepted unsafe configuration: %v", override)
		} else if strings.Contains(e.Error(), "private") || strings.Contains(e.Error(), strings.Repeat("j", 40)) {
			t.Fatal("secret in validation error")
		}
	}
	if e := read(map[string]string{"STARTER_LOOPBACK_TEST": "1", "STARTER_LISTEN": "127.0.0.1:8080", "STARTER_PUBLIC_URL": "http://127.0.0.1:8080", "STARTER_DATABASE_DSN": "postgres://app:private@127.0.0.1/starter?sslmode=disable"}); e != nil {
		t.Fatal(e)
	}
}

func TestProductionOIDCRequiresExplicitDistinctKeysBeforeDatabase(t *testing.T) {
	base := map[string]string{"STARTER_PUBLIC_URL": "https://starter.example", "STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=verify-full", "STARTER_OBSERVE_TOKEN": strings.Repeat("o", 40), "STARTER_AUTH_MODE": "mixed"}
	read := func() error { _, e := readConfig(func(k string) string { return base[k] }); return e }
	if e := read(); e == nil || !strings.Contains(e.Error(), "STARTER_PROVIDER_SECRET_KEY") {
		t.Fatal("missing provider key must have a clear error")
	}
	base["STARTER_PROVIDER_SECRET_KEY"] = base64.StdEncoding.EncodeToString([]byte(strings.Repeat("p", identitystore.EncryptionKeyBytes)))
	if e := read(); e == nil || !strings.Contains(e.Error(), "STARTER_SESSION_KEY") {
		t.Fatal("missing session key must have a clear error")
	}
	base["STARTER_SESSION_KEY"] = base["STARTER_PROVIDER_SECRET_KEY"]
	if e := read(); e == nil || !strings.Contains(e.Error(), "must differ") {
		t.Fatal("equal keys accepted")
	}
	base["STARTER_SESSION_KEY"] = base64.StdEncoding.EncodeToString([]byte(strings.Repeat("s", identitystore.EncryptionKeyBytes)))
	if e := read(); e != nil {
		t.Fatal(e)
	}
}
