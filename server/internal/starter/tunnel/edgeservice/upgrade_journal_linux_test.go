//go:build linux && amd64

package edgeservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
)

func ownedJournal(t *testing.T) (*upgradeJournalFiles, string) {
	t.Helper()
	directory := t.TempDir()
	if err := os.Chmod(directory, 0700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(directory)
	if err != nil {
		t.Fatal(err)
	}
	st, err := root.Stat(".")
	if err != nil {
		t.Fatal(err)
	}
	identity, ok := journalIdentity(st)
	if !ok {
		t.Fatal("fixture identity unavailable")
	}
	h := &upgradeJournalFiles{root: root, identity: identity, instance: testInstance}
	t.Cleanup(func() {
		err := h.Close()
		if err != nil && !errors.Is(err, os.ErrClosed) {
			t.Error(err)
		}
	})
	return h, directory
}
func TestUpgradeJournalActualAtomicIOVersionsPrivateModeAndCancellation(t *testing.T) {
	h, directory := ownedJournal(t)
	j := upgradeFixture("upgrade")
	if err := h.Write(context.Background(), 0, j); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(directory, journalFile))
	if err != nil {
		t.Fatal(err)
	}
	st, err := os.Lstat(filepath.Join(directory, journalFile))
	if err != nil || st.Mode() != 0600 || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		t.Fatal("journal private publication drift", err)
	}
	read, found, err := h.Read()
	if err != nil || !found || read.Version != 1 || read.CandidateSlot != j.CandidateSlot {
		t.Fatal("journal not readable", err)
	}
	stale := j
	stale.Version++
	stale.Phase = "old-stopped"
	if !errors.Is(h.Write(context.Background(), 0, stale), errJournalVersion) {
		t.Fatal("old expected version replaced current")
	}
	after, _ := os.ReadFile(filepath.Join(directory, journalFile))
	if !bytes.Equal(raw, after) {
		t.Fatal("failed CAS changed bytes")
	}
	cancelling := j
	cancelling.Version++
	cancelling.Phase = "cancelling"
	results := make(chan error, 2)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); results <- h.Write(context.Background(), 1, cancelling) }()
	}
	wg.Wait()
	close(results)
	passed, refused := 0, 0
	for err := range results {
		if err == nil {
			passed++
		} else if errors.Is(err, errJournalVersion) {
			refused++
		} else {
			t.Fatal(err)
		}
	}
	if passed != 1 || refused != 1 {
		t.Fatal("same-handle CAS did not have one winner")
	}
	cancelled := cancelling
	cancelled.Version++
	cancelled.Phase = "cancelled"
	if err = h.Write(context.Background(), 2, cancelled); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 1 || entries[0].Name() != journalFile {
		t.Fatal("unexpected temporary file or foreign cleanup", err)
	}
}
func TestUpgradeJournalActualAdoptCheckpointsCanBeReadWithoutReplay(t *testing.T) {
	h, _ := ownedJournal(t)
	j := upgradeFixture("adopt")
	if err := h.Write(context.Background(), 0, j); err != nil {
		t.Fatal(err)
	}
	for _, phase := range []string{"adopt-slot-copied", "adopt-security-copied", "adopt-published", "adopt-reloaded", "legacy-cleaning", "adopted"} {
		next := j
		next.Version++
		next.Phase = phase
		if err := h.Write(context.Background(), j.Version, next); err != nil {
			t.Fatal(phase, err)
		}
		read, found, err := h.Read()
		if err != nil || !found || read.Phase != phase || read.Version != next.Version {
			t.Fatal("checkpoint lost", phase, err)
		}
		j = next
	}
}
func TestUpgradeJournalRejectsUnknownSymlinkHardlinkModeTamperAndPreservesCause(t *testing.T) {
	for _, kind := range []string{"unknown", "foreign-temporary", "symlink", "hardlink", "mode", "unknown-json", "oversize", "foreign-instance", "directory-replaced"} {
		t.Run(kind, func(t *testing.T) {
			h, directory := ownedJournal(t)
			j := upgradeFixture("upgrade")
			if err := h.Write(context.Background(), 0, j); err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(directory, journalFile)
			switch kind {
			case "unknown", "foreign-temporary":
				name := "foreign-retain"
				if kind == "foreign-temporary" {
					name = "upgrade-" + j.OperationID + ".next"
				}
				if err := os.WriteFile(filepath.Join(directory, name), []byte("retain"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("outside", path); err != nil {
					t.Fatal(err)
				}
			case "hardlink":
				if err := os.Link(path, filepath.Join(t.TempDir(), "outside-link")); err != nil {
					t.Fatal(err)
				}
			case "mode":
				if err := os.Chmod(path, 0644); err != nil {
					t.Fatal(err)
				}
			case "unknown-json":
				raw, _ := json.Marshal(j)
				raw = append(raw[:len(raw)-1], []byte(`,"private-token":"https://never-expose.invalid/?secret=x"}`)...)
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "oversize":
				if err := os.WriteFile(path, make([]byte, journalLimit+1), 0600); err != nil {
					t.Fatal(err)
				}
			case "foreign-instance":
				j.InstanceID = candidateSlot
				raw, _ := json.Marshal(j)
				if err := os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "directory-replaced":
				moved := directory + "-moved"
				if err := os.Rename(directory, moved); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.Rename(moved, directory); err != nil {
						t.Error(err)
					}
				})
				if err := os.Symlink(moved, directory); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() {
					if err := os.Remove(directory); err != nil {
						t.Error(err)
					}
				})
			}
			if _, _, err := h.Read(); err == nil || strings.Contains(err.Error(), "never-expose") || strings.Contains(err.Error(), directory) {
				t.Fatal("unknown journal trusted or leaked")
			}
			if kind == "unknown" || kind == "foreign-temporary" {
				name := "foreign-retain"
				if kind == "foreign-temporary" {
					name = "upgrade-" + j.OperationID + ".next"
				}
				if raw, err := os.ReadFile(filepath.Join(directory, name)); err != nil || string(raw) != "retain" {
					t.Fatal("foreign entry touched")
				}
			}
		})
	}
	h, _ := ownedJournal(t)
	if err := h.root.Close(); err != nil {
		t.Fatal(err)
	}
	_, _, err := h.Read()
	if !errors.Is(err, os.ErrClosed) || !errors.Is(err, ErrService) {
		t.Fatal("original closed FD cause lost", err)
	}
}

func ownedUpgradeSlot(t *testing.T) (*os.Root, upgradeDirectoryProof, []upgradeFileProof) {
	return ownedUpgradeFiles(t, []string{"starteredge", "slot.json", "preparation.json"})
}
func ownedUpgradeFiles(t *testing.T, names []string) (*os.Root, upgradeDirectoryProof, []upgradeFileProof) {
	t.Helper()
	parent := t.TempDir()
	path := filepath.Join(parent, testSlot)
	if err := os.Mkdir(path, 0750); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0750); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	st, _ := root.Stat(".")
	id, _ := journalIdentity(st)
	d := upgradeDirectoryProof{Device: id.device, Inode: id.inode, UID: id.uid, GID: id.gid, Mode: 0750}
	var proofs []upgradeFileProof
	for _, name := range names {
		data := []byte("owned-nonexecutable-fixture-" + name)
		if err = os.WriteFile(filepath.Join(path, name), data, 0600); err != nil {
			t.Fatal(err)
		}
		st, _ := root.Lstat(name)
		fid, _ := journalIdentity(st)
		proofs = append(proofs, upgradeFileProof{Name: name, SHA256: sum(data), Size: int64(len(data)), Mode: 0600, UID: fid.uid, GID: fid.gid, Device: fid.device, Inode: fid.inode})
	}
	return root, d, proofs
}
func TestUpgradeCleanupActualRemainingProofMarkerLastAndDirectorySync(t *testing.T) {
	for _, cut := range []int{0, 1, 2, 3} {
		t.Run(string(rune('0'+cut)), func(t *testing.T) {
			root, d, proofs := ownedUpgradeSlot(t)
			for i := 0; i < cut; i++ {
				if err := root.Remove(proofs[i].Name); err != nil {
					t.Fatal(err)
				}
			}
			remaining, err := remainingUpgradeFiles(root, d, proofs)
			if err != nil || len(remaining) != 3-cut {
				t.Fatal("known partial cleanup refused", err)
			}
			if err = removeRemainingUpgradeFiles(root, d, proofs); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Lstat(root.Name()); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("slot absence not proven", err)
			}
		})
	}
}
func TestUpgradeCleanupRejectsForeignChangedHashSymlinkAndMissingMarker(t *testing.T) {
	for _, kind := range []string{"extra", "hash", "symlink", "marker", "identity", "group", "hardlink"} {
		t.Run(kind, func(t *testing.T) {
			root, d, proofs := ownedUpgradeSlot(t)
			switch kind {
			case "extra":
				if err := os.WriteFile(filepath.Join(root.Name(), "foreign"), []byte("retain"), 0600); err != nil {
					t.Fatal(err)
				}
			case "hash":
				if err := os.WriteFile(filepath.Join(root.Name(), "starteredge"), []byte("unexpected"), 0600); err != nil {
					t.Fatal(err)
				}
			case "symlink":
				if err := root.Remove("starteredge"); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink("foreign", filepath.Join(root.Name(), "starteredge")); err != nil {
					t.Fatal(err)
				}
			case "marker":
				if err := root.Remove("preparation.json"); err != nil {
					t.Fatal(err)
				}
			case "identity":
				proofs[0].Inode++
			case "group":
				d.GID++
			case "hardlink":
				if err := os.Link(filepath.Join(root.Name(), "starteredge"), filepath.Join(t.TempDir(), "link")); err != nil {
					t.Fatal(err)
				}
			}
			if err := removeRemainingUpgradeFiles(root, d, proofs); err == nil {
				t.Fatal("unknown/foreign cleanup accepted")
			}
			if _, err := root.Lstat("slot.json"); err != nil {
				t.Fatal("validation deleted another file", err)
			}
		})
	}
}
func TestUpgradeUnitKeepsCurrentSecurityWhenOnlyBinaryChanges(t *testing.T) {
	for _, slot := range []string{testSlot, candidateSlot} {
		unit, err := renderUpgradeUnit(testInstance, slot)
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(unit), "/"+slot+"/starteredge run -config /etc/starteredge/"+testInstance+"/edge.json") {
			t.Fatal("upgrade would restore the binary slot's old security config")
		}
	}
}

func TestUpgradeLegacyCleanupActualRemainingFiveFileProofs(t *testing.T) {
	for cut := 0; cut <= 5; cut++ {
		t.Run(string(rune('0'+cut)), func(t *testing.T) {
			root, d, proofs := ownedUpgradeFiles(t, []string{"starteredge", "edge.json", "control-ca.pem", "service.json", "preparation.json"})
			for i := 0; i < cut; i++ {
				if err := root.Remove(proofs[i].Name); err != nil {
					t.Fatal(err)
				}
			}
			remaining, err := remainingUpgradeFiles(root, d, proofs)
			if err != nil || len(remaining) != 5-cut {
				t.Fatal("legacy partial required damaged readRecord", err)
			}
			if err = removeRemainingUpgradeFiles(root, d, proofs); err != nil {
				t.Fatal(err)
			}
			if _, err = os.Lstat(root.Name()); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("legacy directory not absent", err)
			}
		})
	}
}
func TestUpgradeTemplateKeepsLegacyUnitBytesAndPrivilegeProfile(t *testing.T) {
	old, err := renderUnit(testInstance, testSlot)
	if err != nil || sum(old) != "8844ae4858ec5db5f4b572b303bfe79af76189c112a83c4391da17b7a2184d5d" {
		t.Fatal("legacy unit bytes changed", err)
	}
	unit, err := renderUpgradeUnit(testInstance, testSlot)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# starteredge-service/v2 ", "User=" + userName(testInstance), "Group=" + userName(testInstance), "NoNewPrivileges=true", "CapabilityBoundingSet=\n", "ProtectSystem=strict", "UMask=0077", "ReadWritePaths=/var/lib/starteredge/" + testInstance} {
		if !strings.Contains(string(unit), want) {
			t.Fatal("v2 dropped privilege guard")
		}
	}
	if strings.Contains(string(unit), "User=root") || strings.Contains(string(unit), "Environment=") {
		t.Fatal("v2 widened host authority")
	}
}

func TestUpgradeJournalActualPreviousAbortPersistsWithoutCleanupAuthority(t *testing.T) {
	h, _ := ownedJournal(t)
	j := upgradeFixture("rollback")
	if err := h.Write(context.Background(), 0, j); err != nil {
		t.Fatal(err)
	}
	aborted := j
	aborted.Version++
	aborted.Phase = "cancelled"
	if err := h.Write(context.Background(), j.Version, aborted); err != nil {
		t.Fatal(err)
	}
	read, found, err := h.Read()
	if err != nil || !found || read.CurrentSlot != j.CurrentSlot || read.CandidateSlot != j.CandidateSlot || len(read.CleanupFiles) != 0 || journalAllowsCleanup(read) {
		t.Fatal("previous abort gained delete authority", err)
	}
	if got := decideUpgrade(read, upgradeFacts(read, false, "current")); got.Code != "upgrade_cancelled" || !got.Running {
		t.Fatal("previous abort required switching", got)
	}
}
func TestUpgradeJournalFactoryRejectsUntrustedIDsBeforeHostAccess(t *testing.T) {
	for _, id := range []string{"", "../system", testInstance + "\nExecStart=root"} {
		if _, err := openUpgradeJournal(id); !errors.Is(err, ErrService) {
			t.Fatal("invalid factory input accepted")
		}
	}
}

func TestUpgradeJournalCancelledContextCannotPublishOrLeaveTemporary(t *testing.T) {
	h, directory := ownedJournal(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	err := h.Write(ctx, 0, upgradeFixture("upgrade"))
	if !errors.Is(err, context.Canceled) || !errors.Is(err, ErrService) {
		t.Fatal("original cancellation cause lost", err)
	}
	files, err := os.ReadDir(directory)
	if err != nil || len(files) != 0 {
		t.Fatal("cancelled command wrote journal", err)
	}
}

func TestUpgradeJournalActualKnownPendingPhaseRequiresExplicitPhysicalConfirmation(t *testing.T) {
	h, directory := ownedJournal(t)
	j := upgradeFixture("upgrade")
	if err := h.Write(context.Background(), 0, j); err != nil {
		t.Fatal(err)
	}
	next := j
	next.Version++
	next.Phase = "old-stopped"
	raw, _ := json.Marshal(next)
	path := filepath.Join(directory, "upgrade-"+next.OperationID+".next")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	pending, found, err := h.InspectPending()
	if err != nil || !found || pending.Phase != "old-stopped" {
		t.Fatal("complete pending checkpoint not inspectable", err)
	}
	if err = h.ConfirmPending(context.Background(), j.Version, next.OperationID, upgradeFacts(next, false, "current")); err == nil {
		t.Fatal("metadata guessed old PID stopped")
	}
	if read, _, _, e := h.readOnly(); e != nil || read.Version != j.Version {
		t.Fatal("failed confirmation changed published phase", e)
	}
	if err = h.ConfirmPending(context.Background(), j.Version, next.OperationID, upgradeFacts(next, false, "inactive")); err != nil {
		t.Fatal(err)
	}
	read, found, err := h.Read()
	if err != nil || !found || read.Phase != "old-stopped" || read.Version != 2 {
		t.Fatal("known pending confirmation lost", err)
	}
	if _, err = os.Lstat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("pending name remains", err)
	}
}
func TestUpgradeJournalActualPublishedAliasRecoveryNeverDeletesWinner(t *testing.T) {
	h, directory := ownedJournal(t)
	j := upgradeFixture("adopt")
	if err := h.Write(context.Background(), 0, j); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(directory, "upgrade-"+j.OperationID+".next")
	if err := os.Link(filepath.Join(directory, journalFile), path); err != nil {
		t.Fatal(err)
	} // crash after initial link, before temp unlink
	before, err := os.ReadFile(filepath.Join(directory, journalFile))
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = h.Read(); err == nil {
		t.Fatal("unresolved alias silently accepted")
	}
	if err = h.ConfirmPending(context.Background(), j.Version+1, j.OperationID, upgradeObservation{}); !errors.Is(err, errJournalVersion) {
		t.Fatal("wrong expected version cleaned alias", err)
	}
	if err = h.ConfirmPending(context.Background(), j.Version, j.OperationID, upgradeObservation{}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(filepath.Join(directory, journalFile))
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("alias cleanup changed winner", err)
	}
	if _, found, err := h.Read(); err != nil || !found {
		t.Fatal("winner unavailable", err)
	}
	st, _ := os.Lstat(filepath.Join(directory, journalFile))
	if st.Sys().(*syscall.Stat_t).Nlink != 1 {
		t.Fatal("alias retained")
	}
}

func TestUpgradeJournalStoppedAbortActualPersistenceAndPreviousPreservation(t *testing.T) {
	for _, operation := range []string{"upgrade", "rollback"} {
		t.Run(operation, func(t *testing.T) {
			h, _ := ownedJournal(t)
			j := upgradeFixture(operation)
			if err := h.Write(context.Background(), 0, j); err != nil {
				t.Fatal(err)
			}
			stopped := j
			stopped.Version++
			stopped.Phase = "old-stopped"
			if err := h.Write(context.Background(), j.Version, stopped); err != nil {
				t.Fatal(err)
			}
			abort := stopped
			abort.Version++
			abort.Phase = "cancelled"
			if operation == "upgrade" {
				abort.Phase = "cancelling"
			}
			if err := h.Write(context.Background(), stopped.Version, abort); err != nil {
				t.Fatal("abort intent not durable", err)
			}
			read, found, err := h.Read()
			if err != nil || !found || read.Phase != abort.Phase || read.Version != abort.Version || read.ExpectedDeploymentVersion != j.ExpectedDeploymentVersion {
				t.Fatal("abort readback changed version", err)
			}
			root, dir, proofs := ownedUpgradeSlot(t)
			// The private FD mechanics use the real caller-owned fixture metadata;
			// the fixed root-owned journal proofs are NOT weakened for this test.
			// This is no claim of a wired privileged cleanup executor.
			if operation == "upgrade" {
				if !journalAllowsCleanup(read) {
					t.Fatal("missing durable cleanup intent")
				}
				if err = removeRemainingUpgradeFiles(root, dir, proofs); err != nil {
					t.Fatal(err)
				}
				if _, err = os.Lstat(root.Name()); !errors.Is(err, os.ErrNotExist) {
					t.Fatal("new candidate remains", err)
				}
				last := abort
				last.Version++
				last.Phase = "cancelled"
				if err = h.Write(context.Background(), abort.Version, last); err != nil {
					t.Fatal(err)
				}
			} else {
				if journalAllowsCleanup(read) {
					t.Fatal("abort grants previous cleanup authority")
				}
				if remaining, err := remainingUpgradeFiles(root, dir, proofs); err != nil || len(remaining) != 3 {
					t.Fatal("previous changed", err)
				}
			}
			read, found, err = h.Read()
			if err != nil || !found || read.Phase != "cancelled" || read.CurrentSlot != j.CurrentSlot || read.ExpectedDeploymentVersion != j.ExpectedDeploymentVersion || read.ConfigSHA != j.ConfigSHA || read.CAHash != j.CAHash || read.SecurityDigest != j.SecurityDigest {
				t.Fatal("cancelled readback changed A or security", err)
			}
		})
	}
}
