//go:build linux && amd64

package edgeservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
	"github.com/google/uuid"
)

func adoptLayout(ctx context.Context, in UpgradeInput, out Result) (Result, error) {
	out.Stage = "adopt_validate_v1"
	// Initial adoption is explicit and inactive. Existing or partial namespaces
	// are never overwritten/replanned by repeating this command.
	if _, err := os.Lstat(securityDir(in.InstanceID)); !errors.Is(err, os.ErrNotExist) {
		return out, ErrService
	}
	old, err := currentRecord(in.InstanceID)
	if err != nil || old.Version != in.ExpectedVersion || old.Version == math.MaxInt64 || old.UID < 1 || old.GID < 1 || uint64(old.UID) > math.MaxUint32 || uint64(old.GID) > math.MaxUint32 || old.Descriptor.SHA256 != in.BinarySHA256 {
		return out, ErrService
	}
	uid, gid := uint32(old.UID), uint32(old.GID)
	if verifyAccount(in.InstanceID, uid, gid) != nil {
		return out, ErrService
	}
	slots, err := baseSlots(in.InstanceID)
	if err != nil {
		return out, err
	}
	if len(slots) != 1 || slots[0] != old.SlotID {
		out.Code = "retained_slot_requires_review"
		return out, ErrService
	}
	state, err := readSystemd(ctx, in.InstanceID)
	if err != nil {
		return out, err
	}
	if !state.inactive() || state.ReloadPending || !state.execMatches(in.InstanceID, old.SlotID, false) {
		out.Code = "stop_service_before_layout_adoption"
		return out, ErrService
	}
	legacy, err := fixedRoot(slotDir(in.InstanceID, old.SlotID), 0750, 0, gid)
	if err != nil {
		return out, err
	}
	defer legacy.Close()
	if err := closedLayout(legacy, map[string]bool{"starteredge": false, "edge.json": false, "control-ca.pem": false, "service.json": false, "preparation.json": false}); err != nil {
		return out, err
	}
	marker, err := strictFile(legacy, "preparation.json", 2048, 0600, 0, 0)
	var preparation preparationRecord
	if err != nil {
		return out, err
	}
	if strictJSON(marker, &preparation) != nil || preparation != (preparationRecord{"starter-edge-preparation/v1", in.InstanceID, old.SlotID}) {
		return out, ErrService
	}
	config, err := strictFile(legacy, "edge.json", 32768, 0640, 0, gid)
	if err != nil {
		return out, err
	}
	if sum(config) != old.ConfigSHA {
		return out, ErrService
	}
	cfg, err := edge.ParseConfig(config)
	if err != nil || cfg.CAFile != slotDir(in.InstanceID, old.SlotID)+"/control-ca.pem" || filepath.Dir(cfg.CredentialFile) != stateDir(in.InstanceID) || !validCredentialName(filepath.Base(cfg.CredentialFile)) {
		return out, ErrService
	}
	ca, err := strictFile(legacy, "control-ca.pem", 1<<20, 0640, 0, gid)
	if err != nil {
		return out, err
	}
	if sum(ca) != old.CAHash {
		return out, ErrService
	}
	d, nextConfig, encodedConfig, err := adoptedDeployment(old, cfg, ca, uuid.NewString())
	if err != nil {
		return out, err
	}
	f, err := legacy.Open("starteredge")
	if err != nil {
		return out, ErrService
	}
	bundle, err := agentartifact.FromExecutable(f, old.Descriptor.Info, old.Descriptor.SHA256)
	closeErr := f.Close()
	if err != nil || closeErr != nil || bundle.Descriptor() != old.Descriptor {
		return out, ErrService
	}
	if _, err = currentCredential(d.InstanceID, d, cfg); err != nil {
		return out, err
	}
	oldUnit, err := readUnitBytes(in.InstanceID)
	if err != nil {
		return out, err
	}
	if sum(oldUnit) != old.UnitSHA {
		return out, ErrService
	}
	nextUnit, _ := renderUpgradeUnit(in.InstanceID, d.CurrentSlot)
	directory, proofs, err := slotProof(legacy, []string{"starteredge", "edge.json", "control-ca.pem", "service.json", "preparation.json"})
	if err != nil {
		return out, err
	}
	j := upgradeJournal{Format: journalFormat, InstanceID: in.InstanceID, OperationID: in.OperationID, Version: 1, ExpectedDeploymentVersion: old.Version, TargetDeploymentVersion: d.Version, Operation: "adopt", CandidateOrigin: "adopt-copy", CurrentSlot: old.SlotID, CandidateSlot: d.CurrentSlot, CurrentSHA: old.Descriptor.SHA256, CandidateSHA: old.Descriptor.SHA256, CurrentUnitSHA: old.UnitSHA, CandidateUnitSHA: sum(nextUnit), SecurityVersion: d.SecurityVersion, ConfigSHA: d.ConfigSHA, LegacyConfigSHA: sum(config), CAHash: d.CAHash, SecurityDigest: d.SecurityDigest, ServiceUID: uid, ServiceGID: gid, CleanupDirectory: directory, CleanupFiles: proofs, Phase: "adopt-planned"}
	if !j.valid() {
		return out, ErrService
	}
	if ensureDir(securityDir(in.InstanceID), 0750, 0, int(gid)) != nil || ensureDir(securityDir(in.InstanceID)+"/journal", 0700, 0, 0) != nil {
		return out, ErrService
	}
	h, err := openUpgradeJournalLocked(in.InstanceID)
	if err != nil {
		return out, err
	}
	defer h.Close()
	if err = h.Write(ctx, 0, j); err != nil {
		return out, err
	}
	out.OperationID = j.OperationID
	out.JournalVersion = j.Version
	out.Version = old.Version
	out.SlotID = old.SlotID
	out.PreparedSlots = []string{d.CurrentSlot}
	out.Stage = "adopt_copy_binary"
	slot := slotV2{Format: "starter-edge-slot/v2", InstanceID: d.InstanceID, SlotID: d.CurrentSlot, OperationID: in.OperationID, Descriptor: old.Descriptor}
	if err = writeBinarySlot(ctx, slot, gid, bundle); err != nil {
		return out, err
	}
	if err = advanceJournal(ctx, h, &j, "adopt-slot-copied"); err != nil {
		return out, err
	}
	out.Stage = "adopt_copy_security"
	if err = writeNew(nextConfig.CAFile, bytes.NewReader(ca), 0640, 0, int(gid)); err != nil {
		return out, err
	}
	if err = writeNew(securityDir(d.InstanceID)+"/edge.json", bytes.NewReader(encodedConfig), 0640, 0, int(gid)); err != nil {
		return out, err
	}
	if syncDirectory(securityDir(d.InstanceID)) != nil {
		return out, ErrService
	}
	if err = advanceJournal(ctx, h, &j, "adopt-security-copied"); err != nil {
		return out, err
	}
	// Recheck all known old files and actual inactive loaded state before either
	// publication. A mixed unit/record is not treated as either valid layout.
	if _, err = remainingUpgradeFiles(legacy, j.CleanupDirectory, j.CleanupFiles); err != nil {
		return out, err
	}
	state, err = readSystemd(ctx, d.InstanceID)
	if err != nil {
		return out, err
	}
	if !state.inactive() || state.ReloadPending || !state.execMatches(d.InstanceID, old.SlotID, false) {
		return out, ErrService
	}
	raw, _ := json.Marshal(d)
	out.Stage = "adopt_publish"
	if err = publishPair(ctx, d.InstanceID, j.OperationID, nextUnit, oldUnit, raw, nil); err != nil {
		return out, err
	}
	if err = advanceJournal(ctx, h, &j, "adopt-published"); err != nil {
		return out, err
	}
	out.Stage = "adopt_reload"
	if err = systemctl(ctx, "daemon-reload"); err != nil {
		return out, journalFailed("adopt_reload_unknown", err)
	}
	state, err = readSystemd(ctx, d.InstanceID)
	if err != nil {
		return out, err
	}
	if !state.inactive() || state.ReloadPending || !state.execMatches(d.InstanceID, d.CurrentSlot, true) {
		return out, ErrService
	}
	if err = advanceJournal(ctx, h, &j, "adopt-reloaded"); err != nil {
		return out, err
	}
	if err = advanceJournal(ctx, h, &j, "legacy-cleaning"); err != nil {
		return out, err
	}
	return finishAdoption(ctx, d, j, h, out)
}
func finishAdoption(ctx context.Context, d deploymentV2, j upgradeJournal, h *upgradeJournalFiles, out Result) (Result, error) {
	out.Stage = "adopt_cleanup_legacy"
	if j.Operation != "adopt" || j.Phase != "legacy-cleaning" || !journalAllowsCleanup(j) || !safetyMatches(d, j) {
		return out, ErrService
	}
	if _, _, err := observeJournal(ctx, d, j); err != nil {
		return out, err
	}
	path := slotDir(d.InstanceID, j.CurrentSlot)
	if _, err := os.Lstat(path); err == nil {
		r, err := fixedRoot(path, 0750, 0, d.GID)
		if err != nil {
			return out, err
		}
		err = removeRemainingUpgradeFiles(r, j.CleanupDirectory, j.CleanupFiles)
		closeErr := r.Close()
		if err != nil {
			return out, err
		}
		if closeErr != nil {
			return out, ErrService
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return out, ErrService
	}
	if syncDirectory(filepath.Dir(path)) != nil {
		return out, ErrService
	}
	_, facts, err := observeJournal(ctx, d, j)
	if err != nil {
		return out, err
	}
	if !facts.CleanupComplete {
		return out, ErrService
	}
	if err = advanceJournal(ctx, h, &j, "adopted"); err != nil {
		return out, err
	}
	return inspectV2Locked(ctx, d.InstanceID, h)
}
