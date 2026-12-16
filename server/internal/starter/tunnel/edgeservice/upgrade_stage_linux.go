//go:build linux && amd64

package edgeservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
)

func stagePreparation(s slotV2) (*upgradeStagePreparation, error) {
	if !s.valid() {
		return nil, ErrService
	}
	record, err := json.Marshal(s)
	if err != nil {
		return nil, ErrService
	}
	marker, _ := json.Marshal(markerV2{"starter-edge-preparation/v2", s.InstanceID, s.SlotID, s.OperationID})
	return &upgradeStagePreparation{s.Descriptor, sum(record), sum(marker)}, nil
}
func stageExpectedFiles(j upgradeJournal) ([]upgradeFileProof, []byte, []byte, error) {
	p := j.StagePreparation
	if p == nil || !j.validPreparation() {
		return nil, nil, nil, ErrService
	}
	s := slotV2{"starter-edge-slot/v2", j.InstanceID, j.CandidateSlot, j.OperationID, p.Descriptor}
	record, _ := json.Marshal(s)
	marker, _ := json.Marshal(markerV2{"starter-edge-preparation/v2", j.InstanceID, j.CandidateSlot, j.OperationID})
	if sum(record) != p.SlotRecordSHA || sum(marker) != p.MarkerSHA {
		return nil, nil, nil, ErrService
	}
	return []upgradeFileProof{{Name: "starteredge", SHA256: j.CandidateSHA, Size: p.Descriptor.Size, Mode: 0755, GID: j.ServiceGID}, {Name: "slot.json", SHA256: p.SlotRecordSHA, Size: int64(len(record)), Mode: 0600}, {Name: "preparation.json", SHA256: p.MarkerSHA, Size: int64(len(marker)), Mode: 0600}}, record, marker, nil
}
func directoryProof(root *os.Root) (upgradeDirectoryProof, error) {
	st, e := root.Stat(".")
	if e != nil {
		return upgradeDirectoryProof{}, journalFailed("preparation_directory_unconfirmed", e)
	}
	id, ok := journalIdentity(st)
	if !ok || !st.IsDir() {
		return upgradeDirectoryProof{}, ErrService
	}
	p := upgradeDirectoryProof{id.device, id.inode, id.uid, id.gid, uint32(st.Mode().Perm())}
	return p, checkUpgradeSlotDirectory(root, p)
}
func preparePublication(d deploymentV2, before, after []byte) (*upgradePublicationPreparation, error) {
	unit, e := fixedRoot("/etc/systemd/system", 0755, 0, 0)
	if e != nil {
		return nil, e
	}
	defer unit.Close()
	u, e := directoryProof(unit)
	if e != nil {
		return nil, e
	}
	security, e := fixedRoot(securityDir(d.InstanceID), 0750, 0, d.GID)
	if e != nil {
		return nil, e
	}
	defer security.Close()
	s, e := directoryProof(security)
	if e != nil {
		return nil, e
	}
	oldSHA := ""
	if before != nil {
		oldSHA = sum(before)
	}
	return &upgradePublicationPreparation{u, s, oldSHA, sum(after)}, nil
}
func checkStageCurrent(ctx context.Context, d deploymentV2, j upgradeJournal) error {
	actual, _, _, readErr := readDeploymentV2(d.InstanceID)
	if readErr != nil {
		return readErr
	}
	if actual != d {
		return ErrService
	}
	if !safetyMatches(d, j) || d.Version != j.ExpectedDeploymentVersion || d.CurrentSlot != j.CurrentSlot || d.PreviousSlot != "" {
		return ErrService
	}
	current, state, birth, e := loadedCurrent(ctx, d)
	if e != nil {
		return e
	}
	if !journalSlotMatches(j, current, false) || !state.inactive() && (state.PID != j.OldPID || birth != j.OldProcessSHA) || state.inactive() && !processGone(j.OldPID, j.OldProcessSHA) {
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
func observedStagePrefix(d deploymentV2, j upgradeJournal) ([]upgradeFileProof, bool, bool, error) {
	if j.StagePreparation == nil {
		return nil, false, false, ErrService
	}
	path := slotDir(d.InstanceID, j.CandidateSlot)
	if _, e := os.Lstat(path); errors.Is(e, os.ErrNotExist) {
		if j.Phase == "stage-planned" || j.Phase == "cancelled" {
			return nil, false, true, nil
		}
		return nil, false, false, ErrService
	} else if e != nil {
		return nil, false, false, journalFailed("preparation_path_unconfirmed", e)
	}
	if j.CleanupDirectory.Inode == 0 {
		return nil, false, false, journalFailed("preparation_directory_identity_missing", nil)
	}
	root, e := fixedRoot(path, 0750, 0, d.GID)
	if e != nil {
		return nil, false, false, e
	}
	defer root.Close()
	expected, _, _, e := stageExpectedFiles(j)
	if e != nil {
		return nil, false, false, e
	}
	proofs, complete, e := captureUpgradePreparation(root, j.CleanupDirectory, expected)
	return proofs, complete, false, e
}
func sealPreparedStage(ctx context.Context, d deploymentV2, j upgradeJournal, h *upgradeJournalFiles, out Result) (Result, error) {
	if j.Phase != "stage-owned" || !journalRoom(j, 1) {
		return out, ErrService
	}
	if e := checkStageCurrent(ctx, d, j); e != nil {
		return out, e
	}
	proofs, complete, _, e := observedStagePrefix(d, j)
	if e != nil {
		return out, e
	}
	if !complete {
		return out, ErrService
	}
	next := j
	next.Version++
	next.Phase = "staged"
	next.CleanupFiles = proofs
	if e = h.Write(ctx, j.Version, next); e != nil {
		return out, e
	}
	out.JournalVersion = next.Version
	out.OperationID = next.OperationID
	out.PreparedSlots = []string{next.CandidateSlot}
	out.Code = "upgrade_staged"
	out.NextAction = "explicit_switch_or_cancel_stage"
	return out, nil
}
func fillPreparedStage(ctx context.Context, d deploymentV2, j upgradeJournal, h *upgradeJournalFiles, bundle *agentartifact.Bundle, out Result) (Result, error) {
	steps := 1
	if j.Phase == "stage-planned" {
		steps = 2
	}
	if j.StagePreparation == nil || bundle == nil || preparedDescriptorMatches(j, bundle.Descriptor()) != nil || j.Phase != "stage-planned" && j.Phase != "stage-owned" || !journalRoom(j, steps) {
		return out, ErrService
	}
	if e := checkStageCurrent(ctx, d, j); e != nil {
		return out, e
	}
	path := slotDir(d.InstanceID, j.CandidateSlot)
	out.PreparedSlots = []string{j.CandidateSlot}
	if j.Phase == "stage-planned" {
		if _, e := os.Lstat(path); !errors.Is(e, os.ErrNotExist) {
			return out, ErrService
		}
		if e := ensureDir(path, 0750, 0, int(d.GID)); e != nil {
			return out, e
		}
		root, e := fixedRoot(path, 0750, 0, d.GID)
		if e != nil {
			return out, e
		}
		proof, e := directoryProof(root)
		root.Close()
		if e != nil {
			return out, e
		}
		if e = syncDirectory(path); e != nil {
			return out, journalFailed("preparation_sync_failed", e)
		}
		if e = syncDirectory(filepath.Dir(path)); e != nil {
			return out, journalFailed("preparation_parent_sync_failed", e)
		}
		next := j
		next.Version++
		next.Phase = "stage-owned"
		next.CleanupDirectory = proof
		if e = h.Write(ctx, j.Version, next); e != nil {
			return out, e
		}
		j = next
		out.JournalVersion = j.Version
	}
	proofs, _, _, e := observedStagePrefix(d, j)
	if e != nil {
		return out, e
	}
	present := map[string]bool{}
	for _, p := range proofs {
		present[p.Name] = true
	}
	_, record, marker, e := stageExpectedFiles(j)
	if e != nil {
		return out, e
	}
	for _, name := range []string{"preparation.json", "starteredge", "slot.json"} {
		if present[name] {
			continue
		}
		if e = ctx.Err(); e != nil {
			return out, journalFailed("preparation_cancelled", e)
		}
		if e = checkStageCurrent(ctx, d, j); e != nil {
			return out, e
		}
		if _, _, _, e = observedStagePrefix(d, j); e != nil {
			return out, e
		}
		mode, uid, gid := os.FileMode(0600), 0, 0
		switch name {
		case "preparation.json":
			e = writeNew(path+"/"+name, bytes.NewReader(marker), mode, uid, gid)
		case "slot.json":
			e = writeNew(path+"/"+name, bytes.NewReader(record), mode, uid, gid)
		case "starteredge":
			e = writeNew(path+"/"+name, bundle.Open(), 0755, 0, int(d.GID))
		}
		if e != nil {
			return out, e
		}
	}
	if e = syncDirectory(path); e != nil {
		return out, journalFailed("preparation_sync_failed", e)
	}
	if e = syncDirectory(filepath.Dir(path)); e != nil {
		return out, journalFailed("preparation_sync_failed", e)
	}
	return sealPreparedStage(ctx, d, j, h, out)
}
func resumePreparedStage(ctx context.Context, in UpgradeInput, d deploymentV2, cfg edge.Config, j upgradeJournal, h *upgradeJournalFiles, out Result) (Result, error) {
	if j.OperationID != in.OperationID || j.StagePreparation == nil || j.Phase != "stage-planned" && j.Phase != "stage-owned" || in.BinarySHA256 != "" && in.BinarySHA256 != j.CandidateSHA {
		return out, ErrService
	}
	if e := checkStageCurrent(ctx, d, j); e != nil {
		return out, e
	}
	if e := closedCandidateBundle(in.BundleDirectory); e != nil {
		return out, e
	}
	bundle, e := agentartifact.Load(in.BundleDirectory, j.StagePreparation.Descriptor.Info)
	if e != nil {
		return out, e
	}
	if preparedDescriptorMatches(j, bundle.Descriptor()) != nil {
		return out, ErrService
	}
	expected := in
	expected.CatalogRevision = j.CatalogRevision
	expected.CatalogDigest = j.CatalogDigest
	if _, e = freshAcceptance(ctx, d, cfg, expected, j.StagePreparation.Descriptor); e != nil {
		return upgradeTrustFailure(out, e)
	}
	return fillPreparedStage(ctx, d, j, h, bundle, out)
}

// The original sealed complete descriptor, not new caller metadata, is the
// sole expected identity after agentartifact.Load has verified source bytes.
func preparedDescriptorMatches(j upgradeJournal, actual agentartifact.Descriptor) error {
	if j.StagePreparation == nil || !j.validPreparation() || actual != j.StagePreparation.Descriptor {
		return ErrService
	}
	return nil
}
