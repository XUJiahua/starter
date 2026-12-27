//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestPreviousDiscardValuesPreserveCurrentSafetyAndNeedExactUnusedProcessProof(t *testing.T) {
	before, j, previous, current := switchPinFixture("rollback")
	j.Phase = "candidate-started"
	d := before
	d.Version = j.TargetDeploymentVersion
	d.CurrentSlot = j.CandidateSlot
	d.PreviousSlot = j.CurrentSlot
	processes := parseOwnedUIDProcesses(d.UID, []byte("81\n"), 0)
	next, err := previousDiscardDeployment(d, j, current, previous, 81, processes)
	expected := d
	expected.Version++
	expected.PreviousSlot = ""
	if err != nil || next != expected {
		t.Fatal("A->B->A detach changed current/security/credential or version incorrectly", err)
	}
	// This is only the metadata builder; journal tombstone transition and native
	// unlink remain unwired until the early interface is reviewed.
	for _, kind := range []string{"unknown processes", "other PID", "stale record", "wrong previous", "wrong current SHA", "mixed journal", "no previous", "wrong UID"} {
		a, b, c, op, pids := d, current, previous, j, processes
		switch kind {
		case "unknown processes":
			pids.known = false
		case "other PID":
			pids = parseOwnedUIDProcesses(d.UID, []byte("81\n82\n"), 0)
		case "stale record":
			a.Version--
		case "wrong previous":
			c.SlotID = candidateSlot
		case "wrong current SHA":
			b.Descriptor.SHA256 = strings.Repeat("f", 64)
		case "mixed journal":
			op.Phase = "published"
		case "no previous":
			a.PreviousSlot = ""
		case "wrong UID":
			pids.uid++
		}
		if _, e := previousDiscardDeployment(a, op, b, c, 81, pids); e == nil {
			t.Fatal("unknown or foreign discard accepted", kind)
		}
	}
	// Cancelled rollback keeps its previous and historical creation operation.
	d, op, current, previous := switchPinFixture("rollback")
	op.Phase = "cancelled"
	if _, e := previousDiscardDeployment(d, op, current, previous, 0, parseOwnedUIDProcesses(d.UID, nil, 1)); e != nil {
		t.Fatal("known inactive cancelled rollback cannot detach previous", e)
	}
}
func TestOwnedUIDProcessProjectionRejectsUnknownAndExtraProcesses(t *testing.T) {
	if !parseOwnedUIDProcesses(1001, []byte("42\n"), 0).onlyCurrent(1001, 42) || !parseOwnedUIDProcesses(1001, nil, 1).onlyCurrent(1001, 0) {
		t.Fatal("canonical active/inactive projection rejected")
	}
	for _, value := range []struct {
		raw       string
		exit, pid int
	}{{"", 0, 0}, {" \n", 1, 0}, {"42\n", 1, 42}, {"042\n", 0, 42}, {"42\n42\n", 0, 42}, {"42\n43\n", 0, 42}, {"2147483648\n", 0, 42}, {"42", 0, 42}, {"private stderr", 2, 0}} {
		if parseOwnedUIDProcesses(1001, []byte(value.raw), value.exit).onlyCurrent(1001, value.pid) {
			t.Fatal("unknown/extra UID process output accepted")
		}
	}
	if parseOwnedUIDProcesses(0, nil, 1).onlyCurrent(0, 0) {
		t.Fatal("root UID query accepted")
	}
}
func ownedPreparation(t *testing.T) (*os.Root, upgradeDirectoryProof, []upgradeFileProof, map[string][]byte) {
	t.Helper()
	dir := t.TempDir()
	root, e := os.OpenRoot(dir)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { root.Close() })
	st, e := root.Stat(".")
	if e != nil {
		t.Fatal(e)
	}
	id, ok := journalIdentity(st)
	if !ok {
		t.Fatal("owned directory identity unavailable")
	}
	directory := upgradeDirectoryProof{id.device, id.inode, id.uid, id.gid, uint32(st.Mode().Perm())}
	bodies := map[string][]byte{"starteredge": []byte("trusted sample bytes, not ELF"), "slot.json": []byte("expected slot metadata bytes"), "preparation.json": []byte("expected operation marker bytes")}
	var expected []upgradeFileProof
	for _, name := range []string{"starteredge", "slot.json", "preparation.json"} {
		mode := uint32(0600)
		if name == "starteredge" {
			mode = 0755
		}
		expected = append(expected, upgradeFileProof{Name: name, SHA256: sum(bodies[name]), Size: int64(len(bodies[name])), Mode: mode, UID: id.uid, GID: id.gid})
	}
	return root, directory, expected, bodies
}
func writeOwnedPreparation(t *testing.T, root *os.Root, p upgradeFileProof, raw []byte) {
	t.Helper()
	if e := os.WriteFile(filepath.Join(root.Name(), p.Name), raw, os.FileMode(p.Mode)); e != nil {
		t.Fatal(e)
	}
	if e := os.Chmod(filepath.Join(root.Name(), p.Name), os.FileMode(p.Mode)); e != nil {
		t.Fatal(e)
	}
}
func TestUpgradePreparationActualOwnedPrefixAndImmutableProof(t *testing.T) {
	root, directory, expected, bodies := ownedPreparation(t)
	for i, name := range []string{"", "preparation.json", "starteredge", "slot.json"} {
		if name != "" {
			for _, p := range expected {
				if p.Name == name {
					writeOwnedPreparation(t, root, p, bodies[name])
				}
			}
		}
		proofs, complete, e := captureUpgradePreparation(root, directory, expected)
		if e != nil || len(proofs) != i || complete != (i == 3) {
			t.Fatal("known complete-file prefix rejected", i, e)
		}
		if len(proofs) > 0 && proofs[len(proofs)-1].Name != "preparation.json" {
			t.Fatal("marker-last cleanup order lost")
		}
	}
	proofs, _, e := captureUpgradePreparation(root, directory, expected)
	if e != nil {
		t.Fatal(e)
	}
	replacement := proofs[0]
	replacement.Inode++
	pinned := append([]upgradeFileProof(nil), expected...)
	pinned[0] = replacement
	if _, _, e = captureUpgradePreparation(root, directory, pinned); e == nil {
		t.Fatal("recorded file identity was silently adopted")
	}
	if e = removeRemainingUpgradeFiles(root, directory, proofs); e != nil {
		t.Fatal("original exact cleanup primitive rejected own full proof", e)
	}
	if _, e = os.Lstat(root.Name()); !os.IsNotExist(e) {
		t.Fatal("owned directory was not precisely removed")
	}
}
func TestUpgradePreparationRejectsPartialBytesForeignAndMissingMarker(t *testing.T) {
	for _, kind := range []string{"partial bytes", "foreign extra", "missing marker", "wrong expected owner", "symlink", "non-prefix"} {
		root, directory, expected, bodies := ownedPreparation(t)
		writeOwnedPreparation(t, root, expected[2], bodies["preparation.json"])
		switch kind {
		case "partial bytes":
			writeOwnedPreparation(t, root, expected[0], []byte("partial"))
		case "foreign extra":
			if e := os.WriteFile(filepath.Join(root.Name(), "foreign"), []byte("keep"), 0600); e != nil {
				t.Fatal(e)
			}
		case "missing marker":
			root.Remove("preparation.json")
			writeOwnedPreparation(t, root, expected[0], bodies["starteredge"])
		case "wrong expected owner":
			expected[2].GID++
		case "symlink":
			root.Remove("preparation.json")
			if e := os.Symlink("foreign", filepath.Join(root.Name(), "preparation.json")); e != nil {
				t.Fatal(e)
			}
		case "non-prefix":
			writeOwnedPreparation(t, root, expected[1], bodies["slot.json"])
		}
		before, _ := os.ReadDir(root.Name())
		if _, _, e := captureUpgradePreparation(root, directory, expected); e == nil {
			t.Fatal("unknown prefix accepted", kind)
		}
		after, _ := os.ReadDir(root.Name())
		if !reflect.DeepEqual(before, after) {
			t.Fatal("inspection changed unknown contents")
		}
	}
}
func TestCompleteUpgradeNextOwnedIOIsExplicitPinnedAndNoReplay(t *testing.T) {
	root, directory, expected, _ := ownedPreparation(t)
	raw := []byte("complete expected deployment record")
	p := expected[1]
	p.Name = "deployment.json.next-" + upgradeOperation
	p.Size = int64(len(raw))
	p.SHA256 = sum(raw)
	writeOwnedPreparation(t, root, p, raw)
	proof, found, e := captureCompleteUpgradeNext(root, directory, p)
	if e != nil || !found {
		t.Fatal("complete owned next rejected", e)
	}
	writeOwnedPreparation(t, root, p, []byte("truncated"))
	if _, _, e = captureCompleteUpgradeNext(root, directory, p); e == nil {
		t.Fatal("partial preparation bytes accepted")
	}
	writeOwnedPreparation(t, root, p, raw)
	alias := filepath.Join(root.Name(), "foreign-link")
	if e = os.Link(filepath.Join(root.Name(), p.Name), alias); e != nil {
		t.Fatal(e)
	}
	if _, _, e = captureCompleteUpgradeNext(root, directory, p); e == nil {
		t.Fatal("hardlinked preparation accepted")
	}
	if e = os.Remove(alias); e != nil {
		t.Fatal(e)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if e = removeCompleteUpgradeNext(cancelled, root, directory, proof); !errors.Is(e, context.Canceled) {
		t.Fatal("cancelled recovery changed original cause", e)
	}
	if _, e = root.Lstat(p.Name); e != nil {
		t.Fatal("cancelled operation deleted its preparation")
	}
	changed := proof
	changed.Inode++
	if e = removeCompleteUpgradeNext(context.Background(), root, directory, changed); e == nil {
		t.Fatal("changed captured temp identity accepted")
	}
	if e = removeCompleteUpgradeNext(context.Background(), root, directory, proof); e != nil {
		t.Fatal("explicit same-proof cleanup failed", e)
	}
	if _, e = root.Lstat(p.Name); !os.IsNotExist(e) {
		t.Fatal("complete temp not precisely removed")
	}
	for _, name := range []string{"foreign.next-" + upgradeOperation, "deployment.json.next-../escape", unitName(testInstance) + ".next-notuuid"} {
		p.Name = name
		if _, _, e = captureCompleteUpgradeNext(root, directory, p); e == nil {
			t.Fatal("foreign temp kind/operation accepted")
		}
	}
}
