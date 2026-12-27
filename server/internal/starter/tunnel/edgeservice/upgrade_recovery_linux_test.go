//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func preparedJournal(t *testing.T) upgradeJournal {
	t.Helper()
	_, j, _, candidate := switchPinFixture("upgrade")
	p, e := stagePreparation(candidate)
	if e != nil {
		t.Fatal(e)
	}
	j.StagePreparation = p
	j.PublicationPreparation = preparedPublication(j)
	j.Phase = "stage-planned"
	j.CleanupDirectory = upgradeDirectoryProof{}
	j.CleanupFiles = nil
	if !j.valid() {
		t.Fatal("sealed preparation invalid")
	}
	return j
}
func preparedPublication(j upgradeJournal) *upgradePublicationPreparation {
	return &upgradePublicationPreparation{UnitDirectory: upgradeDirectoryProof{Device: 1, Inode: 11, Mode: 0755}, DeploymentDirectory: upgradeDirectoryProof{Device: 1, Inode: 12, GID: j.ServiceGID, Mode: 0750}, BeforeDeploymentSHA: strings.Repeat("1", 64), AfterDeploymentSHA: strings.Repeat("2", 64)}
}
func TestPreparedStageJournalOwnedIOResumeSealAndLocalCancel(t *testing.T) {
	ctx := context.Background()
	h, _ := ownedJournal(t)
	j := preparedJournal(t)
	if e := h.Write(ctx, 0, j); e != nil {
		t.Fatal(e)
	}
	facts := upgradeFacts(j, false, "current")
	facts.CandidateSHA = ""
	facts.CandidateComplete = false
	if got := decideUpgrade(j, facts); got.NextAction != "explicit_stage_resume_or_cancel" {
		t.Fatal("missing bytes did not name explicit source action", got)
	}
	owned := j
	owned.Version++
	owned.Phase = "stage-owned"
	owned.CleanupDirectory = upgradeDirectoryProof{Device: 1, Inode: 91, GID: j.ServiceGID, Mode: 0750}
	if e := h.Write(ctx, j.Version, owned); e != nil {
		t.Fatal(e)
	}
	expected, _, _, e := stageExpectedFiles(owned)
	if e != nil {
		t.Fatal(e)
	}
	for i := range expected {
		expected[i].Device = 1
		expected[i].Inode = uint64(i + 100)
	}
	staged := owned
	staged.Version++
	staged.Phase = "staged"
	staged.CleanupFiles = expected
	if e = h.Write(ctx, owned.Version, staged); e != nil {
		t.Fatal(e)
	}
	read, found, e := h.Read()
	if e != nil || !found || !reflect.DeepEqual(read, staged) {
		t.Fatal("sealed proofs not durably preserved", e)
	}
	for _, mutate := range []func(*upgradeJournal){func(x *upgradeJournal) {
		p := *x.StagePreparation
		x.StagePreparation = &p
		p.Descriptor.Info.BuildID = testInstance
	}, func(x *upgradeJournal) { x.CandidateSHA = strings.Repeat("f", 64) }, func(x *upgradeJournal) { x.OperationID = testInstance }, func(x *upgradeJournal) { x.CleanupDirectory.Inode++ }, func(x *upgradeJournal) { x.ConfigSHA = strings.Repeat("f", 64) }} {
		bad := staged
		mutate(&bad)
		if journalSuccessor(owned, bad, owned.Version) == nil {
			t.Fatal("seal replaced original approval or identity")
		}
	}
	// Explicit local cancellation of an empty owned preparation never requires
	// catalogue acceptance and never acquires authority over a previous slot.
	cancel := owned
	cancel.Version++
	cancel.Phase = "cancelling"
	if e = journalSuccessor(owned, cancel, owned.Version); e != nil || !journalAllowsCleanup(cancel) {
		t.Fatal("empty prepared cancel rejected", e)
	}
	cancelled := cancel
	cancelled.Version++
	cancelled.Phase = "cancelled"
	if e = journalSuccessor(cancel, cancelled, cancel.Version); e != nil {
		t.Fatal(e)
	}
	absent := j
	absent.Version++
	absent.Phase = "cancelled"
	if e = journalSuccessor(j, absent, j.Version); e != nil || journalAllowsCleanup(absent) {
		t.Fatal("absent plan cleanup authority incorrect", e)
	}
}
func TestDiscardTombstoneKeepsRunningAAndPermitsLaterStageC(t *testing.T) {
	ctx := context.Background()
	h, _ := ownedJournal(t)
	old := upgradeFixture("rollback")
	if e := h.Write(ctx, 0, old); e != nil {
		t.Fatal(e)
	}
	for _, phase := range []string{"old-stopped", "published", "reloaded", "candidate-started"} {
		next := old
		next.Version++
		next.Phase = phase
		if e := h.Write(ctx, old.Version, next); e != nil {
			t.Fatal(e)
		}
		old = next
	}
	j := upgradeFixture("upgrade")
	j.OperationID = "55555555-5555-4555-8555-555555555555"
	j.Version = old.Version + 1
	j.Operation = "discard-previous"
	j.CandidateOrigin = "retained-previous"
	j.Phase = "discard-planned"
	j.ExpectedDeploymentVersion = old.TargetDeploymentVersion
	j.TargetDeploymentVersion = j.ExpectedDeploymentVersion + 1
	j.CurrentSlot, j.CandidateSlot = old.CandidateSlot, old.CurrentSlot
	j.CurrentSHA, j.CandidateSHA = old.CandidateSHA, old.CurrentSHA
	j.CurrentUnitSHA, j.CandidateUnitSHA = old.CandidateUnitSHA, old.CandidateUnitSHA
	j.CleanupFiles = append([]upgradeFileProof(nil), j.CleanupFiles...)
	j.CleanupFiles[0].SHA256 = j.CandidateSHA
	j.PublicationPreparation = preparedPublication(j)
	if e := h.Write(ctx, old.Version, j); e != nil {
		t.Fatal("legitimate retained previous intent refused", e)
	}
	facts := upgradeFacts(j, false, "current")
	facts.PublicationKnown = true
	facts.PublicationOld = true
	if got := decideUpgrade(j, facts); got.NextAction != "explicit_detach_previous" || !got.Running {
		t.Fatal(got)
	}
	for _, phase := range []string{"discard-detached", "discard-cleaning", "discarded"} {
		next := j
		next.Version++
		next.Phase = phase
		if e := h.Write(ctx, j.Version, next); e != nil {
			t.Fatal(phase, e)
		}
		j = next
	}
	facts.RecordVersion = j.TargetDeploymentVersion
	facts.PublicationOld = false
	facts.PublicationNew = true
	facts.CandidateSHA = ""
	facts.CandidateComplete = false
	facts.RemainingCleanupVerified = false
	facts.CleanupComplete = true
	if got := decideUpgrade(j, facts); got.Code != "previous_discarded" || !got.Running {
		t.Fatal("tombstone demanded removed B or switched current", got)
	}
	next := preparedJournal(t)
	next.Version = j.Version + 1
	next.OperationID = "66666666-6666-4666-8666-666666666666"
	next.CurrentSlot = j.CurrentSlot
	next.CurrentSHA = j.CurrentSHA
	next.CurrentUnitSHA = j.CurrentUnitSHA
	next.ExpectedDeploymentVersion = j.TargetDeploymentVersion
	next.TargetDeploymentVersion = next.ExpectedDeploymentVersion + 1
	next.CandidateSlot = "77777777-7777-4777-8777-777777777777"
	next.CandidateSHA = strings.Repeat("f", 64)
	next.CandidateUnitSHA = strings.Repeat("3", 64)
	prep := *next.StagePreparation
	next.StagePreparation = &prep
	prep.Descriptor.SHA256 = next.CandidateSHA
	if e := h.Write(ctx, j.Version, next); e != nil {
		t.Fatal("A->B->A discardB cannot stageC", e)
	}
	wrong := next
	wrong.CurrentSlot = j.CandidateSlot
	wrong.CurrentSHA = j.CandidateSHA
	if journalSuccessor(j, wrong, j.Version) == nil {
		t.Fatal("retired B mistaken as current")
	}
	if e := h.Write(ctx, j.Version, next); !errors.Is(e, errJournalVersion) {
		t.Fatal("stale journal not rejected", e)
	}
}
func TestPreparedPublicationTransitionsKeepExactKindOperationAndPins(t *testing.T) {
	j := upgradeFixture("upgrade")
	j.Phase = "old-stopped"
	j.PublicationPreparation = preparedPublication(j)
	temp := upgradeFileProof{Name: unitName(j.InstanceID) + ".next-" + j.OperationID, SHA256: j.CandidateUnitSHA, Size: 333, Mode: 0644, Device: 1, Inode: 99}
	cleanup := j
	cleanup.Version++
	cleanup.Phase = "publication-next-cleaning"
	cleanup.NextCleanup = &upgradeNextCleanup{ResumePhase: "old-stopped", Kind: "unit", File: temp}
	if e := journalSuccessor(j, cleanup, j.Version); e != nil {
		t.Fatal(e)
	}
	facts := upgradeFacts(cleanup, false, "inactive")
	facts.PublicationKnown = true
	facts.PublicationOld = true
	facts.PreparedNext = true
	if got := decideUpgrade(cleanup, facts); got.NextAction != "explicit_clean_prepared_publication" {
		t.Fatal(got)
	}
	resumed := cleanup
	resumed.Version++
	resumed.Phase = "old-stopped"
	resumed.NextCleanup = nil
	if e := journalSuccessor(cleanup, resumed, cleanup.Version); e != nil {
		t.Fatal(e)
	}
	if resumed.CurrentSHA != j.CurrentSHA || resumed.CandidateSHA != j.CandidateSHA || resumed.SecurityDigest != j.SecurityDigest {
		t.Fatal("cleanup changed original intent")
	}
	facts = upgradeFacts(j, true, "inactive")
	facts.PublicationKnown = true
	facts.PublicationNew = true
	if got := decideUpgrade(j, facts); got.NextAction != "explicit_confirm_publication" {
		t.Fatal("complete publish demanded replay", got)
	}
	for _, mutate := range []func(*upgradeNextCleanup){func(n *upgradeNextCleanup) { n.File.Name = "deployment.json.next-" + j.OperationID }, func(n *upgradeNextCleanup) { n.File.Name = unitName(testSlot) + ".next-" + j.OperationID }, func(n *upgradeNextCleanup) { n.File.Name = unitName(j.InstanceID) + ".next-" + testSlot }, func(n *upgradeNextCleanup) { n.File.SHA256 = j.CurrentUnitSHA }, func(n *upgradeNextCleanup) { n.ResumePhase = "published" }, func(n *upgradeNextCleanup) { n.Kind = "foreign" }, func(n *upgradeNextCleanup) { n.File.UID = 1 }} {
		bad := cleanup
		copy := *cleanup.NextCleanup
		bad.NextCleanup = &copy
		mutate(&copy)
		if bad.valid() || journalSuccessor(j, bad, j.Version) == nil {
			t.Fatal("unknown temp acquired deletion authority")
		}
	}
	mixed := facts
	mixed.RecordSlot = j.CurrentSlot
	if got := decideUpgrade(j, mixed); got.NextAction != "inspect_service_without_replaying" {
		t.Fatal("mixed record accepted", got)
	}
}
func TestResumeDescriptorPinsAllMetadataAndDoesNotStoreSource(t *testing.T) {
	j := preparedJournal(t)
	want := j.StagePreparation.Descriptor
	if e := preparedDescriptorMatches(j, want); e != nil {
		t.Fatal(e)
	}
	for _, mutate := range []func(*upgradeStagePreparation){func(p *upgradeStagePreparation) { p.Descriptor.Info.BuildID = testInstance }, func(p *upgradeStagePreparation) { p.Descriptor.Info.SourceHash = strings.Repeat("f", 64) }, func(p *upgradeStagePreparation) { p.Descriptor.GoVersion = "go0.0" }, func(p *upgradeStagePreparation) {
		p.Descriptor.Info.GOARCH = map[string]string{"arm64": "amd64", "amd64": "arm64"}[runtime.GOARCH]
	}, func(p *upgradeStagePreparation) { p.Descriptor.Size++ }, func(p *upgradeStagePreparation) { p.Descriptor.SHA256 = strings.Repeat("f", 64) }} {
		copy := *j.StagePreparation
		mutate(&copy)
		if preparedDescriptorMatches(j, copy.Descriptor) == nil {
			t.Fatal("retransmission changed sealed approval")
		}
	}
	raw, _ := json.Marshal(j)
	if strings.Contains(string(raw), "bundleDirectory") || strings.Contains(string(raw), "sourcePath") {
		t.Fatal("transport source retained as authorization")
	}
}
func TestOwnedEmptyPreparationRemovalKeepsForeignAndCancelled(t *testing.T) {
	root, dir, _, _ := ownedPreparation(t)
	path := root.Name()
	if e := os.WriteFile(path+"/foreign", []byte("retained"), 0600); e != nil {
		t.Fatal(e)
	}
	if removeEmptyUpgradeDirectory(context.Background(), root, dir) == nil {
		t.Fatal("foreign nonempty removed")
	}
	if e := os.Remove(path + "/foreign"); e != nil {
		t.Fatal(e)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if e := removeEmptyUpgradeDirectory(cancelled, root, dir); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	wrong := dir
	wrong.Inode++
	if removeEmptyUpgradeDirectory(context.Background(), root, wrong) == nil {
		t.Fatal("changed directory removed")
	}
	if e := removeEmptyUpgradeDirectory(context.Background(), root, dir); e != nil {
		t.Fatal(e)
	}
	if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
		t.Fatal("sealed empty directory remains", e)
	}
}
func TestOwnedUIDCommandIsFixedBoundedAndNeverExecuted(t *testing.T) {
	cmd, e := ownedUIDCommand(context.Background(), 1001)
	if e != nil || !reflect.DeepEqual(cmd.Args, []string{"/usr/bin/pgrep", "-U", "1001"}) {
		t.Fatal("wrong process query construction", e)
	}
	var output boundedUIDOutput
	if n, e := output.Write(make([]byte, 1024)); e != nil || n != 1024 {
		t.Fatal(e)
	}
	if _, e = output.Write([]byte("x")); e == nil {
		t.Fatal("unbounded output")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, e = ownedUIDCommand(ctx, 1001); !errors.Is(e, context.Canceled) {
		t.Fatal(e)
	}
	if _, e = ownedUIDCommand(context.Background(), 0); e == nil {
		t.Fatal("root query constructed")
	}
}

func TestPreparedUnitTemporaryNamespaceRejectsForeignOperations(t *testing.T) {
	root, _, _, _ := ownedPreparation(t)
	name := unitName(testInstance) + ".next-" + upgradeOperation
	if e := os.WriteFile(root.Name()+"/other.service", []byte("unrelated"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(root.Name()+"/"+name, []byte("known name; bytes verified separately"), 0600); e != nil {
		t.Fatal(e)
	}
	if e := checkUnitPreparations(root, testInstance, upgradeOperation); e != nil {
		t.Fatal(e)
	}
	foreign := unitName(testInstance) + ".next-" + testSlot
	if e := os.WriteFile(root.Name()+"/"+foreign, []byte("retain"), 0600); e != nil {
		t.Fatal(e)
	}
	if checkUnitPreparations(root, testInstance, upgradeOperation) == nil {
		t.Fatal("other operation adopted")
	}
	if _, e := os.Lstat(root.Name() + "/" + foreign); e != nil {
		t.Fatal("foreign preparation changed", e)
	}
}
func TestPreparedResumeAndDiscardInputsRequireExplicitNarrowActions(t *testing.T) {
	in := UpgradeInput{InstanceID: testInstance, OperationID: upgradeOperation, ExpectedVersion: 1, JournalVersion: 3, BundleDirectory: "/owned/operator-bundle"}
	if !validUpgradeInput("stage-resume", in) {
		t.Fatal("explicit source missing from resume contract")
	}
	bad := in
	bad.BundleDirectory = ""
	if validUpgradeInput("stage-resume", bad) {
		t.Fatal("missing source accepted")
	}
	bad = in
	bad.BundleDirectory = "/owned/../other"
	if validUpgradeInput("stage-resume", bad) {
		t.Fatal("unclean source accepted")
	}
	bad = in
	bad.BinarySHA256 = "bad"
	if validUpgradeInput("stage-resume", bad) {
		t.Fatal("malformed optional pin accepted")
	}
	bad = in
	bad.OperationID = "bad"
	if validUpgradeInput("stage-resume", bad) {
		t.Fatal("unbound operation accepted")
	}
	in.BundleDirectory = ""
	in.SlotID = testSlot
	in.BinarySHA256 = strings.Repeat("a", 64)
	if validUpgradeInput("discard-previous", in) {
		t.Fatal("implicit destructive request accepted")
	}
	in.ApproveDiscardPrevious = true
	if !validUpgradeInput("discard-previous", in) {
		t.Fatal("explicit unused previous request rejected")
	}
}

func TestDiscardTerminalAllowsExplicitNewCurrentProcessWithoutUnlockingMaintenance(t *testing.T) {
	j := upgradeFixture("upgrade")
	state := systemdFacts{PID: j.OldPID, Active: "active", Sub: "running"}
	if !discardProcessMatches(j, state, j.OldProcessSHA, false) {
		t.Fatal("captured current rejected")
	}
	state.PID++
	newBirth := strings.Repeat("f", 64)
	for _, phase := range []string{"discard-planned", "discard-detached", "discard-cleaning"} {
		j.Phase = phase
		if discardProcessMatches(j, state, newBirth, true) {
			t.Fatal("active maintenance accepted changed current process", phase)
		}
	}
	j.Phase = "discarded"
	if !discardProcessMatches(j, state, newBirth, true) {
		t.Fatal("terminal blocked later explicit restart")
	}
	if discardProcessMatches(j, state, newBirth, false) || discardProcessMatches(j, state, j.OldProcessSHA, true) {
		t.Fatal("unknown or reused process treated as new")
	}
}
