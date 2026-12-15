//go:build linux && amd64

package edgeservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
	"github.com/google/uuid"
)

// Upgrade is the finite, fixed-root local executor. Nothing here is reachable
// from HTTP. The ordinary UID/root/Ubuntu gate precedes all host operations.
func Upgrade(parent context.Context, verb string, in UpgradeInput) (out Result, err error) {
	out = result(in.InstanceID)
	defer func() {
		if err != nil && out.Stage != "platform" {
			var failure *journalFailure
			if errors.As(err, &failure) {
				out.Code = failure.code
			}
		}
	}()
	if parent == nil || !validUpgradeInput(verb, in) {
		out.Code = "invalid_upgrade_request"
		return out, ErrService
	}
	if err := parent.Err(); err != nil {
		out.Code = "upgrade_cancelled"
		return out, journalFailed("cancelled", err)
	}
	if !supported() {
		return out, ErrUnsupported
	}
	limit := 15 * time.Second
	if verb == "status" {
		limit = 5 * time.Second
	}
	ctx, cancel := context.WithTimeout(parent, limit)
	defer cancel()
	unlock, err := lockInstance(in.InstanceID)
	if err != nil {
		out.Code = "service_operation_busy"
		return out, err
	}
	defer unlock()
	out.Stage = "upgrade"
	out.Code = "upgrade_status_required"
	out.NextAction = "inspect_local_service"
	if verb == "adopt" {
		return adoptLayout(ctx, in, out)
	}
	h, err := openUpgradeJournalLocked(in.InstanceID)
	if err != nil {
		return out, err
	}
	defer h.Close()
	if verb == "status" {
		return inspectV2Locked(ctx, in.InstanceID, h)
	}
	j, err := h.requireRecord()
	if err != nil {
		return out, err
	}
	d, raw, cfg, err := readDeploymentForJournal(in.InstanceID, j, verb == "recover")
	if err != nil {
		return out, err
	}
	out.Version = d.Version
	out.JournalVersion = j.Version
	out.OperationID = j.OperationID
	out.SlotID = d.CurrentSlot
	if d.Version != in.ExpectedVersion || j.Version != in.JournalVersion {
		return out, errJournalVersion
	}
	switch verb {
	case "stage", "rollback":
		if j.Phase != "adopted" && j.Phase != "candidate-started" && j.Phase != "cancelled" && j.Phase != "discarded" && !(verb == "rollback" && (j.Phase == "published" || j.Phase == "reloaded")) {
			return out, ErrService
		}
		return planBinaryChange(ctx, in, verb, d, raw, cfg, j, h, out)
	case "stage-resume":
		return resumePreparedStage(ctx, in, d, cfg, j, h, out)
	case "discard-previous":
		return planPreviousDiscard(ctx, in, d, raw, j, h, out)
	case "switch":
		if j.OperationID != in.OperationID || j.Operation == "adopt" {
			return out, ErrService
		}
		_, candidate, err := readSwitchSlots(d, j)
		if err != nil {
			return out, err
		}
		catalog, err := freshAcceptance(ctx, d, cfg, in, candidate.Descriptor)
		if err != nil {
			return upgradeTrustFailure(out, err)
		}
		if catalog.Revision() != j.CatalogRevision || catalog.Digest() != j.CatalogDigest {
			return out, ErrService
		}
		return switchBinary(ctx, d, raw, j, h, out)
	case "cancel-stage":
		if j.OperationID != in.OperationID {
			return out, ErrService
		}
		return cancelBinary(ctx, d, j, h, out)
	case "recover":
		if j.OperationID != in.OperationID {
			return out, ErrService
		}
		if j.Operation == "discard-previous" || j.Phase == "publication-next-cleaning" || j.Phase == "old-stopped" {
			return recoverMaintenance(ctx, in, d, raw, cfg, j, h, out)
		}
		if j.Phase == "stage-owned" {
			if j.StagePreparation == nil {
				return out, ErrService
			}
			expected := in
			expected.CatalogRevision = j.CatalogRevision
			expected.CatalogDigest = j.CatalogDigest
			if _, err = freshAcceptance(ctx, d, cfg, expected, j.StagePreparation.Descriptor); err != nil {
				return upgradeTrustFailure(out, err)
			}
			return sealPreparedStage(ctx, d, j, h, out)
		}
		if j.Phase == "legacy-cleaning" {
			return finishAdoption(ctx, d, j, h, out)
		}
		if j.Phase == "cancelling" {
			return cancelBinary(ctx, d, j, h, out)
		}
		if j.Phase == "reloaded" && j.Operation != "adopt" {
			out.Stage = "confirm_candidate_start"
			if !journalRoom(j, 1) {
				return out, errJournalVersion
			}
			decision, _, err := observeJournal(ctx, d, j)
			if err != nil {
				return out, err
			}
			if decision.NextAction != "explicit_confirm_candidate_started" {
				return out, ErrService
			}
			_, candidate, err := readSwitchSlots(d, j)
			if err != nil {
				return out, err
			}
			expect := in
			expect.CatalogRevision = j.CatalogRevision
			expect.CatalogDigest = j.CatalogDigest
			if _, err = freshAcceptance(ctx, d, cfg, expect, candidate.Descriptor); err != nil {
				return upgradeTrustFailure(out, err)
			}
			// The request is metadata confirmation after a new physical read, not
			// another systemctl start. No saved receipt stands in for fresh trust.
			decision, _, err = observeJournal(ctx, d, j)
			if err != nil {
				return out, err
			}
			if decision.NextAction != "explicit_confirm_candidate_started" {
				return out, ErrService
			}
			if err = advanceJournal(ctx, h, &j, "candidate-started"); err != nil {
				return out, err
			}
			return inspectV2Locked(ctx, d.InstanceID, h)
		}
		// No automatic replay of an uncertain stop, reload, start or partial
		// multi-file publication. An explicit switch may resume known phases.
		return out, ErrService
	}
	return out, ErrService
}
func advanceJournal(ctx context.Context, h *upgradeJournalFiles, j *upgradeJournal, phase string) error {
	next := *j
	next.Version++
	next.Phase = phase
	if err := h.Write(ctx, j.Version, next); err != nil {
		return err
	}
	*j = next
	return nil
}
func loadedCurrent(ctx context.Context, d deploymentV2) (slotV2, systemdFacts, string, error) {
	slot, err := readSlotV2(d.InstanceID, d.CurrentSlot, d.GID)
	if err != nil {
		return slot, systemdFacts{}, "", err
	}
	unit, err := readUnitBytes(d.InstanceID)
	want, _ := renderUpgradeUnit(d.InstanceID, d.CurrentSlot)
	if err != nil {
		return slot, systemdFacts{}, "", err
	}
	if !bytes.Equal(unit, want) {
		return slot, systemdFacts{}, "", journalFailed("unit_bytes_changed", nil)
	}
	s, err := readSystemd(ctx, d.InstanceID)
	if err != nil {
		return slot, s, "", err
	}
	if s.ReloadPending {
		return slot, s, "", journalFailed("reload_pending", nil)
	}
	if !s.execMatches(d.InstanceID, d.CurrentSlot, true) {
		return slot, s, "", journalFailed("loaded_exec_rejected", nil)
	}
	if s.inactive() {
		return slot, s, "", nil
	}
	birth, err := inspectRunning(s, d.InstanceID, d.CurrentSlot, d.UID, d.GID)
	return slot, s, birth, err
}
func freshAcceptance(ctx context.Context, d deploymentV2, cfg edge.Config, in UpgradeInput, want agentartifact.Descriptor) (*edge.CatalogObservation, error) {
	credential, err := currentCredential(d.InstanceID, d, cfg)
	if err != nil {
		return nil, err
	}
	observed, err := edge.ReadCatalog(ctx, cfg)
	if err != nil {
		return nil, err
	}
	if observed.AgentID() != d.InstanceID || observed.Generation() != credential.Generation || in.CatalogRevision > 0 && (observed.Revision() != in.CatalogRevision || observed.Digest() != in.CatalogDigest) {
		return nil, ErrService
	}
	for _, descriptor := range observed.Descriptors() {
		if descriptor == want {
			return observed, nil
		}
	}
	return nil, ErrService
}
func upgradeTrustFailure(out Result, err error) (Result, error) {
	out.Code = "upgrade_catalog_unavailable"
	out.NextAction = "inspect_current_control_catalogue"
	if errors.Is(err, edge.ErrCatalogNotConfigured) {
		out.Code = "upgrade_catalog_not_configured"
	}
	return out, journalFailed(out.Code, err)
}
func baseSlots(id string) ([]string, error) {
	r, err := fixedRoot("/opt/starteredge/"+id, 0755, 0, 0)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	dir, err := r.Open(".")
	if err != nil {
		return nil, ErrService
	}
	defer dir.Close()
	entries, err := dir.ReadDir(3)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, ErrService
	}
	if len(entries) > 2 {
		return nil, ErrService
	}
	var slots []string
	for _, e := range entries {
		if !e.IsDir() || e.Type()&os.ModeSymlink != 0 || !agentmeta.CanonicalUUID(e.Name()) {
			return nil, ErrService
		}
		slots = append(slots, e.Name())
	}
	return slots, nil
}
func writeBinarySlot(ctx context.Context, s slotV2, gid uint32, bundle *agentartifact.Bundle) error {
	if !s.valid() || bundle == nil || bundle.Descriptor() != s.Descriptor {
		return ErrService
	}
	slots, err := baseSlots(s.InstanceID)
	if err != nil {
		return err
	}
	if len(slots) != 1 || slots[0] == s.SlotID {
		return ErrService
	}
	path := slotDir(s.InstanceID, s.SlotID)
	if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
		return ErrService
	}
	if err = ensureDir(path, 0750, 0, int(gid)); err != nil {
		return err
	}
	marker, _ := json.Marshal(markerV2{"starter-edge-preparation/v2", s.InstanceID, s.SlotID, s.OperationID})
	record, _ := json.Marshal(s)
	if err = writeNew(path+"/preparation.json", bytes.NewReader(marker), 0600, 0, 0); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return journalFailed("slot_cancelled", err)
	}
	if err = writeNew(path+"/starteredge", bundle.Open(), 0755, 0, int(gid)); err != nil {
		return err
	}
	if err = writeNew(path+"/slot.json", bytes.NewReader(record), 0600, 0, 0); err != nil {
		return err
	}
	if syncDirectory(path) != nil || syncDirectory(filepath.Dir(path)) != nil {
		return ErrService
	}
	_, err = readSlotV2(s.InstanceID, s.SlotID, gid)
	return err
}
func planBinaryChange(ctx context.Context, in UpgradeInput, verb string, d deploymentV2, raw []byte, cfg edge.Config, old upgradeJournal, h *upgradeJournalFiles, out Result) (Result, error) {
	steps := 5
	if verb == "stage" {
		steps = 7
	}
	if !journalRoom(old, steps) || old.OperationID == in.OperationID {
		return out, ErrService
	}
	if _, _, err := observeJournal(ctx, d, old); err != nil {
		return out, err
	}
	out.Stage = "stage_validate"
	current, state, birth, err := loadedCurrent(ctx, d)
	if err != nil {
		// A failed candidate after publication/reload can be explicitly rolled
		// back only with known inactive physical state, never a guessed PID.
		if verb != "rollback" || old.Phase != "published" && old.Phase != "reloaded" {
			return out, err
		}
		current, err = readSlotV2(d.InstanceID, d.CurrentSlot, d.GID)
		if err != nil {
			return out, err
		}
		state, err = readSystemd(ctx, d.InstanceID)
		if err != nil {
			return out, err
		}
		if !state.inactive() || !processGone(old.OldPID, old.OldProcessSHA) {
			return out, ErrService
		}
	}
	if d.Version == math.MaxInt64 {
		return out, ErrService
	}
	var candidate slotV2
	var catalog *edge.CatalogObservation
	var stageBundle *agentartifact.Bundle
	if verb == "stage" {
		slots, err := baseSlots(d.InstanceID)
		if err != nil {
			return out, err
		}
		if d.PreviousSlot != "" || len(slots) != 1 || slots[0] != d.CurrentSlot {
			out.Code = "retained_slot_requires_review"
			return out, ErrService
		}
		credential, err := currentCredential(d.InstanceID, d, cfg)
		if err != nil {
			return out, err
		}
		out.Stage = "stage_catalog"
		catalog, err = edge.ReadCatalog(ctx, cfg)
		if err != nil {
			return upgradeTrustFailure(out, err)
		}
		if catalog.AgentID() != d.InstanceID || catalog.Generation() != credential.Generation || catalog.Revision() != in.CatalogRevision || catalog.Digest() != in.CatalogDigest {
			return out, ErrService
		}
		if catalog.Revision() < old.CatalogRevision || catalog.Revision() == old.CatalogRevision && catalog.Digest() != old.CatalogDigest {
			return out, ErrService
		}
		var selected agentartifact.Descriptor
		for _, descriptor := range catalog.Descriptors() {
			if descriptor.Info.BuildID == in.BuildID && descriptor.SHA256 == in.BinarySHA256 {
				selected = descriptor
			}
		}
		if !selected.Info.Valid() || selected.SHA256 == current.Descriptor.SHA256 {
			return out, ErrService
		}
		if err := closedCandidateBundle(in.BundleDirectory); err != nil {
			return out, err
		}
		out.Stage = "stage_bundle"
		bundle, err := agentartifact.Load(in.BundleDirectory, selected.Info)
		if err != nil {
			return out, err
		}
		if bundle.Descriptor() != selected {
			return out, ErrService
		}
		candidate = slotV2{Format: "starter-edge-slot/v2", InstanceID: d.InstanceID, SlotID: uuid.NewString(), OperationID: in.OperationID, Descriptor: selected}
		stageBundle = bundle
	} else {
		if d.PreviousSlot == "" {
			return out, ErrService
		}
		candidate, err = readSlotV2(d.InstanceID, d.PreviousSlot, d.GID)
		if err != nil {
			return out, err
		}
		catalog, err = freshAcceptance(ctx, d, cfg, in, candidate.Descriptor)
		if err != nil {
			return upgradeTrustFailure(out, err)
		}
	}
	unit, _ := renderUpgradeUnit(d.InstanceID, d.CurrentSlot)
	nextUnit, _ := renderUpgradeUnit(d.InstanceID, candidate.SlotID)
	j := upgradeJournal{Format: journalFormat, InstanceID: d.InstanceID, OperationID: in.OperationID, Version: old.Version + 1, ExpectedDeploymentVersion: d.Version, TargetDeploymentVersion: d.Version + 1, Operation: "upgrade", CandidateOrigin: "new-slot", CurrentSlot: d.CurrentSlot, CandidateSlot: candidate.SlotID, CurrentSHA: current.Descriptor.SHA256, CandidateSHA: candidate.Descriptor.SHA256, CurrentUnitSHA: sum(unit), CandidateUnitSHA: sum(nextUnit), SecurityVersion: d.SecurityVersion, ConfigSHA: d.ConfigSHA, CAHash: d.CAHash, SecurityDigest: d.SecurityDigest, CatalogRevision: catalog.Revision(), CatalogDigest: catalog.Digest(), OldPID: state.PID, OldProcessSHA: birth, ServiceUID: d.UID, ServiceGID: d.GID, Phase: "staged"}
	if verb == "rollback" {
		j.Operation = "rollback"
		j.CandidateOrigin = "previous-slot"
	} else {
		j.StagePreparation, err = stagePreparation(candidate)
		if err != nil {
			return out, err
		}
		j.Phase = "stage-planned"
	}
	target := d
	target.Version++
	target.CurrentSlot = candidate.SlotID
	target.PreviousSlot = d.CurrentSlot
	targetRaw, _ := json.Marshal(target)
	j.PublicationPreparation, err = preparePublication(d, raw, targetRaw)
	if err != nil {
		return out, err
	}
	out.Stage = "stage_journal"
	if err = h.Write(ctx, old.Version, j); err != nil {
		return out, err
	}
	out.JournalVersion = j.Version
	out.OperationID = j.OperationID
	out.Code = "upgrade_staged"
	out.NextAction = "explicit_switch_or_cancel_stage"
	if verb == "rollback" {
		return switchBinary(ctx, d, raw, j, h, out)
	}
	out.Code = "candidate_preparation_incomplete"
	out.NextAction = "inspect_local_service"
	return fillPreparedStage(ctx, d, j, h, stageBundle, out)
}
func safetyMatches(d deploymentV2, j upgradeJournal) bool {
	return d.InstanceID == j.InstanceID && d.UID == j.ServiceUID && d.GID == j.ServiceGID && d.SecurityVersion == j.SecurityVersion && d.ConfigSHA == j.ConfigSHA && d.CAHash == j.CAHash && d.SecurityDigest == j.SecurityDigest
}

// Both slots and the on-disk unit are revalidated before fresh trust and every
// switch effect. The fixed-root readers retain their complete descriptor/hash
// checks; catalogue acceptance alone does not establish this operation's pin.
func readSwitchSlots(d deploymentV2, j upgradeJournal) (slotV2, slotV2, error) {
	current, err := readSlotV2(d.InstanceID, j.CurrentSlot, d.GID)
	if err != nil {
		return slotV2{}, slotV2{}, err
	}
	candidate, err := readSlotV2(d.InstanceID, j.CandidateSlot, d.GID)
	if err != nil {
		return slotV2{}, slotV2{}, err
	}
	if err = checkSwitchSlotValues(d, j, current, candidate); err != nil {
		return slotV2{}, slotV2{}, err
	}
	unit, err := readUnitBytes(d.InstanceID)
	if err != nil {
		return slotV2{}, slotV2{}, err
	}
	expectedSHA := j.CurrentUnitSHA
	if d.CurrentSlot == j.CandidateSlot {
		expectedSHA = j.CandidateUnitSHA
	}
	if sum(unit) != expectedSHA {
		return slotV2{}, slotV2{}, ErrService
	}
	return current, candidate, nil
}

func loadedSwitchCurrent(ctx context.Context, d deploymentV2, j upgradeJournal) (systemdFacts, string, error) {
	current, candidate, err := readSwitchSlots(d, j)
	if err != nil {
		return systemdFacts{}, "", err
	}
	actual, state, birth, err := loadedCurrent(ctx, d)
	if err != nil {
		return state, birth, err
	}
	expected := current
	if d.CurrentSlot == j.CandidateSlot {
		expected = candidate
	}
	if actual != expected {
		return state, birth, ErrService
	}
	return state, birth, nil
}
func switchBinary(ctx context.Context, d deploymentV2, raw []byte, j upgradeJournal, h *upgradeJournalFiles, out Result) (Result, error) {
	index := phaseIndex(j.Operation, j.Phase)
	if index < 1 || index > 5 || !journalRoom(j, 5-index) {
		return out, errJournalVersion
	}
	if !safetyMatches(d, j) || j.Operation == "adopt" {
		return out, ErrService
	}
	if j.Phase == "staged" {
		if j.PublicationPreparation != nil {
			if e := publicationHasNoTemps(d, j); e != nil {
				return out, e
			}
		}
		out.Stage = "switch_stop"
		s, birth, err := loadedSwitchCurrent(ctx, d, j)
		if err != nil {
			return out, err
		}
		if d.CurrentSlot != j.CurrentSlot || d.Version != j.ExpectedDeploymentVersion {
			return out, ErrService
		}
		if !s.inactive() && (s.PID != j.OldPID || birth != j.OldProcessSHA) {
			return out, ErrService
		}
		if !s.inactive() {
			if err = systemctl(ctx, "stop", "--", unitName(d.InstanceID)); err != nil {
				return out, journalFailed("old_stop_unknown", err)
			}
		}
		s, err = readSystemd(ctx, d.InstanceID)
		if err != nil {
			return out, err
		}
		if !s.inactive() || s.ReloadPending || !s.execMatches(d.InstanceID, j.CurrentSlot, true) || !processGone(j.OldPID, j.OldProcessSHA) {
			return out, ErrService
		}
		if err = advanceJournal(ctx, h, &j, "old-stopped"); err != nil {
			return out, err
		}
	}
	if j.Phase == "old-stopped" {
		if j.PublicationPreparation != nil {
			if e := publicationHasNoTemps(d, j); e != nil {
				return out, e
			}
		}
		out.Stage = "switch_publish"
		s, _, err := loadedSwitchCurrent(ctx, d, j)
		if err != nil {
			return out, err
		}
		if !s.inactive() || d.Version != j.ExpectedDeploymentVersion || d.CurrentSlot != j.CurrentSlot || !processGone(j.OldPID, j.OldProcessSHA) {
			return out, ErrService
		}
		next, err := switchedDeployment(d, j)
		if err != nil {
			return out, err
		}
		nextRaw, _ := json.Marshal(next)
		oldUnit, _ := renderUpgradeUnit(d.InstanceID, j.CurrentSlot)
		newUnit, _ := renderUpgradeUnit(d.InstanceID, j.CandidateSlot)
		if err = publishPair(ctx, d.InstanceID, j.OperationID, newUnit, oldUnit, nextRaw, raw); err != nil {
			return out, err
		}
		d = next
		raw = nextRaw
		if err = advanceJournal(ctx, h, &j, "published"); err != nil {
			return out, err
		}
	}
	if j.Phase == "published" {
		out.Stage = "switch_reload"
		if _, _, err := readSwitchSlots(d, j); err != nil {
			return out, err
		}
		if d.Version != j.TargetDeploymentVersion || d.CurrentSlot != j.CandidateSlot {
			return out, ErrService
		}
		s, err := readSystemd(ctx, d.InstanceID)
		if err != nil {
			return out, err
		}
		if !s.inactive() || !processGone(j.OldPID, j.OldProcessSHA) {
			return out, ErrService
		}
		if !s.execMatches(d.InstanceID, j.CandidateSlot, true) || s.ReloadPending {
			if !s.execMatches(d.InstanceID, j.CurrentSlot, true) || !s.ReloadPending {
				return out, ErrService
			}
			if err = systemctl(ctx, "daemon-reload"); err != nil {
				return out, journalFailed("reload_unknown", err)
			}
		}
		s, err = readSystemd(ctx, d.InstanceID)
		if err != nil {
			return out, err
		}
		if !s.inactive() || s.ReloadPending || !s.execMatches(d.InstanceID, j.CandidateSlot, true) {
			return out, ErrService
		}
		if err = advanceJournal(ctx, h, &j, "reloaded"); err != nil {
			return out, err
		}
	}
	if j.Phase == "reloaded" {
		out.Stage = "switch_start"
		s, _, err := loadedSwitchCurrent(ctx, d, j)
		if err != nil {
			return out, err
		}
		if !s.inactive() || !processGone(j.OldPID, j.OldProcessSHA) {
			return out, ErrService
		}
		if err = systemctl(ctx, "start", "--", unitName(d.InstanceID)); err != nil {
			return out, journalFailed("candidate_start_unknown", err)
		}
		s, birth, err := loadedSwitchCurrent(ctx, d, j)
		if err != nil {
			return out, err
		}
		if s.inactive() || birth == j.OldProcessSHA || !processGone(j.OldPID, j.OldProcessSHA) {
			return out, ErrService
		}
		if err = advanceJournal(ctx, h, &j, "candidate-started"); err != nil {
			return out, err
		}
	}
	if j.Phase != "candidate-started" {
		return out, ErrService
	}
	return inspectV2Locked(ctx, d.InstanceID, h)
}
func publishPair(ctx context.Context, id, operation string, unit, oldUnit, record, oldRecord []byte) error {
	var d deploymentV2
	if httpinput.Decode(record, &d) != nil || !d.valid() {
		return ErrService
	}
	r, err := fixedRoot("/etc/systemd/system", 0755, 0, 0)
	if err != nil {
		return err
	}
	err = publishLayout(ctx, r, unitName(id), operation, unit, oldUnit, 0644, 0, 0)
	r.Close()
	if err != nil {
		return err
	}
	r, err = fixedRoot(securityDir(id), 0750, 0, d.GID)
	if err != nil {
		return err
	}
	defer r.Close()
	return publishLayout(ctx, r, "deployment.json", operation, record, oldRecord, 0600, 0, 0)
}
