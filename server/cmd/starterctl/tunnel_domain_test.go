package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
)

func TestTunnelDomainCLIDraftCannotGrantAccess(t *testing.T) {
	root := t.TempDir()
	t.Setenv("STARTER_DATABASE_DSN", filepath.Join(root, "offline.sqlite"))
	t.Setenv("STARTER_PUBLIC_URL", "https://console.example.com")
	oldArgs, oldOut := os.Args, os.Stdout
	t.Cleanup(func() { os.Args, os.Stdout = oldArgs, oldOut })
	receipt, err := os.CreateTemp(root, "receipt")
	if err != nil {
		t.Fatal(err)
	}
	defer receipt.Close()
	os.Stdout = receipt
	invoke := func(command string, flags ...string) error {
		os.Args = append([]string{"starterctl", command, "-driver", "sqlite"}, flags...)
		return run()
	}
	if err = invoke("install"); err != nil {
		t.Fatal(err)
	}
	for _, flags := range [][]string{nil, {"-suffix", "*.example.net"}, {"-suffix", "apps.example.com"}, {"-suffix", "apps.example.net", "-ack-stopped"}, {"-suffix", "apps.example.net", "extra"}} {
		if invoke("tunnel-domain", flags...) == nil {
			t.Fatalf("invalid flags accepted: %v", flags)
		}
	}
	for range 2 {
		if err = invoke("tunnel-domain", "-suffix", "Apps.Example.net"); err != nil {
			t.Fatal(err)
		}
	}
	args := []string{"-module", "tunnel", "-reason", "operator smoke test"}
	if invoke("module-enable", args...) == nil {
		t.Fatal("offline draft activated public access")
	}
	if err = invoke("module-disable", args...); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(receipt.Name())
	if err != nil {
		t.Fatal(err)
	}
	lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
	if len(lines) != 3 {
		t.Fatalf("expected three JSON receipts, got %d", len(lines))
	}
	for _, line := range lines {
		var state identityadmin.ModuleState
		if json.Unmarshal(line, &state) != nil || state.ID != "tunnel" || state.Version != 1 || state.DomainSuffix != "apps.example.net" || state.Enabled || state.CheckedAt != nil || state.DomainCheck != "" {
			t.Fatal("unexpected ingress draft receipt")
		}
	}
}
