//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"bytes"
	"context"
	"errors"
	"math"
	"os"
)

// This inspector gathers physical facts; decideUpgrade never grants executor
// authority. Every caller still validates its exact operation/version/intent.
func observeJournal(ctx context.Context, d deploymentV2, j upgradeJournal) (upgradeDecision, upgradeObservation, error) {
	var o upgradeObservation
	actual, raw, _, err := readDeploymentForJournal(d.InstanceID, j, true)
	if err != nil {
		return upgradeDecision{}, o, err
	}
	if actual != d {
		return upgradeDecision{}, o, ErrService
	}
	if !j.valid() || !safetyMatches(d, j) {
		return upgradeDecision{}, o, ErrService
	}
	unit, err := readUnitBytes(d.InstanceID)
	want, _ := renderUpgradeUnit(d.InstanceID, d.CurrentSlot)
	if err != nil {
		return upgradeDecision{}, o, err
	}
	if !bytes.Equal(unit, want) {
		return upgradeDecision{}, o, ErrService
	}
	slots, err := baseSlots(d.InstanceID)
	if err != nil {
		return upgradeDecision{}, o, err
	}
	for _, slot := range slots {
		if slot != j.CurrentSlot && slot != j.CandidateSlot {
			return upgradeDecision{}, o, ErrService
		}
	}
	o = upgradeObservation{InstanceID: d.InstanceID, SecurityVersion: d.SecurityVersion, ConfigSHA: d.ConfigSHA, SecurityDigest: d.SecurityDigest, SecurityComplete: true, UnitSHA: sum(unit), RecordVersion: d.Version, RecordSlot: d.CurrentSlot}
	if j.Operation == "adopt" {
		remaining, absent, err := cleanupFacts(j, j.CurrentSlot)
		if err != nil {
			return upgradeDecision{}, o, err
		}
		o.RemainingCleanupVerified = !absent
		o.CleanupComplete = absent
		for _, p := range remaining {
			if p.Name == "starteredge" {
				o.CurrentSHA = p.SHA256
			}
			if p.Name == "edge.json" {
				o.LegacyConfigSHA = p.SHA256
			}
		}
	} else {
		current, err := readSlotV2(d.InstanceID, j.CurrentSlot, d.GID)
		if err != nil {
			return upgradeDecision{}, o, err
		}
		if !journalSlotMatches(j, current, false) {
			return upgradeDecision{}, o, ErrService
		}
		o.CurrentSHA = current.Descriptor.SHA256
	}
	if j.StagePreparation != nil && (j.Phase == "stage-planned" || j.Phase == "stage-owned") {
		_, complete, absent, e := observedStagePrefix(d, j)
		if e != nil {
			return upgradeDecision{}, o, e
		}
		o.CandidatePreparationVerified = !absent || j.Phase == "stage-planned"
		o.CandidateComplete = complete
		if complete {
			o.CandidateSHA = j.CandidateSHA
		}
	} else if j.Operation == "upgrade" && (j.Phase == "cancelling" || j.Phase == "cancelled") || j.Operation == "discard-previous" && (j.Phase == "discard-cleaning" || j.Phase == "discarded") {
		remaining, absent, e := cleanupFacts(j, j.CandidateSlot)
		if e != nil {
			return upgradeDecision{}, o, e
		}
		o.RemainingCleanupVerified = !absent
		o.CleanupComplete = absent
		for _, p := range remaining {
			if p.Name == "starteredge" {
				o.CandidateSHA = p.SHA256
			}
		}
	} else {
		candidate, e := readSlotV2(d.InstanceID, j.CandidateSlot, d.GID)
		if e != nil {
			return upgradeDecision{}, o, e
		}
		if !journalSlotMatches(j, candidate, true) {
			return upgradeDecision{}, o, ErrService
		}
		o.CandidateSHA = candidate.Descriptor.SHA256
		o.CandidateComplete = true
	}
	if j.PublicationPreparation != nil && (j.Phase == "old-stopped" || j.Phase == "publication-next-cleaning" || j.Operation == "discard-previous") {
		facts, e := observePublication(d, raw, j)
		if e != nil {
			return upgradeDecision{}, o, e
		}
		o.PublicationKnown = true
		o.PublicationOld = facts.before
		o.PublicationNew = facts.after
		o.PreparedNext = len(facts.temps) > 0
	}

	s, err := readSystemd(ctx, d.InstanceID)
	if err != nil {
		return upgradeDecision{}, o, err
	}
	loaded := !s.ReloadPending && s.execMatches(d.InstanceID, d.CurrentSlot, true)
	knownReload := s.inactive() && s.ReloadPending && (j.Phase == "published" || j.Phase == "adopt-published" || j.Phase == "old-stopped") && s.execMatches(d.InstanceID, j.CurrentSlot, j.Operation != "adopt")
	if !loaded && !knownReload {
		return upgradeDecision{}, o, ErrService
	}
	o.PID = s.PID
	o.OldProcessGone = processGone(j.OldPID, j.OldProcessSHA)
	if s.inactive() {
		o.ProcessState = "inactive"
	} else {
		if !loaded {
			return upgradeDecision{}, o, ErrService
		}
		birth, err := inspectRunning(s, d.InstanceID, d.CurrentSlot, d.UID, d.GID)
		if err != nil {
			return upgradeDecision{}, o, err
		}
		o.ProcessSHA = birth
		if d.CurrentSlot == j.CurrentSlot {
			o.ProcessState = "current"
		} else if d.CurrentSlot == j.CandidateSlot {
			o.ProcessState = "candidate"
		} else {
			return upgradeDecision{}, o, ErrService
		}
	}
	if j.Operation == "discard-previous" {
		if e := checkDiscardCurrent(ctx, d, j); e != nil {
			return upgradeDecision{}, o, e
		}
	}
	decision := decideUpgrade(j, o)
	if decision.NextAction == "inspect_service_without_replaying" {
		return decision, o, ErrService
	}
	return decision, o, nil
}
func cleanupFacts(j upgradeJournal, slot string) ([]upgradeFileProof, bool, error) {
	path := slotDir(j.InstanceID, slot)
	if _, err := os.Lstat(path); errors.Is(err, os.ErrNotExist) {
		return nil, true, nil
	} else if err != nil {
		return nil, false, ErrService
	}
	r, err := fixedRoot(path, 0750, 0, j.ServiceGID)
	if err != nil {
		return nil, false, err
	}
	defer r.Close()
	if len(j.CleanupFiles) == 0 && j.StagePreparation != nil {
		return nil, false, emptyUpgradeDirectory(r, j.CleanupDirectory)
	}
	files, err := remainingUpgradeFiles(r, j.CleanupDirectory, j.CleanupFiles)
	return files, false, err
}
func inspectV2Locked(ctx context.Context, id string, h *upgradeJournalFiles) (Result, error) {
	out := result(id)
	out.Stage = "upgrade"
	out.Code = "upgrade_status_unconfirmed"
	out.NextAction = "inspect_local_service"
	j, err := h.requireRecord()
	if err != nil {
		return out, err
	}
	out.JournalVersion = j.Version
	out.OperationID = j.OperationID
	d, _, cfg, err := readDeploymentForJournal(id, j, true)
	if err != nil {
		out.Code = "layout_adoption_incomplete"
		return out, err
	}
	out.Version = d.Version
	out.SlotID = d.CurrentSlot
	if d.PreviousSlot != "" {
		out.PreparedSlots = append(out.PreparedSlots, d.PreviousSlot)
	}
	if j.CandidateSlot != d.CurrentSlot && j.CandidateSlot != d.PreviousSlot && j.Phase != "cancelled" && j.Phase != "discarded" {
		out.PreparedSlots = append(out.PreparedSlots, j.CandidateSlot)
	}
	decision, o, err := observeJournal(ctx, d, j)
	if err != nil {
		return out, err
	}
	out.Code = decision.Code
	out.NextAction = decision.NextAction
	out.Running = decision.Running
	out.MainPID = o.PID
	out.showRegistration(cfg, d.UID, d.GID)
	return out, nil
}
func cancelBinary(ctx context.Context, d deploymentV2, j upgradeJournal, h *upgradeJournalFiles, out Result) (Result, error) {
	out.Stage = "cancel_candidate"
	if j.Phase == "stage-planned" || j.Phase == "stage-owned" {
		if j.Operation != "upgrade" || j.StagePreparation == nil || !journalRoom(j, 2) {
			return out, ErrService
		}
		if e := checkStageCurrent(ctx, d, j); e != nil {
			return out, e
		}
		proofs, _, absent, e := observedStagePrefix(d, j)
		if e != nil {
			return out, e
		}
		next := j
		next.Version++
		if absent {
			next.Phase = "cancelled"
		} else {
			next.Phase = "cancelling"
			next.CleanupFiles = proofs
		}
		if e = h.Write(ctx, j.Version, next); e != nil {
			return out, e
		}
		j = next
	}

	steps := 1
	if j.Operation == "upgrade" && (j.Phase == "staged" || j.Phase == "old-stopped") {
		steps = 2
	}
	if j.Phase != "cancelled" && !journalRoom(j, steps) {
		return out, errJournalVersion
	}
	if j.Operation == "adopt" || d.CurrentSlot != j.CurrentSlot || d.Version != j.ExpectedDeploymentVersion {
		return out, ErrService
	}
	if _, _, err := observeJournal(ctx, d, j); err != nil {
		return out, err
	}
	if j.Phase == "cancelled" {
		return inspectV2Locked(ctx, d.InstanceID, h)
	}
	if j.Phase == "staged" || j.Phase == "old-stopped" {
		phase := "cancelling"
		if j.Operation == "rollback" {
			phase = "cancelled"
		}
		if err := advanceJournal(ctx, h, &j, phase); err != nil {
			return out, err
		}
		if phase == "cancelled" {
			return inspectV2Locked(ctx, d.InstanceID, h)
		}
	}
	if !journalAllowsCleanup(j) || j.Phase != "cancelling" {
		return out, ErrService
	}
	if err := removeJournalCandidate(ctx, d, j); err != nil {
		return out, err
	}

	_, o, err := observeJournal(ctx, d, j)
	if err != nil {
		return out, err
	}
	if !o.CleanupComplete {
		return out, ErrService
	}
	if err = advanceJournal(ctx, h, &j, "cancelled"); err != nil {
		return out, err
	}
	return inspectV2Locked(ctx, d.InstanceID, h)
}

func journalRoom(j upgradeJournal, steps int) bool {
	return steps >= 0 && j.Version > 0 && j.Version <= math.MaxInt64-int64(steps)
}
