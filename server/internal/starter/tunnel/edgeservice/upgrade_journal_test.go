package edgeservice

import (
	"errors"
	"math"
	"strings"
	"testing"
)

const candidateSlot = "33333333-3333-4333-8333-333333333333"
const upgradeOperation = "44444444-4444-4444-8444-444444444444"

func upgradeFixture(operation string) upgradeJournal {
	h := func(c string) string { return strings.Repeat(c, 64) }
	j := upgradeJournal{Format: journalFormat, InstanceID: testInstance, OperationID: upgradeOperation, Version: 1, ExpectedDeploymentVersion: 7, TargetDeploymentVersion: 8, Operation: operation, CandidateOrigin: "new-slot", CurrentSlot: testSlot, CandidateSlot: candidateSlot, CurrentSHA: h("a"), CandidateSHA: h("b"), CurrentUnitSHA: h("1"), CandidateUnitSHA: h("2"), SecurityVersion: 2, ConfigSHA: h("c"), CAHash: h("d"), SecurityDigest: h("e"), CatalogRevision: 3, CatalogDigest: h("7"), OldPID: 42, OldProcessSHA: h("9"), ServiceUID: 1001, ServiceGID: 1001, Phase: "staged", CleanupDirectory: upgradeDirectoryProof{Device: 1, Inode: 10, GID: 1001, Mode: 0750}}
	names := []string{"starteredge", "slot.json", "preparation.json"}
	if operation == "adopt" {
		j.CandidateOrigin = "adopt-copy"
		j.CandidateSHA = j.CurrentSHA
		j.LegacyConfigSHA = h("f")
		j.CatalogRevision = 0
		j.CatalogDigest = ""
		j.OldPID = 0
		j.OldProcessSHA = ""
		j.Phase = "adopt-planned"
		names = []string{"starteredge", "edge.json", "control-ca.pem", "service.json", "preparation.json"}
	}
	if operation == "rollback" {
		j.CandidateOrigin = "previous-slot"
		j.CleanupDirectory = upgradeDirectoryProof{}
		return j
	}
	for i, name := range names {
		p := upgradeFileProof{Name: name, SHA256: h("8"), Size: 10, Mode: 0600, Device: 1, Inode: uint64(100 + i)}
		switch name {
		case "starteredge":
			p.Mode = 0755
			p.GID = 1001
			p.SHA256 = mapBinarySHA(j)
		case "edge.json":
			p.Mode = 0640
			p.GID = 1001
			p.SHA256 = j.LegacyConfigSHA
		case "control-ca.pem":
			p.Mode = 0640
			p.GID = 1001
			p.SHA256 = j.CAHash
		}
		j.CleanupFiles = append(j.CleanupFiles, p)
	}
	return j
}
func upgradeFacts(j upgradeJournal, after bool, process string) upgradeObservation {
	o := upgradeObservation{InstanceID: j.InstanceID, SecurityVersion: j.SecurityVersion, ConfigSHA: j.ConfigSHA, CAHash: j.CAHash, SecurityDigest: j.SecurityDigest, UnitSHA: j.CurrentUnitSHA, RecordVersion: j.ExpectedDeploymentVersion, RecordSlot: j.CurrentSlot, CurrentSHA: j.CurrentSHA, CandidateSHA: j.CandidateSHA, ProcessState: process, CandidateComplete: true, SecurityComplete: true, CandidatePreparationVerified: true, SecurityPreparationVerified: true, RemainingCleanupVerified: true, LegacyConfigSHA: j.LegacyConfigSHA}
	if after {
		o.UnitSHA = j.CandidateUnitSHA
		o.RecordVersion = j.TargetDeploymentVersion
		o.RecordSlot = j.CandidateSlot
	}
	switch process {
	case "current":
		o.PID = j.OldPID
		o.ProcessSHA = j.OldProcessSHA
	case "inactive":
		o.OldProcessGone = true
	case "candidate":
		o.PID = 43
		o.ProcessSHA = strings.Repeat("6", 64)
		o.OldProcessGone = true
	}
	return o
}
func TestUpgradeJournalFiniteTransitionsAdoptCancelAndPreviousAbort(t *testing.T) {
	for _, operation := range []string{"upgrade", "rollback", "adopt"} {
		t.Run(operation, func(t *testing.T) {
			j := upgradeFixture(operation)
			if !j.valid() || journalSuccessor(upgradeJournal{}, j, 0) != nil {
				t.Fatal("initial journal rejected")
			}
			phases := []string{"old-stopped", "published", "reloaded", "candidate-started"}
			if operation == "adopt" {
				phases = []string{"adopt-slot-copied", "adopt-security-copied", "adopt-published", "adopt-reloaded", "legacy-cleaning", "adopted"}
			}
			for _, phase := range phases {
				next := j
				next.Version++
				next.Phase = phase
				if err := journalSuccessor(j, next, j.Version); err != nil {
					t.Fatal("fixed successor rejected", phase, err)
				}
				if journalSuccessor(j, next, j.Version+1) == nil {
					t.Fatal("stale expected version accepted")
				}
				j = next
			}
		})
	}
	staged := upgradeFixture("upgrade")
	cancelling := staged
	cancelling.Version++
	cancelling.Phase = "cancelling"
	if err := journalSuccessor(staged, cancelling, staged.Version); err != nil || !journalAllowsCleanup(cancelling) {
		t.Fatal("cancel intent rejected", err)
	}
	cancelled := cancelling
	cancelled.Version++
	cancelled.Phase = "cancelled"
	if err := journalSuccessor(cancelling, cancelled, cancelling.Version); err != nil || journalAllowsCleanup(cancelled) {
		t.Fatal("cancel terminal rejected", err)
	}
	next := staged
	next.Version = cancelled.Version + 1
	next.OperationID = "55555555-5555-4555-8555-555555555555"
	next.CandidateSlot = "66666666-6666-4666-8666-666666666666"
	if err := journalSuccessor(cancelled, next, cancelled.Version); err != nil || next.ExpectedDeploymentVersion != staged.ExpectedDeploymentVersion {
		t.Fatal("cancel forced switch or increased deployment version", err)
	}
	rollback := upgradeFixture("rollback")
	abort := rollback
	abort.Version++
	abort.Phase = "cancelled"
	if err := journalSuccessor(rollback, abort, rollback.Version); err != nil || journalAllowsCleanup(abort) || len(abort.CleanupFiles) != 0 {
		t.Fatal("previous-origin abort deleted previous", err)
	}
}
func TestUpgradeJournalRejectsMutationSkippingBoundsAndUnconfiguredCatalog(t *testing.T) {
	base := upgradeFixture("upgrade")
	changes := map[string]func(*upgradeJournal){
		"raw text":                               func(j *upgradeJournal) { j.Operation = "https://never-expose/?secret=x" },
		"zero catalogue":                         func(j *upgradeJournal) { j.CatalogRevision = 0; j.CatalogDigest = "" },
		"same slot":                              func(j *upgradeJournal) { j.CandidateSlot = j.CurrentSlot },
		"different old credential material kind": func(j *upgradeJournal) { j.CleanupFiles[0].Name = "credential.json" },
		"over binary":                            func(j *upgradeJournal) { j.CleanupFiles[0].Size = (16 << 20) + 1 },
		"foreign owner":                          func(j *upgradeJournal) { j.CleanupFiles[0].UID = 1001 },
		"group change":                           func(j *upgradeJournal) { j.CleanupFiles[0].GID = 999 },
		"marker not last":                        func(j *upgradeJournal) { j.CleanupFiles[0], j.CleanupFiles[2] = j.CleanupFiles[2], j.CleanupFiles[0] },
		"extra file":                             func(j *upgradeJournal) { j.CleanupFiles = append(j.CleanupFiles, j.CleanupFiles[2]) },
		"overflow": func(j *upgradeJournal) {
			j.ExpectedDeploymentVersion = math.MaxInt64
			j.TargetDeploymentVersion = math.MinInt64
		},
	}
	for name, change := range changes {
		t.Run(name, func(t *testing.T) {
			bad := base
			bad.CleanupFiles = append([]upgradeFileProof(nil), base.CleanupFiles...)
			change(&bad)
			if bad.valid() {
				t.Fatal("invalid journal accepted")
			}
		})
	}
	skipped := base
	skipped.Version++
	skipped.Phase = "published"
	if journalSuccessor(base, skipped, base.Version) == nil {
		t.Fatal("skipped stop phase")
	}
	changed := base
	changed.Version++
	changed.Phase = "old-stopped"
	changed.CAHash = strings.Repeat("f", 64)
	if journalSuccessor(base, changed, base.Version) == nil {
		t.Fatal("mid operation CA rollback accepted")
	}
	max := base
	max.Version = math.MaxInt64
	if !errors.Is(journalSuccessor(max, base, math.MaxInt64), errJournalVersion) {
		t.Fatal("journal counter wrapped")
	}
}
func TestUpgradeDecisionsAreStatusOnlyAndRequireExactPhysicalFacts(t *testing.T) {
	for _, phase := range []string{"staged", "old-stopped", "published", "reloaded", "candidate-started", "cancelling", "cancelled"} {
		t.Run(phase, func(t *testing.T) {
			j := upgradeFixture("upgrade")
			j.Phase = phase
			after := phase == "published" || phase == "reloaded" || phase == "candidate-started"
			process := "inactive"
			if phase == "staged" || phase == "cancelling" || phase == "cancelled" {
				process = "current"
			}
			if phase == "candidate-started" {
				process = "candidate"
			}
			o := upgradeFacts(j, after, process)
			if phase == "cancelling" || phase == "cancelled" {
				o.CandidateSHA = ""
				o.CandidateComplete = false
				if phase == "cancelled" {
					o.CleanupComplete = true
				}
			}
			got := decideUpgrade(j, o)
			if got.NextAction == "inspect_service_without_replaying" {
				t.Fatal("known phase blocked", got)
			}
			if got.Running && phase != "staged" && phase != "cancelling" && phase != "cancelled" && phase != "candidate-started" {
				t.Fatal("invented running state")
			}
			bad := o
			bad.SecurityVersion++
			if decideUpgrade(j, bad).Code != "upgrade_security_changed" {
				t.Fatal("old security resurrected")
			}
			bad = o
			bad.UnitSHA = strings.Repeat("f", 64)
			if decideUpgrade(j, bad).NextAction != "inspect_service_without_replaying" {
				t.Fatal("mixed publication guessed")
			}
			bad = o
			bad.ProcessState = "unknown"
			if decideUpgrade(j, bad).Code != "upgrade_process_unconfirmed" {
				t.Fatal("unknown PID became stopped")
			}
		})
	}
	for _, phase := range []string{"adopt-planned", "adopt-slot-copied", "adopt-security-copied", "adopt-published", "adopt-reloaded", "legacy-cleaning", "adopted"} {
		t.Run(phase, func(t *testing.T) {
			j := upgradeFixture("adopt")
			j.Phase = phase
			after := phaseIndex("adopt", phase) >= 4
			o := upgradeFacts(j, after, "inactive")
			if phase == "legacy-cleaning" || phase == "adopted" {
				o.CurrentSHA = ""
			}
			if phase == "adopted" {
				o.CleanupComplete = true
				o.LegacyConfigSHA = ""
			}
			got := decideUpgrade(j, o)
			if got.Running || got.NextAction == "inspect_service_without_replaying" {
				t.Fatal("adopt auto-started or known state blocked", got)
			}
			bad := o
			bad.RecordSlot = testInstance
			if decideUpgrade(j, bad).NextAction != "inspect_service_without_replaying" {
				t.Fatal("adopt guessed mixed record")
			}
		})
	}
}

func TestUpgradeRollbackKeepsLatestSecurityInsteadOfOriginalSlotConfig(t *testing.T) {
	old := upgradeFixture("upgrade")
	old.Version = 5
	old.Phase = "candidate-started"
	back := upgradeFixture("rollback")
	back.OperationID = "55555555-5555-4555-8555-555555555555"
	back.Version = 6
	back.ExpectedDeploymentVersion = old.TargetDeploymentVersion
	back.TargetDeploymentVersion = back.ExpectedDeploymentVersion + 1
	back.CurrentSlot, back.CandidateSlot = old.CandidateSlot, old.CurrentSlot
	back.CurrentSHA, back.CandidateSHA = old.CandidateSHA, old.CurrentSHA
	back.CurrentUnitSHA, back.CandidateUnitSHA = old.CandidateUnitSHA, old.CurrentUnitSHA
	back.SecurityVersion = old.SecurityVersion + 1
	back.ConfigSHA = strings.Repeat("f", 64)
	back.CAHash = strings.Repeat("0", 64)
	back.SecurityDigest = strings.Repeat("3", 64)
	back.OldPID = 43
	back.OldProcessSHA = strings.Repeat("6", 64)
	if err := journalSuccessor(old, back, old.Version); err != nil {
		t.Fatal("latest security rollback refused", err)
	}
	stale := back
	stale.SecurityVersion = old.SecurityVersion - 1
	stale.ConfigSHA = old.ConfigSHA
	stale.CAHash = old.CAHash
	stale.SecurityDigest = old.SecurityDigest
	if journalSuccessor(old, stale, old.Version) == nil {
		t.Fatal("rollback restored old security")
	}
	sameVersion := back
	sameVersion.SecurityVersion = old.SecurityVersion
	if journalSuccessor(old, sameVersion, old.Version) == nil {
		t.Fatal("security hashes changed without a security revision")
	}
	back.Phase = "candidate-started"
	o := upgradeFacts(back, true, "candidate")
	o.PID = 44
	o.ProcessSHA = strings.Repeat("4", 64)
	if got := decideUpgrade(back, o); !got.Running || got.NextAction != "check_control_status_and_verify" {
		t.Fatal("A binary on current S2 not represented", got)
	}
	o.SecurityVersion = old.SecurityVersion
	o.ConfigSHA = old.ConfigSHA
	o.CAHash = old.CAHash
	o.SecurityDigest = old.SecurityDigest
	if decideUpgrade(back, o).Code != "upgrade_security_changed" {
		t.Fatal("A old config became current")
	}
}

func TestUpgradeCompletedJournalDoesNotBlockLaterExplicitStartOrRestart(t *testing.T) {
	adopted := upgradeFixture("adopt")
	adopted.Phase = "adopted"
	o := upgradeFacts(adopted, true, "candidate")
	o.CurrentSHA = ""
	o.LegacyConfigSHA = ""
	o.CleanupComplete = true
	if got := decideUpgrade(adopted, o); !got.Running || got.Code != "adopted_local_running" {
		t.Fatal("explicit later start mistaken for migration auto-start", got)
	}
	cancelled := upgradeFixture("upgrade")
	cancelled.Phase = "cancelled"
	o = upgradeFacts(cancelled, false, "current")
	o.CandidateSHA = ""
	o.CandidateComplete = false
	o.CleanupComplete = true
	o.PID = 43
	o.ProcessSHA = strings.Repeat("4", 64)
	o.OldProcessGone = true
	if got := decideUpgrade(cancelled, o); !got.Running || got.Code != "upgrade_cancelled" {
		t.Fatal("later current restart mistaken for active-operation mismatch", got)
	}
	cancelled.Phase = "staged"
	o.CandidateSHA = cancelled.CandidateSHA
	o.CandidateComplete = true
	o.CleanupComplete = false
	if got := decideUpgrade(cancelled, o); got.NextAction != "inspect_service_without_replaying" {
		t.Fatal("active stage silently accepted another process", got)
	}
}

func TestUpgradeAdoptAbsentOutputsDoNotInventExistingHashesOrReplayCopies(t *testing.T) {
	j := upgradeFixture("adopt")
	o := upgradeFacts(j, false, "inactive")
	o.CandidateComplete = false
	o.CandidateSHA = ""
	o.SecurityComplete = false
	o.ConfigSHA = ""
	// A native inspector has verified absence/the operation-owned partial closure.
	// These pure facts are not a native/root IO claim.
	o.CandidatePreparationVerified = true
	o.SecurityPreparationVerified = true
	if got := decideUpgrade(j, o); got.NextAction != "explicit_copy_adopt_slot" {
		t.Fatal("known absent A2 incorrectly needs invented SHA", got)
	}
	o.CandidateComplete = true
	o.CandidateSHA = j.CandidateSHA
	if got := decideUpgrade(j, o); got.NextAction != "explicit_confirm_adopt_slot" {
		t.Fatal("complete copy would be replayed", got)
	}
	j.Phase = "adopt-slot-copied"
	if got := decideUpgrade(j, o); got.NextAction != "explicit_copy_current_security" {
		t.Fatal("known absent fixed security rejected", got)
	}
	o.SecurityComplete = true
	o.ConfigSHA = j.ConfigSHA
	if got := decideUpgrade(j, o); got.NextAction != "explicit_confirm_current_security" {
		t.Fatal("complete security copy would be replayed", got)
	}
	o.CandidateComplete = false
	o.CandidatePreparationVerified = false
	o.CandidateSHA = ""
	j.Phase = "adopt-planned"
	if got := decideUpgrade(j, o); got.NextAction != "inspect_service_without_replaying" {
		t.Fatal("unknown candidate became known preparation", got)
	}
}

func TestUpgradeStoppedAbortKeepsDeploymentAndRequiresKnownInactiveFacts(t *testing.T) {
	for _, operation := range []string{"upgrade", "rollback"} {
		t.Run(operation, func(t *testing.T) {
			stopped := upgradeFixture(operation)
			stopped.Version++
			stopped.Phase = "old-stopped"
			facts := upgradeFacts(stopped, false, "inactive")
			if got := decideUpgrade(stopped, facts); got.NextAction != "explicit_resume_or_abort_switch" || got.Running {
				t.Fatal("stopped current has no honest abort path", got)
			}
			abort := stopped
			abort.Version++
			abort.Phase = "cancelled"
			if operation == "upgrade" {
				abort.Phase = "cancelling"
			}
			if err := journalSuccessor(stopped, abort, stopped.Version); err != nil {
				t.Fatal("known stopped abort refused", err)
			}
			if abort.ExpectedDeploymentVersion != stopped.ExpectedDeploymentVersion || abort.TargetDeploymentVersion != stopped.TargetDeploymentVersion || abort.ConfigSHA != stopped.ConfigSHA || abort.CAHash != stopped.CAHash || abort.SecurityDigest != stopped.SecurityDigest {
				t.Fatal("abort changed deployment or current safety set")
			}
			if journalAllowsCleanup(abort) != (operation == "upgrade") {
				t.Fatal("previous mistaken for disposable candidate")
			}
			stale := abort
			stale.ExpectedDeploymentVersion++
			stale.TargetDeploymentVersion++
			if journalSuccessor(stopped, stale, stopped.Version) == nil || journalSuccessor(stopped, abort, stopped.Version+1) == nil {
				t.Fatal("abort bypassed version CAS")
			}
			for _, kind := range []string{"unknown", "mixed", "version", "restarted"} {
				bad := facts
				switch kind {
				case "unknown":
					bad.ProcessState = "unknown"
				case "mixed":
					bad.UnitSHA = stopped.CandidateUnitSHA
				case "version":
					bad.RecordVersion++
				case "restarted":
					bad.ProcessState = "current"
					bad.PID = stopped.OldPID + 1
					bad.ProcessSHA = strings.Repeat("5", 64)
				}
				if decideUpgrade(stopped, bad).NextAction != "inspect_service_without_replaying" {
					t.Fatal("abort accepted unknown or active mixed state", kind)
				}
			}
			if operation == "upgrade" {
				skipped := abort
				skipped.Phase = "cancelled"
				if journalSuccessor(stopped, skipped, stopped.Version) == nil {
					t.Fatal("stopped abort skipped durable cleanup intent")
				}
				last := abort
				last.Version++
				last.Phase = "cancelled"
				if err := journalSuccessor(abort, last, abort.Version); err != nil {
					t.Fatal(err)
				}
				abort = last
				facts.CandidateSHA = ""
				facts.CandidateComplete = false
				facts.CleanupComplete = true
			}
			if got := decideUpgrade(abort, facts); got.Code != "upgrade_cancelled" || got.Running || got.NextAction != "explicit_start_current_or_new_stage" {
				t.Fatal("abort does not permit a later explicit A start", got)
			}
			facts.ProcessState = "current"
			facts.PID = stopped.OldPID + 1
			facts.ProcessSHA = strings.Repeat("5", 64)
			if got := decideUpgrade(abort, facts); got.Code != "upgrade_cancelled" || !got.Running {
				t.Fatal("completed abort permanently locks current", got)
			}
		})
	}
}
