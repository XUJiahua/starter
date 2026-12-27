//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestInstallPreparationOrdinaryFileRejectionsAndExactSuccess(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "private-input")
	content := []byte("private-body-not-for-diagnostics")
	reset := func(mode os.FileMode) {
		t.Helper()
		if os.WriteFile(file, content, 0600) != nil || os.Chmod(file, mode) != nil {
			t.Fatal("owned file preparation failed")
		}
	}
	check := func(path string, limit, owner int, private bool, reason string) {
		t.Helper()
		_, got, err := readRegularDetailed(path, limit, owner, private)
		_, original := readRegular(path, limit, owner, private)
		if got != reason || err != ErrService || original != err {
			t.Fatalf("finite read classification missing: want=%s got=%s", reason, got)
		}
	}
	check(filepath.Join(dir, "missing"), 100, -1, false, "open_failed")
	reset(0600)
	link := filepath.Join(dir, "link")
	if os.Symlink(file, link) != nil {
		t.Fatal("owned symlink fixture failed")
	}
	check(link, 100, -1, false, "open_failed")
	check(dir, 100, -1, false, "type_rejected")
	check(file, len(content)-1, -1, false, "size_rejected")
	if os.WriteFile(file, nil, 0600) != nil {
		t.Fatal("owned empty fixture failed")
	}
	check(file, 100, -1, false, "size_rejected")
	reset(0660)
	check(file, 100, -1, false, "writable_mode_rejected")
	reset(0600)
	check(file, 100, os.Getuid()+1, true, "owner_mismatch")
	reset(0640)
	check(file, 100, os.Getuid(), true, "private_mode_rejected")
	reset(0600)
	data, reason, err := readRegularDetailed(file, len(content), os.Getuid(), true)
	if err != nil || reason != "" || !bytes.Equal(data, content) {
		t.Fatal("exact boundary successful read changed")
	}
	if got, e := os.ReadFile(file); e != nil || !bytes.Equal(got, content) {
		t.Fatal("read classification modified the source")
	}
}

func TestInstallPreparationInvalidDirectoryComponentCannotMutate(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "retain")
	if os.WriteFile(marker, []byte("owned"), 0600) != nil {
		t.Fatal("owned guard fixture failed")
	}
	// The first empty component is rejected before any filesystem operation.
	path := "//" + strings.TrimPrefix(dir, "/")
	reason, err := directoryDetailed(path, 0755, 0, 0, true)
	if reason != "path_component_rejected" || err != ErrService || directory(path, 0755, 0, 0, true) != err {
		t.Fatal("invalid directory component crossed the fixed root boundary")
	}
	if b, e := os.ReadFile(marker); e != nil || string(b) != "owned" {
		t.Fatal("directory refusal changed owned data")
	}
}

func TestInstallPreparationDirectoryMetadataKeepsOwnerAndModeBoundary(t *testing.T) {
	dir := t.TempDir()
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("owned directory mode preparation failed")
	}
	check := func(path string, leaf bool, mode os.FileMode, uid int, want string) {
		t.Helper()
		st, err := os.Lstat(path)
		if err != nil || directoryMetadataReason(st, leaf, mode, uid) != want {
			t.Fatal("finite directory metadata refusal changed")
		}
	}
	check(dir, true, 0700, os.Getuid(), "")
	check(dir, true, 0700, os.Getuid()+1, "owner_mismatch")
	check(dir, true, 0750, os.Getuid(), "mode_mismatch")
	if os.Chmod(dir, 0770) != nil {
		t.Fatal("owned mode fixture failed")
	}
	check(dir, true, 0700, os.Getuid(), "writable_mode_rejected")
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("owned mode restore failed")
	}
	file := filepath.Join(dir, "file")
	if os.WriteFile(file, []byte("retain"), 0600) != nil {
		t.Fatal("owned type fixture failed")
	}
	check(file, true, 0700, os.Getuid(), "type_rejected")
	link := filepath.Join(dir, "link")
	if os.Symlink(dir, link) != nil {
		t.Fatal("owned directory symlink fixture failed")
	}
	check(link, true, 0700, os.Getuid(), "type_rejected")
}

func TestInstallPreparationFailurePreservesErrorAndOnlyFiniteSafeAdvice(t *testing.T) {
	original := Result{Format: "starter-edge-service/v1", InstanceID: testInstance, SlotID: testSlot, Version: 9, RequestID: testSlot}
	marker := errors.New("private-error /private/path?token=must-not-appear")
	for _, code := range []string{"config_open_failed", "config_parse_rejected", "ca_pem_rejected", "self_snapshot_rejected", "base_directory_mkdir_failed", "base_directory_chown_failed", "base_directory_chmod_failed", "base_record_rejected", "unit_version_conflict", "account_create_failed", "group_identity_mismatch", "account_root_uid_rejected", "state_directory_owner_mismatch", "credential_private_mode_rejected", "credential_identity_rejected"} {
		out, err := preparationFailure(original, code, marker)
		if err != marker || out.Code != code || out.Stage != "preparation" || out.NextAction == "" || out.NextAction != InstallPreparationAction(code) || out.Format != original.Format || out.InstanceID != original.InstanceID || out.SlotID != original.SlotID || out.Version != original.Version || out.RequestID != original.RequestID {
			t.Fatal("preparation classification changed error or protected result fields")
		}
		encoded, _ := json.Marshal(out)
		if bytes.Contains(encoded, []byte("private-error")) || bytes.Contains(encoded, []byte("/private/path")) || bytes.Contains(encoded, []byte("token")) {
			t.Fatal("classification leaked input or raw error")
		}
	}
	for _, code := range []string{"", "preparation_failed", "config_unknown", "config_open_failed/private-secret", "self_open_failed\nsecret", "state_directory_owner_mismatch?token=secret"} {
		out, err := preparationFailure(original, code, marker)
		if InstallPreparationAction(code) != "" || out.Code != "preparation_failed" || out.NextAction != "inspect_local_service" || err != marker {
			t.Fatal("unknown/generic became a located failure or replaced the error")
		}
	}
}
