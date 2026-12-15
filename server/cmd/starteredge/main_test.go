package main

import (
	"errors"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edgeservice"
)

func TestCommandOptionsDoNotEchoUntrustedArguments(t *testing.T) {
	for _, args := range [][]string{nil, {"unknown"}, {"run"}, {"register", "-config", "missing"}, {"run", "-secret=do-not-echo"}} {
		e := run(args)
		if e == nil || strings.Contains(e.Error(), "do-not-echo") {
			t.Fatal("invalid command accepted or echoed argument")
		}
	}
}

func TestUpgradeCommandsRejectCrossModeFlagsAndPreserveFailedOutputCause(t *testing.T) {
	for _, args := range [][]string{
		{"service-adopt-layout", "-instance", "../private-marker", "-operation", "bad"},
		{"service-upgrade-status", "-instance", "../private-marker"},
		{"service-upgrade-status", "-bundle-dir", "private-marker"},
		{"service-switch", "-config", "private-marker"},
		{"service-rollback", "-enrollment-file", "private-marker"},
		{"service-stage", "-instance", "11111111-1111-4111-8111-111111111111", "-operation", "../private-marker"},
		{"service-cancel-stage", "-catalog-digest", "private-marker"},
		{"service-stage-resume", "-config", "private-marker"},
		{"service-stage-resume", "-build-id", "private-marker"},
		{"service-upgrade-recover", "-bundle-dir", "private-marker"},
		{"service-discard-previous", "-catalog-digest", "private-marker"},
		{"service-discard-previous", "-instance", "../private-marker"},
	} {
		var out strings.Builder
		if err := serviceCommand(args, &out); err == nil || strings.Contains(err.Error(), "private-marker") || strings.Contains(out.String(), "private-marker") {
			t.Fatal("unsafe upgrade options accepted or leaked")
		}
	}
	// Missing stage fields fail the input gate before any platform/root access.
	err := serviceCommand([]string{"service-stage", "-instance", "11111111-1111-4111-8111-111111111111"}, failingServiceOutput{})
	if !errors.Is(err, edgeservice.ErrService) || !strings.Contains(err.Error(), "local service output unavailable") {
		t.Fatal("secondary output failure replaced original operation error")
	}
}

type failingServiceOutput struct{}

func (failingServiceOutput) Write([]byte) (int, error) { return 0, errors.New("private-marker") }

func TestServiceCommandRefusesUnknownOptionsWithoutEchoOrHostActions(t *testing.T) {
	for _, args := range [][]string{
		{"service-status", "-instance", "../do-not-echo"},
		{"service-install", "-instance", "../do-not-echo", "-approve-local-acl"},
		{"service-status", "-enrollment-file", "do-not-echo"},
		{"service-clean-preparation", "-instance", "../do-not-echo", "-slot", "invalid"},
		{"service-unknown", "-config", "do-not-echo"},
	} {
		var output strings.Builder
		err := serviceCommand(args, &output)
		if err == nil || strings.Contains(err.Error(), "do-not-echo") || strings.Contains(output.String(), "do-not-echo") {
			t.Fatal("service option accepted or reflected sensitive caller input")
		}
	}
}
