//go:build linux && amd64

package tunnel

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"
)

func TestNativeMaintenanceDeploymentAndSlotsRejectMixedOrForeignCurrent(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	current := "22222222-2222-4222-8222-222222222222"
	previous := "33333333-3333-4333-8333-333333333333"
	pinned := nativeUpgradeDeployment{Format: "starter-edge-deployment/v2", InstanceID: id, Version: 2, CurrentSlot: current, UID: 1001, GID: 1001, SecurityVersion: 1, ConfigSHA: strings.Repeat("a", 64), CAHash: strings.Repeat("b", 64), SecurityDigest: strings.Repeat("c", 64), CredentialName: "credential.json"}
	actual := pinned
	actual.Version = 4
	actual.PreviousSlot = previous
	raw, _ := json.Marshal(actual)
	if got, ok := nativeMaintenanceDeployment(raw, pinned, 4, previous); !ok || got != actual {
		t.Fatal("actual rollback baseline refused")
	}
	for _, change := range []func(*nativeUpgradeDeployment){func(d *nativeUpgradeDeployment) { d.CurrentSlot = previous }, func(d *nativeUpgradeDeployment) { d.PreviousSlot = "" }, func(d *nativeUpgradeDeployment) { d.Version++ }, func(d *nativeUpgradeDeployment) { d.UID++ }, func(d *nativeUpgradeDeployment) { d.GID++ }, func(d *nativeUpgradeDeployment) { d.SecurityVersion++ }, func(d *nativeUpgradeDeployment) { d.ConfigSHA = strings.Repeat("d", 64) }, func(d *nativeUpgradeDeployment) { d.CAHash = strings.Repeat("d", 64) }, func(d *nativeUpgradeDeployment) { d.CredentialName = "other.json" }, func(d *nativeUpgradeDeployment) { d.InstanceID = previous }} {
		bad := actual
		change(&bad)
		data, _ := json.Marshal(bad)
		if _, ok := nativeMaintenanceDeployment(data, pinned, 4, previous); ok {
			t.Fatal("changed current/safety set accepted")
		}
	}
	if _, ok := nativeMaintenanceDeployment(append(raw[:len(raw)-1], []byte(",\"secret\":\"private\"}")...), pinned, 4, previous); ok {
		t.Fatal("unknown record field accepted")
	}
	if n, ok := nativeMaintenanceSlotCount(current+"\n"+previous+"\n", current, previous); !ok || n != 2 {
		t.Fatal("exact two slots refused")
	}
	if n, ok := nativeMaintenanceSlotCount(current+"\n", current, ""); !ok || n != 1 {
		t.Fatal("exact single slot refused")
	}
	for _, names := range []string{current + "\n" + previous + "\nforeign\n", current + "\n" + current + "\n", current + "\nforeign\n", current + " ", strings.Repeat("x", 1025)} {
		if _, ok := nativeMaintenanceSlotCount(names, current, previous); ok {
			t.Fatal("unknown slot inventory accepted")
		}
	}
}
func TestNativeMaintenanceCurrentProjectionCannotHideAReconnectOrNewAdmission(t *testing.T) {
	baseline := nativeMaintenanceObservation{CurrentSlot: "22222222-2222-4222-8222-222222222222", MainPID: 404, NonceHash: strings.Repeat("d", 64), AgentVersion: 2, ApprovalVersion: 3, Generation: 1, AccessVerified: true, SecurityPreserved: true, CredentialPreserved: true}
	if !nativeMaintenanceRetainsCurrent(baseline, baseline) {
		t.Fatal("unchanged retained current refused")
	}
	for _, change := range []func(*nativeMaintenanceObservation){func(o *nativeMaintenanceObservation) { o.CurrentSlot = "33333333-3333-4333-8333-333333333333" }, func(o *nativeMaintenanceObservation) { o.MainPID++ }, func(o *nativeMaintenanceObservation) { o.NonceHash = strings.Repeat("a", 64) }, func(o *nativeMaintenanceObservation) { o.AgentVersion++ }, func(o *nativeMaintenanceObservation) { o.ApprovalVersion++ }, func(o *nativeMaintenanceObservation) { o.Generation++ }, func(o *nativeMaintenanceObservation) { o.AccessVerified = false }, func(o *nativeMaintenanceObservation) { o.SecurityPreserved = false }, func(o *nativeMaintenanceObservation) { o.CredentialPreserved = false }} {
		next := baseline
		change(&next)
		if nativeMaintenanceRetainsCurrent(baseline, next) {
			t.Fatal("maintenance changed current proof without failing")
		}
	}
}
func TestNativeMaintenanceDiscardCommandPinsVersionsObjectAndExplicitConsent(t *testing.T) {
	operation := "11111111-1111-4111-8111-111111111111"
	slot := "22222222-2222-4222-8222-222222222222"
	sha := strings.Repeat("b", 64)
	args, err := nativeDiscardPreviousArgs(4, 18, operation, slot, sha)
	want := []string{"-version", "4", "-journal-version", "18", "-operation", operation, "-slot", slot, "-binary-sha256", sha, "-approve-discard-previous"}
	if err != nil || !reflect.DeepEqual(args, want) {
		t.Fatal("unsafe discard construction", err)
	}
	for _, values := range []struct {
		version, journal int64
		op, slot, sha    string
	}{{0, 18, operation, slot, sha}, {4, 0, operation, slot, sha}, {4, 18, "../private", slot, sha}, {4, 18, operation, "../private", sha}, {4, 18, operation, slot, "private"}} {
		if _, err := nativeDiscardPreviousArgs(values.version, values.journal, values.op, values.slot, values.sha); err == nil {
			t.Fatal("unbound discard command accepted")
		}
	}
}
