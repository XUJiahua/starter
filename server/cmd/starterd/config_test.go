package main

import (
	"encoding/base64"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
)

func TestPublicOriginSuppliesConsoleAndBoundedGatewayDefaults(t *testing.T) {
	base := map[string]string{"STARTER_PUBLIC_URL": "https://starter.example", "STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=verify-full", "STARTER_OBSERVE_TOKEN": strings.Repeat("o", 40)}
	for _, tc := range []struct {
		raw   string
		want  int
		valid bool
	}{
		{"", 0, true}, {"2000", 2000, true}, {"5000", 5000, true}, {"1999", 0, false}, {"5001", 0, false}, {"-1", 0, false}, {"2000.5", 0, false}, {"null", 0, false}, {" 2000", 0, false}, {"+2000", 0, false},
	} {
		base["STARTER_GATEWAY_ADMISSION_MS"] = tc.raw
		r, e := readConfig(func(k string) string { return base[k] })
		if (e == nil) != tc.valid || e == nil && (r.Server.Starter.Tunnel.ConsoleURL != base["STARTER_PUBLIC_URL"] || r.Server.Starter.Tunnel.GatewayAdmissionMilliseconds != tc.want) {
			t.Fatalf("gateway budget: %q, %v", tc.raw, e)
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

func TestPublicOriginMatchesBrowserHost(t *testing.T) {
	env := map[string]string{"STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=verify-full", "STARTER_OBSERVE_TOKEN": strings.Repeat("o", 40)}
	for raw, want := range map[string]string{
		"https://Console.example:443":   "https://console.example",
		"https://Console.example:8443":  "https://console.example:8443",
		"https://[0:0:0:0:0:0:0:1]:443": "https://[::1]",
		"https://console.example.":      "", "https://console.example?": "", "https://console.example#": "",
		"https://console.example:65536": "", "https://console.example:": "", "https://user@console.example": "",
	} {
		env["STARTER_PUBLIC_URL"] = raw
		got, err := readConfig(func(k string) string { return env[k] })
		if (err == nil) != (want != "") || err == nil && (got.PublicURL != want || got.Server.Starter.Tunnel.ConsoleURL != want) {
			t.Errorf("invalid canonical origin for %q: %q, %v", raw, got.PublicURL, err)
		}
	}
}

func TestRuntimeRoleIsExplicitAndSplitIsPostgresOnly(t *testing.T) {
	base := map[string]string{"STARTER_PUBLIC_URL": "https://console.example", "STARTER_DATABASE_DSN": "postgres://app:private@db.example/starter?sslmode=verify-full", "STARTER_OBSERVE_TOKEN": strings.Repeat("o", 40)}
	for _, role := range []string{"bad", "Gateway", "core ", "", "combined", "core", "gateway"} {
		base["STARTER_RUNTIME_ROLE"] = role
		cfg, e := readConfig(func(k string) string { return base[k] })
		valid := role == "" || role == "combined" || role == "core" || role == "gateway"
		if valid != (e == nil) {
			t.Fatalf("wrong role validation for %q: %v", role, e)
		}
		if !valid {
			continue
		}
		if cfg.Server.Starter.WebUI != (role != "gateway") {
			t.Fatalf("wrong UI ownership for %q", role)
		}
		if role == "core" || role == "gateway" {
			base["STARTER_SHARED_ENTRY_DIGESTS"] = `{"app.example":"` + strings.Repeat("a", 64) + `"}`
			if _, e := readConfig(func(k string) string { return base[k] }); e == nil {
				t.Fatalf("%s accepted process-local shared sessions", role)
			}
			delete(base, "STARTER_SHARED_ENTRY_DIGESTS")
			if _, e := readConfig(func(k string) string {
				switch k {
				case "STARTER_DATABASE_DRIVER":
					return "sqlite"
				case "STARTER_DATABASE_DSN":
					return "/var/lib/starter/data.sqlite"
				}
				return base[k]
			}); e == nil {
				t.Fatalf("%s accepted SQLite", role)
			}
		}
	}
}
