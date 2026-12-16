//go:build linux && amd64

package tunnel

import (
	"context"
	"encoding/json"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
)

func TestNativeUpgradeSlotProofRejectsForeignAndHistoricalOperationMismatch(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	slot := "22222222-2222-4222-8222-222222222222"
	op := "33333333-3333-4333-8333-333333333333"
	descriptor := agentartifact.Descriptor{SHA256: strings.Repeat("a", 64)}
	want := nativeUpgradeExpectedSlot{Descriptor: descriptor, Operation: op}
	s := nativeUpgradeSlot{Format: "starter-edge-slot/v2", InstanceID: id, SlotID: slot, OperationID: op, Descriptor: descriptor}
	m := nativeUpgradeMarker{"starter-edge-preparation/v2", id, slot, op}
	if !nativeUpgradeSlotBound(s, m, id, slot, want) {
		t.Fatal("known original slot creation operation rejected")
	}
	for _, change := range []func(*nativeUpgradeSlot, *nativeUpgradeMarker, *nativeUpgradeExpectedSlot){func(s *nativeUpgradeSlot, m *nativeUpgradeMarker, w *nativeUpgradeExpectedSlot) {
		s.Descriptor.SHA256 = strings.Repeat("b", 64)
	}, func(s *nativeUpgradeSlot, m *nativeUpgradeMarker, w *nativeUpgradeExpectedSlot) { m.OperationID = id }, func(s *nativeUpgradeSlot, m *nativeUpgradeMarker, w *nativeUpgradeExpectedSlot) { s.InstanceID = slot }, func(s *nativeUpgradeSlot, m *nativeUpgradeMarker, w *nativeUpgradeExpectedSlot) { w.Legacy = true }, func(s *nativeUpgradeSlot, m *nativeUpgradeMarker, w *nativeUpgradeExpectedSlot) { w.Operation = id }} {
		a, b, c := s, m, want
		change(&a, &b, &c)
		if nativeUpgradeSlotBound(a, b, id, slot, c) {
			t.Fatal("foreign/changed slot accepted for cleanup")
		}
	}
	// A rollback's latest operation does not rewrite the original slot marker.
	if nativeUpgradeSlotBound(s, m, id, slot, nativeUpgradeExpectedSlot{Descriptor: descriptor, Operation: id}) {
		t.Fatal("new rollback operation replaced historical provenance")
	}
}
func TestNativeUpgradeOwnedIOPreservesUnknownSymlinkAndIdentityChange(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "slot.json")
	raw := []byte("owned-proof")
	if os.WriteFile(path, raw, 0600) != nil {
		t.Fatal("owned file preparation failed")
	}
	info, e := os.Lstat(path)
	if e != nil {
		t.Fatal(e)
	}
	before := nativeUpgradeFile{path, nativeCleanupFromInfo(info), nativeUpgradeFileDigest(raw)}
	if !nativeUpgradeFileSame(before, before) {
		t.Fatal("own stable proof rejected")
	}
	if os.WriteFile(path, []byte("changed-proof"), 0600) != nil {
		t.Fatal("owned replacement failed")
	}
	after, e := os.Lstat(path)
	if e != nil {
		t.Fatal(e)
	}
	if nativeUpgradeFileSame(before, nativeUpgradeFile{path, nativeCleanupFromInfo(after), nativeUpgradeFileDigest([]byte("changed-proof"))}) {
		t.Fatal("changed bytes accepted")
	}
	if os.Remove(path) != nil || os.Symlink("foreign", path) != nil {
		t.Fatal("owned symlink setup failed")
	}
	after, e = os.Lstat(path)
	if e != nil {
		t.Fatal(e)
	}
	if nativeUpgradeFileSame(before, nativeUpgradeFile{path, nativeCleanupFromInfo(after), before.SHA}) {
		t.Fatal("symlink accepted")
	}
	for _, mutate := range []func(*nativeUpgradeFile){func(f *nativeUpgradeFile) { f.Object.GID++ }, func(f *nativeUpgradeFile) { f.Object.UID++ }, func(f *nativeUpgradeFile) { f.Object.Inode++ }, func(f *nativeUpgradeFile) { f.Object.Device++ }, func(f *nativeUpgradeFile) { f.Object.Links = 2 }, func(f *nativeUpgradeFile) { f.Object.Presence = "unknown" }, func(f *nativeUpgradeFile) { f.Path += "/foreign" }} {
		next := before
		mutate(&next)
		if nativeUpgradeFileSame(before, next) {
			t.Fatal("unknown or changed identity accepted")
		}
	}
	// Shared hosts cannot enter any privileged fixture reader, even for a
	// plausible UUID. This does not simulate a root syscall.
	if nativeExclusiveVM() {
		t.Skip("owned no-host guard check is for non-native test process")
	}
	if _, e := nativeUpgradeRead(context.Background(), "11111111-1111-4111-8111-111111111111", "deployment", ""); e == nil {
		t.Fatal("shared host entered root fixture read")
	}
}
func TestNativeUpgradeJournalTerminalProofDoesNotGuessPartialOrForeignState(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	op := "22222222-2222-4222-8222-222222222222"
	keys := strings.Fields("format instanceId operationId version expectedDeploymentVersion targetDeploymentVersion operation candidateOrigin currentSlot candidateSlot currentSHA256 candidateSHA256 currentUnitSHA256 candidateUnitSHA256 securityVersion configSHA256 legacyConfigSHA256 caSHA256 securityDigest catalogRevision catalogDigest oldPID oldProcessSHA256 serviceUID serviceGID cleanupDirectory cleanupFiles phase")
	values := map[string]any{}
	for _, k := range keys {
		values[k] = nil
	}
	values["format"] = "starter-edge-upgrade-journal/v1"
	values["instanceId"] = id
	values["operationId"] = op
	values["version"] = int64(9)
	for _, phase := range []string{"adopted", "candidate-started", "cancelled"} {
		values["phase"] = phase
		raw, _ := json.Marshal(values)
		if !nativeUpgradeJournalBound(raw, id, op, 9) {
			t.Fatal("terminal current operation refused")
		}
	}
	for _, phase := range []string{"adopt-planned", "legacy-cleaning", "cancelling", "published", "unknown"} {
		values["phase"] = phase
		raw, _ := json.Marshal(values)
		if nativeUpgradeJournalBound(raw, id, op, 9) {
			t.Fatal("partial state gained raw unlink authority")
		}
	}
	values["phase"] = "candidate-started"
	raw, _ := json.Marshal(values)
	if nativeUpgradeJournalBound(raw, id, id, 9) || nativeUpgradeJournalBound(raw, id, op, 8) {
		t.Fatal("foreign or stale journal accepted")
	}
	values["secret"] = "private"
	raw, _ = json.Marshal(values)
	if nativeUpgradeJournalBound(raw, id, op, 9) {
		t.Fatal("unknown JSON accepted")
	}
}

func nativeUpgradeTreeSample(id string) nativeUpgradeTree {
	slot := "22222222-2222-4222-8222-222222222222"
	base := "/opt/starteredge/" + id
	security := "/etc/starteredge/" + id
	object := func(mode, gid uint32) nativeCleanupObject {
		return nativeCleanupObject{Presence: "present", Mode: mode, UID: 0, GID: gid, Device: 10, Inode: 42, Links: 1, Size: 1}
	}
	tree := nativeUpgradeTree{Dirs: []nativeUpgradeDir{{base + "/" + slot, object(0040750, 77), "preparation.json\nslot.json\nstarteredge\n"}, {security + "/journal", object(0040700, 0), "upgrade.json\n"}, {security, object(0040750, 77), "control-ca.pem\ndeployment.json\nedge.json\njournal\n"}, {"/etc/starteredge", object(0040755, 0), id + "\n"}, {base, object(0040755, 0), slot + "\n"}}}
	for _, f := range []struct {
		path      string
		mode, gid uint32
	}{{base + "/" + slot + "/starteredge", 0100755, 77}, {base + "/" + slot + "/slot.json", 0100600, 0}, {base + "/" + slot + "/preparation.json", 0100600, 0}, {security + "/edge.json", 0100640, 77}, {security + "/control-ca.pem", 0100640, 77}, {security + "/deployment.json", 0100600, 0}, {security + "/journal/upgrade.json", 0100600, 0}} {
		tree.Files = append(tree.Files, nativeUpgradeFile{f.path, object(f.mode, f.gid), strings.Repeat("a", 64)})
	}
	return tree
}
func TestNativeUpgradeExactClosedTreeRejectsForeignPartialAndPathRedirection(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	tree := nativeUpgradeTreeSample(id)
	if !nativeUpgradeTreeBound(id, tree) {
		t.Fatal("complete exact owned layout refused")
	}
	for _, change := range []func(*nativeUpgradeTree){func(t *nativeUpgradeTree) { t.Files[0].Path = "/foreign/starteredge" }, func(t *nativeUpgradeTree) { t.Files[0].Object.UID = 10 }, func(t *nativeUpgradeTree) { t.Files[0].Object.GID++ }, func(t *nativeUpgradeTree) { t.Files[0].Object.Mode = 0120777 }, func(t *nativeUpgradeTree) { t.Files[0].Object.Links = 2 }, func(t *nativeUpgradeTree) { t.Files[0].SHA = "private-invalid" }, func(t *nativeUpgradeTree) { t.Dirs[0].Names += "foreign\n" }, func(t *nativeUpgradeTree) { t.Dirs[0].Object.Presence = "unknown" }, func(t *nativeUpgradeTree) { t.Dirs[0].Path += "/../foreign" }, func(t *nativeUpgradeTree) { t.Files = t.Files[:len(t.Files)-1] }, func(t *nativeUpgradeTree) { t.Files = append(t.Files, t.Files[0]) }, func(t *nativeUpgradeTree) { t.Dirs[0], t.Dirs[4] = t.Dirs[4], t.Dirs[0] }} {
		next := nativeUpgradeTreeSample(id)
		change(&next)
		if nativeUpgradeTreeBound(id, next) {
			t.Fatal("foreign partial or redirected tree gained deletion authority")
		}
	}
}

func TestNativeUpgradeJournalOptionalPreparationIsStrictAndNeverCleanupIntent(t *testing.T) {
	id := "11111111-1111-4111-8111-111111111111"
	op := "22222222-2222-4222-8222-222222222222"
	keys := strings.Fields("format instanceId operationId version expectedDeploymentVersion targetDeploymentVersion operation candidateOrigin currentSlot candidateSlot currentSHA256 candidateSHA256 currentUnitSHA256 candidateUnitSHA256 securityVersion configSHA256 legacyConfigSHA256 caSHA256 securityDigest catalogRevision catalogDigest oldPID oldProcessSHA256 serviceUID serviceGID cleanupDirectory cleanupFiles phase")
	fields := map[string]any{}
	for _, key := range keys {
		fields[key] = nil
	}
	fields["format"] = "starter-edge-upgrade-journal/v1"
	fields["instanceId"] = id
	fields["operationId"] = op
	fields["version"] = int64(3)
	fields["phase"] = "discarded"
	publication := map[string]any{"unitDirectory": map[string]any{"device": uint64(1), "inode": uint64(2), "uid": uint32(0), "gid": uint32(0), "mode": uint32(0755)}, "deploymentDirectory": map[string]any{"device": uint64(1), "inode": uint64(3), "uid": uint32(0), "gid": uint32(1001), "mode": uint32(0750)}, "beforeDeploymentSHA256": strings.Repeat("a", 64), "afterDeploymentSHA256": strings.Repeat("b", 64)}
	fields["publicationPreparation"] = publication
	raw, _ := json.Marshal(fields)
	if !nativeUpgradeJournalBound(raw, id, op, 3) {
		t.Fatal("exact maintenance tombstone cannot be inventoried")
	}

	descriptor := agentartifact.Descriptor{Format: "starter-edge-artifact/v1", Filename: "starteredge", GoVersion: runtime.Version(), Size: 1, SHA256: strings.Repeat("c", 64), Info: agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: id, GOOS: "linux", GOARCH: "amd64", Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}}
	fields["phase"] = "candidate-started"
	fields["candidateSHA256"] = descriptor.SHA256
	fields["stagePreparation"] = map[string]any{"descriptor": descriptor, "slotRecordSHA256": strings.Repeat("d", 64), "markerSHA256": strings.Repeat("e", 64)}
	stageRaw, _ := json.Marshal(fields)
	if !nativeUpgradeJournalBound(stageRaw, id, op, 3) {
		t.Fatal("real optional producer shape rejected")
	}
	fields["candidateSHA256"] = strings.Repeat("f", 64)
	mismatch, _ := json.Marshal(fields)
	if nativeUpgradeJournalBound(mismatch, id, op, 3) {
		t.Fatal("changed sealed candidate accepted")
	}
	delete(fields, "stagePreparation")
	fields["phase"] = "discarded"
	fields["candidateSHA256"] = nil
	for _, kind := range []string{"null", "unknown key", "wrong type", "unsafe owner", "nonterminal", "next cleanup"} {
		copy := map[string]any{}
		json.Unmarshal(raw, &copy)
		switch kind {
		case "null":
			copy["publicationPreparation"] = nil
		case "unknown key":
			copy["publicationPreparation"].(map[string]any)["sourcePath"] = "private-never-export"
		case "wrong type":
			copy["publicationPreparation"].(map[string]any)["afterDeploymentSHA256"] = 3
		case "unsafe owner":
			copy["publicationPreparation"].(map[string]any)["unitDirectory"].(map[string]any)["uid"] = 1
		case "nonterminal":
			copy["phase"] = "discard-cleaning"
		case "next cleanup":
			copy["nextCleanup"] = map[string]any{}
		}
		bad, _ := json.Marshal(copy)
		if nativeUpgradeJournalBound(bad, id, op, 3) {
			t.Fatal("unverified preparation gained native cleanup authority", kind)
		}
	}
}
