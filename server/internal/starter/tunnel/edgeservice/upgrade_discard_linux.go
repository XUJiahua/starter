//go:build linux && amd64

package edgeservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

type boundedUIDOutput struct{ bytes.Buffer }

func (b *boundedUIDOutput) Write(p []byte) (int, error) {
	if len(p) > 1024-b.Len() {
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(p)
}

// UID comes only from the account-checked deployment, never CLI input. No
// process is signalled and no retry or alternate executable is attempted.
func ownedUIDCommand(ctx context.Context, uid uint32) (*exec.Cmd, error) {
	if ctx == nil || uid == 0 {
		return nil, ErrService
	}
	if e := ctx.Err(); e != nil {
		return nil, journalFailed("process_query_cancelled", e)
	}
	return localCommand(ctx, "/usr/bin/pgrep", "-U", strconv.FormatUint(uint64(uid), 10)), nil
}
func readOwnedUIDProcesses(ctx context.Context, uid uint32) (ownedUIDProcesses, error) {
	cmd, e := ownedUIDCommand(ctx, uid)
	if e != nil {
		return ownedUIDProcesses{}, e
	}
	var b boundedUIDOutput
	cmd.Stdout = &b
	cmd.Stderr = io.Discard
	e = cmd.Run()
	exit := 0
	if ctx.Err() != nil {
		return ownedUIDProcesses{}, journalFailed("process_query_cancelled", ctx.Err())
	}
	if e != nil {
		var status *exec.ExitError
		if !errors.As(e, &status) || status.ExitCode() != 1 {
			return ownedUIDProcesses{}, journalFailed("process_query_failed", e)
		}
		exit = 1
	}
	facts := parseOwnedUIDProcesses(uid, b.Bytes(), exit)
	if !facts.known {
		return facts, journalFailed("process_query_unconfirmed", e)
	}
	return facts, nil
}
func checkDiscardCurrent(ctx context.Context, d deploymentV2, j upgradeJournal) error {
	actual, _, _, readErr := readDeploymentForJournal(d.InstanceID, j, true)
	if readErr != nil {
		return readErr
	}
	if actual != d {
		return ErrService
	}
	if j.Operation != "discard-previous" || !safetyMatches(d, j) || d.CurrentSlot != j.CurrentSlot {
		return ErrService
	}
	current, state, birth, e := loadedCurrent(ctx, d)
	if e != nil {
		return e
	}
	if !journalSlotMatches(j, current, false) || !discardProcessMatches(j, state, birth, processGone(j.OldPID, j.OldProcessSHA)) {
		return ErrService
	}
	processes, e := readOwnedUIDProcesses(ctx, d.UID)
	if e != nil {
		return e
	}
	if !processes.onlyCurrent(d.UID, state.PID) {
		return ErrService
	}
	slots, e := baseSlots(d.InstanceID)
	if e != nil {
		return e
	}
	for _, slot := range slots {
		if slot != j.CurrentSlot && slot != j.CandidateSlot {
			return ErrService
		}
	}
	return nil
}
func discardDeployment(d deploymentV2, j upgradeJournal) (deploymentV2, error) {
	if !d.valid() || !j.valid() || j.Operation != "discard-previous" || !safetyMatches(d, j) || d.CurrentSlot != j.CurrentSlot || d.Version != j.ExpectedDeploymentVersion || d.PreviousSlot != j.CandidateSlot {
		return deploymentV2{}, ErrService
	}
	next := d
	next.Version = j.TargetDeploymentVersion
	next.PreviousSlot = ""
	return next, nil
}
func planPreviousDiscard(ctx context.Context, in UpgradeInput, d deploymentV2, raw []byte, old upgradeJournal, h *upgradeJournalFiles, out Result) (Result, error) {
	if !in.ApproveDiscardPrevious || in.SlotID != d.PreviousSlot || old.OperationID == in.OperationID || !journalRoom(old, 4) {
		return out, ErrService
	}
	if _, _, e := observeJournal(ctx, d, old); e != nil {
		return out, e
	}
	current, state, birth, e := loadedCurrent(ctx, d)
	if e != nil {
		return out, e
	}
	previous, e := readSlotV2(d.InstanceID, d.PreviousSlot, d.GID)
	if e != nil {
		return out, e
	}
	if previous.Descriptor.SHA256 != in.BinarySHA256 {
		return out, ErrService
	}
	processes, e := readOwnedUIDProcesses(ctx, d.UID)
	if e != nil {
		return out, e
	}
	next, e := previousDiscardDeployment(d, old, current, previous, state.PID, processes)
	if e != nil {
		return out, e
	}
	r, e := fixedRoot(slotDir(d.InstanceID, d.PreviousSlot), 0750, 0, d.GID)
	if e != nil {
		return out, e
	}
	directory, files, e := slotProof(r, []string{"starteredge", "slot.json", "preparation.json"})
	r.Close()
	if e != nil {
		return out, e
	}
	unit, _ := renderUpgradeUnit(d.InstanceID, d.CurrentSlot)
	nextRaw, _ := json.Marshal(next)
	publication, e := preparePublication(d, raw, nextRaw)
	if e != nil {
		return out, e
	}
	j := upgradeJournal{Format: journalFormat, InstanceID: d.InstanceID, OperationID: in.OperationID, Version: old.Version + 1, ExpectedDeploymentVersion: d.Version, TargetDeploymentVersion: next.Version, Operation: "discard-previous", CandidateOrigin: "retained-previous", CurrentSlot: d.CurrentSlot, CandidateSlot: d.PreviousSlot, CurrentSHA: current.Descriptor.SHA256, CandidateSHA: previous.Descriptor.SHA256, CurrentUnitSHA: sum(unit), CandidateUnitSHA: sum(unit), SecurityVersion: d.SecurityVersion, ConfigSHA: d.ConfigSHA, CAHash: d.CAHash, SecurityDigest: d.SecurityDigest, CatalogRevision: old.CatalogRevision, CatalogDigest: old.CatalogDigest, OldPID: state.PID, OldProcessSHA: birth, ServiceUID: d.UID, ServiceGID: d.GID, CleanupDirectory: directory, CleanupFiles: files, Phase: "discard-planned", PublicationPreparation: publication}
	if e = h.Write(ctx, old.Version, j); e != nil {
		return out, e
	}
	out.OperationID = j.OperationID
	out.JournalVersion = j.Version
	out.Code = "previous_discard_planned"
	out.NextAction = "inspect_local_service"
	return executePreviousDiscard(ctx, d, raw, j, h, out)
}
func executePreviousDiscard(ctx context.Context, d deploymentV2, raw []byte, j upgradeJournal, h *upgradeJournalFiles, out Result) (Result, error) {
	steps := map[string]int{"discard-planned": 3, "discard-detached": 2, "discard-cleaning": 1}[j.Phase]
	if steps == 0 || !journalRoom(j, steps) || j.Operation != "discard-previous" {
		return out, ErrService
	}
	if e := checkDiscardCurrent(ctx, d, j); e != nil {
		return out, e
	}
	if j.Phase == "discard-planned" {
		next, e := discardDeployment(d, j)
		if e != nil {
			return out, e
		}
		nextRaw, _ := json.Marshal(next)
		if sum(raw) != j.PublicationPreparation.BeforeDeploymentSHA || sum(nextRaw) != j.PublicationPreparation.AfterDeploymentSHA {
			return out, ErrService
		}
		if _, absent, e := cleanupFacts(j, j.CandidateSlot); e != nil {
			return out, e
		} else if absent {
			return out, ErrService
		}
		if e = publicationHasNoTemps(d, j); e != nil {
			return out, e
		}
		r, e := fixedRoot(securityDir(d.InstanceID), 0750, 0, d.GID)
		if e != nil {
			return out, e
		}
		e = checkUpgradeSlotDirectory(r, j.PublicationPreparation.DeploymentDirectory)
		if e == nil {
			e = publishLayout(ctx, r, "deployment.json", j.OperationID, nextRaw, raw, 0600, 0, 0)
		}
		r.Close()
		if e != nil {
			return out, e
		}
		d = next
		if e = advanceJournal(ctx, h, &j, "discard-detached"); e != nil {
			return out, e
		}
	}
	if d.Version != j.TargetDeploymentVersion || d.PreviousSlot != "" {
		return out, ErrService
	}
	if e := checkDiscardCurrent(ctx, d, j); e != nil {
		return out, e
	}
	if j.Phase == "discard-detached" {
		if e := advanceJournal(ctx, h, &j, "discard-cleaning"); e != nil {
			return out, e
		}
	}
	if j.Phase != "discard-cleaning" || !journalAllowsCleanup(j) {
		return out, ErrService
	}
	if e := checkDiscardCurrent(ctx, d, j); e != nil {
		return out, e
	}
	if e := removeJournalCandidate(ctx, d, j); e != nil {
		return out, e
	}
	if e := checkDiscardCurrent(ctx, d, j); e != nil {
		return out, e
	}
	if _, absent, e := cleanupFacts(j, j.CandidateSlot); e != nil {
		return out, e
	} else if !absent {
		return out, ErrService
	}
	if e := advanceJournal(ctx, h, &j, "discarded"); e != nil {
		return out, e
	}
	return inspectV2Locked(ctx, d.InstanceID, h)
}
func removeJournalCandidate(ctx context.Context, d deploymentV2, j upgradeJournal) error {
	if !journalAllowsCleanup(j) {
		return ErrService
	}
	if e := ctx.Err(); e != nil {
		return journalFailed("cleanup_cancelled", e)
	}
	path := slotDir(d.InstanceID, j.CandidateSlot)
	if _, e := os.Lstat(path); errors.Is(e, os.ErrNotExist) {
		if e = syncDirectory(filepath.Dir(path)); e != nil {
			return journalFailed("cleanup_parent_sync_failed", e)
		}
		return nil
	} else if e != nil {
		return journalFailed("cleanup_path_unconfirmed", e)
	}
	r, e := fixedRoot(path, 0750, 0, d.GID)
	if e != nil {
		return e
	}
	defer r.Close()
	if len(j.CleanupFiles) == 0 {
		return removeEmptyUpgradeDirectory(ctx, r, j.CleanupDirectory)
	}
	return removeRemainingUpgradeFiles(r, j.CleanupDirectory, j.CleanupFiles)
}

// Active maintenance pins the captured process. A terminal tombstone permits a
// later explicitly authorized restart of that same current slot; it must not
// turn a completed discard into a permanent old-PID latch.
func discardProcessMatches(j upgradeJournal, state systemdFacts, birth string, oldGone bool) bool {
	if state.inactive() {
		return birth == "" && oldGone
	}
	if state.PID < 1 || !agentmeta.Digest(birth, 32) {
		return false
	}
	if state.PID == j.OldPID && birth == j.OldProcessSHA && !oldGone {
		return true
	}
	return j.Phase == "discarded" && oldGone && birth != j.OldProcessSHA
}
