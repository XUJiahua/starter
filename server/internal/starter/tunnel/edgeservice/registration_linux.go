//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
)

// Only completed operations can change credentials or start the service.
// Staging, switching, rollback and cleanup must first reach an explicit end.
func registrationStable(phase string) bool {
	switch phase {
	case "adopted", "candidate-started", "cancelled", "discarded":
		return true
	}
	return false
}

// Keep no secret in the preflight snapshot, including while the terminal waits.
type registrationSnapshot struct {
	version, journal, generation                                      int64
	slot, operation, config, configSHA, binarySHA, origin, credential string
	uid, gid                                                          uint32
}

func installedConfig(id string, r serviceRecord) (edge.Config, error) {
	data, err := readRegular(slotDir(id, r.SlotID)+"/edge.json", 32768, 0, false)
	if err != nil || sum(data) != r.ConfigSHA {
		return edge.Config{}, ErrService
	}
	cfg, err := edge.ParseConfig(data)
	if err != nil || cfg.AgentID != id || filepath.Dir(cfg.CredentialFile) != stateDir(id) || !validCredentialName(filepath.Base(cfg.CredentialFile)) {
		return edge.Config{}, ErrService
	}
	return cfg, nil
}

// Missing is recoverable. Unexpected ownership, permissions, paths, links or
// content are never interpreted as an absent or replaceable credential.
func localGeneration(id, origin, path string, uid, gid uint32) (int64, error) {
	if filepath.Dir(path) != stateDir(id) || !validCredentialName(filepath.Base(path)) {
		return 0, ErrService
	}
	root, err := fixedRoot(stateDir(id), 0700, uid, gid)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	name := filepath.Base(path)
	st, err := root.Lstat(name)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err != nil || !st.Mode().IsRegular() {
		return 0, ErrService
	}
	raw, err := strictFile(root, name, 4096, 0600, uid, gid)
	if err != nil {
		return 0, err
	}
	c, err := edge.ParseCredential(raw, id, origin)
	if err != nil {
		return 0, ErrService
	}
	return c.Generation, nil
}

func (out *Result) showRegistration(cfg edge.Config, uid, gid uint32) {
	generation, err := localGeneration(out.InstanceID, cfg.ControlURL, cfg.CredentialFile, uid, gid)
	switch {
	case err != nil:
		out.Registration = "unconfirmed"
	case generation == 0:
		out.Registration = "missing"
	default:
		out.Registration = "stored"
		out.Generation = generation
	}
}

func registrationSnapshotLocked(ctx context.Context, id, origin string) (registrationSnapshot, error) {
	var s registrationSnapshot
	var cfg edge.Config
	var err error
	if hasUpgradeNamespace(id) {
		d, _, conf, e := readDeploymentV2(id)
		if e != nil {
			return s, ErrService
		}
		cfg = conf
		h, e := openUpgradeJournalLocked(id)
		if e != nil {
			return s, ErrService
		}
		defer h.Close()
		j, e := h.requireRecord()
		if e != nil || !registrationStable(j.Phase) {
			return s, ErrService
		}
		_, o, e := observeJournal(ctx, d, j)
		if e != nil || o.ProcessState != "inactive" {
			return s, ErrService
		}
		slot, e := readSlotV2(id, d.CurrentSlot, d.GID)
		if e != nil {
			return s, ErrService
		}
		s = registrationSnapshot{version: d.Version, slot: d.CurrentSlot, uid: d.UID, gid: d.GID, journal: j.Version, operation: j.OperationID,
			config: securityDir(id) + "/edge.json", configSHA: d.ConfigSHA, binarySHA: slot.Descriptor.SHA256}
	} else {
		r, e := currentRecord(id)
		if e != nil || r.UID <= 0 || r.GID <= 0 || verifyAccount(id, uint32(r.UID), uint32(r.GID)) != nil {
			return s, ErrService
		}
		unit, e := readSystemd(ctx, id)
		if e != nil || unit.ReloadPending || !unit.inactive() || !unit.execMatches(id, r.SlotID, false) {
			return s, ErrService
		}
		cfg, err = installedConfig(id, r)
		if err != nil {
			return s, ErrService
		}
		s = registrationSnapshot{version: r.Version, slot: r.SlotID, uid: uint32(r.UID), gid: uint32(r.GID),
			config: slotDir(id, r.SlotID) + "/edge.json", configSHA: r.ConfigSHA, binarySHA: r.Descriptor.SHA256}
	}
	if cfg.ControlURL != origin || cfg.AgentID != id {
		return s, ErrService
	}
	processes, err := readOwnedUIDProcesses(ctx, s.uid)
	if err != nil || !processes.onlyCurrent(s.uid, 0) {
		return s, ErrService
	}
	s.origin = origin
	s.credential = cfg.CredentialFile
	s.generation, err = localGeneration(id, s.origin, s.credential, s.uid, s.gid)
	return s, err
}

// Enroll runs only the verified installed binary under its dedicated account.
// No service lock or child is held across human input. The two snapshots must
// agree even after another operator switches slots or rotates the credential.
func Enroll(parent context.Context, id, origin string, read func(context.Context) ([]byte, error)) (Result, error) {
	out := result(id)
	out.Stage = "registration"
	out.Code = "registration_not_started"
	out.NextAction = "check_origin_stop_service_and_complete_pending_operations"
	if !agentmeta.CanonicalUUID(id) || origin == "" || read == nil {
		return out, ErrService
	}
	if !supported() {
		return out, ErrUnsupported
	}
	before, err := func() (registrationSnapshot, error) {
		ctx, cancel := context.WithTimeout(parent, 10*time.Second)
		defer cancel()
		unlock, e := lockInstance(id)
		if e != nil {
			return registrationSnapshot{}, e
		}
		defer unlock()
		return registrationSnapshotLocked(ctx, id, origin)
	}()
	if err != nil {
		return out, ErrService
	}
	out.Version, out.SlotID = before.version, before.slot
	out.OperationID, out.JournalVersion = before.operation, before.journal
	code, err := read(parent)
	if err != nil {
		return out, ErrService
	}
	defer clear(code)
	material, err := edge.DecodeEnrollmentCode(code, id, origin)
	if err != nil || material.Generation <= before.generation {
		out.Code = "invalid_registration_code"
		return out, ErrService
	}
	ctx, cancel := context.WithTimeout(parent, 20*time.Second)
	defer cancel()
	unlock, err := lockInstance(id)
	if err != nil {
		return out, ErrService
	}
	defer unlock()
	s, err := registrationSnapshotLocked(ctx, id, origin)
	if err != nil || s != before || ctx.Err() != nil {
		out.Code = "stale_installation"
		return out, ErrService
	}
	cmd := localCommand(ctx, slotDir(id, s.slot)+"/starteredge", "register", "-config", s.config, "-instance", id, "-control-origin", origin, "-code-stdin")
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: s.uid, Gid: s.gid}}
	cmd.Stdin = bytes.NewReader(code)
	cmd.Stdout, cmd.Stderr = io.Discard, io.Discard
	out.Code = "registration_result_unknown"
	out.NextAction = "check_control_registration_and_service_status_before_rotation"
	if cmd.Run() != nil {
		return out, ErrService
	}
	generation, err := localGeneration(id, origin, s.credential, s.uid, s.gid)
	if err != nil || generation != material.Generation {
		return out, ErrService
	}
	out.Stage = "complete"
	out.Code = "registered_credential_stored"
	out.NextAction = "start_service_then_control_verify"
	out.Registration, out.Generation = "stored", generation
	return out, nil
}
