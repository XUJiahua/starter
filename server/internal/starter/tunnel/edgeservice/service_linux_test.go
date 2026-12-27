//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"context"
	"debug/elf"
	"encoding/binary"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestServiceRequiresNativeInitBeforeHostChanges(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "init")
	if !nativeInit("/proc/self/exe") || nativeInit(file) {
		t.Fatal("expected a readable native executable")
	}
	data, err := os.ReadFile("/proc/self/exe")
	if err != nil {
		t.Fatal(err)
	}
	other := elf.EM_X86_64
	if runtime.GOARCH == "amd64" {
		other = elf.EM_AARCH64
	}
	binary.LittleEndian.PutUint16(data[18:], uint16(other))
	if err := os.WriteFile(file, data, 0600); err != nil {
		t.Fatal(err)
	}
	if nativeInit(file) {
		t.Fatal("foreign init accepted")
	}
}

func TestPreparationCleanupValidatesAllEntriesBeforeRemovingAnything(t *testing.T) {
	dir := t.TempDir()
	marker, _ := json.Marshal(preparationRecord{"starter-edge-preparation/v1", testInstance, testSlot})
	for _, file := range []string{"preparation.json", "edge.json"} {
		data := []byte("nonsecret")
		if file == "preparation.json" {
			data = marker
		}
		if err := os.WriteFile(filepath.Join(dir, file), data, 0600); err != nil {
			t.Fatal(err)
		}
	}
	files, err := preparationFiles(dir, testInstance, testSlot, os.Getuid())
	if err != nil || len(files) != 2 || files[len(files)-1] != "preparation.json" {
		t.Fatal("valid owned partial preparation not recoverable")
	}
	if _, err = preparationFiles(dir, testInstance, testInstance, os.Getuid()); err == nil {
		t.Fatal("wrong slot marker accepted")
	}
	unknown := filepath.Join(dir, "foreign-state")
	if err = os.WriteFile(unknown, []byte("retain"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = preparationFiles(dir, testInstance, testSlot, os.Getuid()); err == nil {
		t.Fatal("unknown entry accepted for cleanup")
	}
	if b, e := os.ReadFile(filepath.Join(dir, "edge.json")); e != nil || string(b) != "nonsecret" {
		t.Fatal("inspection mutated files")
	}
	if err = os.Remove(unknown); err != nil {
		t.Fatal(err)
	}
	if err = os.Symlink(filepath.Join(dir, "edge.json"), filepath.Join(dir, "starteredge")); err != nil {
		t.Fatal(err)
	}
	if _, err = preparationFiles(dir, testInstance, testSlot, os.Getuid()); err == nil {
		t.Fatal("symlink cleanup accepted")
	}
}

func TestLocalServiceInvalidInputsNeverTouchHost(t *testing.T) {
	ctx := context.Background()
	for _, f := range []func() (Result, error){
		func() (Result, error) { return Install(ctx, InstallInput{InstanceID: "../secret"}) },
		func() (Result, error) { return Action(ctx, "../secret", "start", 1) },
		func() (Result, error) { return Enroll(ctx, "../secret", "private-secret", nil) },
		func() (Result, error) { return CleanPreparation(ctx, "../secret", testSlot) },
	} {
		r, err := f()
		if err == nil || r.InstanceID != "" || r.RequestID == "" {
			t.Fatal("unsafe input reached platform operation or echoed reference")
		}
	}
	if os.Geteuid() != 0 {
		r, err := Inspect(ctx, testInstance)
		if err != ErrUnsupported || r.Code != "unsupported_platform" {
			t.Fatal("non-root inspection touched systemd")
		}
	}
}

func TestCredentialValidationAndNewPrivatePathNames(t *testing.T) {
	for _, name := range []string{"credential.json", "credential-recovery-2.json"} {
		if !validCredentialName(name) {
			t.Fatal("valid private recovery path rejected")
		}
	}
	for _, name := range []string{"../credential.json", "credential-.json", "credential-a/b.json", "credential-x;rm.json", "token"} {
		if validCredentialName(name) {
			t.Fatal("unsafe recovery path accepted")
		}
	}
	good := []byte(`{"format":"starter-edge-credential/v1","controlOrigin":"https://control.invalid","agentId":"11111111-1111-4111-8111-111111111111","generation":1,"secret":"AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"}`)
	if !credentialFor(good, testInstance, "https://control.invalid") || credentialFor(good, testSlot, "https://control.invalid") || credentialFor(good, testInstance, "https://other.invalid") {
		t.Fatal("credential identity validation mismatch")
	}
}

func TestRootHelperSubprocessEnvironmentCannotSelectBusOrProxy(t *testing.T) {
	t.Setenv("SYSTEMD_BUS_ADDRESS", "untrusted-fixture-bus")
	t.Setenv("HTTPS_PROXY", "untrusted-fixture-proxy")
	cmd := localCommand(context.Background(), "/usr/bin/systemctl", "show", unitName(testInstance))
	if len(cmd.Env) != 2 || cmd.Env[0] != "PATH=/usr/sbin:/usr/bin:/sbin:/bin" || cmd.Env[1] != "LC_ALL=C" || cmd.Path != "/usr/bin/systemctl" {
		t.Fatal("helper inherited caller-selected execution environment")
	}
	// This test inspects only construction; it never runs a host service command.
}
