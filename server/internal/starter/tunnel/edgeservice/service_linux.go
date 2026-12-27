//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"context"
	"crypto/sha256"
	"debug/elf"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"io"
	"math"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"github.com/google/uuid"
)

type serviceRecord struct {
	Format, InstanceID, SlotID string
	Version                    int64
	UID, GID                   int
	Descriptor                 agentartifact.Descriptor
	ConfigSHA, UnitSHA         string
}

type preparationRecord struct {
	Format, InstanceID, SlotID string
}

func syncDirectory(path string) error {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return ErrService
	}
	defer f.Close()
	if f.Sync() != nil {
		return ErrService
	}
	return nil
}

func sum(b []byte) string            { h := sha256.Sum256(b); return hex.EncodeToString(h[:]) }
func slotDir(id, slot string) string { return "/opt/starteredge/" + id + "/" + slot }
func unitFile(id string) string      { return "/etc/systemd/system/" + unitName(id) }
func stateDir(id string) string      { return "/var/lib/starteredge/" + id }

func result(id string) Result {
	if !agentmeta.CanonicalUUID(id) {
		id = ""
	}
	return Result{Format: "starter-edge-service/v1", InstanceID: id, Stage: "platform", Code: "unsupported_platform", RequestID: uuid.NewString(), NextAction: "inspect_local_service"}
}

// Under binfmt an executable can report its own GOARCH on a different CPU.
// A systemd installation must agree with the running init, before any writes.
func nativeInit(path string) bool {
	init, err := elf.Open(path)
	if err != nil {
		return false
	}
	defer init.Close()
	return init.Class == elf.ELFCLASS64 && init.Data == elf.ELFDATA2LSB &&
		(init.Type == elf.ET_DYN || init.Type == elf.ET_EXEC) &&
		((runtime.GOARCH == "amd64" && init.Machine == elf.EM_X86_64) ||
			(runtime.GOARCH == "arm64" && init.Machine == elf.EM_AARCH64))
}

func supported() bool {
	if os.Geteuid() != 0 {
		return false
	}
	b, err := os.ReadFile("/proc/1/comm")
	if err != nil || strings.TrimSpace(string(b)) != "systemd" || !nativeInit("/proc/1/exe") {
		return false
	}
	b, err = os.ReadFile("/etc/os-release")
	if err != nil {
		return false
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		k, v, ok := strings.Cut(line, "=")
		if ok {
			values[k] = strings.Trim(v, "\"")
		}
	}
	return values["ID"] == "ubuntu" && values["VERSION_ID"] == "24.04"
}

func readRegular(path string, limit int, owner int, private bool) ([]byte, error) {
	b, _, err := readRegularDetailed(path, limit, owner, private)
	return b, err
}

// No existing directory is chmod/chowned. Each ancestor must already be an
// ordinary root-owned non-writable directory; only this instance's leaf may be
// owned by the dedicated UID. Unknown entries are retained, never RemoveAll'd.
func ensureDir(path string, mode os.FileMode, uid, gid int) error {
	return directory(path, mode, uid, gid, true)
}

func directory(path string, mode os.FileMode, uid, gid int, create bool) error {
	_, err := directoryDetailed(path, mode, uid, gid, create)
	return err
}

func lockInstance(id string) (func(), error) {
	f, err := os.OpenFile("/run/starteredge-"+id+".lock", os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, ErrService
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm() != 0600 || st.Sys().(*syscall.Stat_t).Uid != 0 {
		f.Close()
		return nil, ErrService
	}
	if syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		f.Close()
		return nil, ErrService
	}
	return func() { f.Close() }, nil
}

func systemctl(ctx context.Context, args ...string) error {
	cmd := localCommand(ctx, "/usr/bin/systemctl", args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run()
}

// Root helper subprocesses use only the normal local service/OS environment.
// Caller proxy, alternate systemd bus, loader and command lookup variables are
// not inherited. Paths and arguments remain fixed or canonical local IDs.
func localCommand(ctx context.Context, path string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, path, args...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	return cmd
}

func inactive(ctx context.Context, id string) bool {
	err := systemctl(ctx, "is-active", "--quiet", "--", unitName(id))
	if e, ok := err.(*exec.ExitError); ok {
		return ctx.Err() == nil && (e.ExitCode() == 3 || e.ExitCode() == 4)
	}
	return false
}

func readRecord(id, slot string) (serviceRecord, error) {
	var r serviceRecord
	if !agentmeta.CanonicalUUID(id) || !agentmeta.CanonicalUUID(slot) {
		return r, ErrService
	}
	if directory(slotDir(id, slot), 0750, 0, 0, false) != nil {
		return r, ErrService
	}
	b, err := readRegular(slotDir(id, slot)+"/service.json", 8192, 0, true)
	if err != nil || httpinput.Decode(b, &r) != nil || r.Format != "starter-edge-service/v1" || r.InstanceID != id || r.SlotID != slot || r.Version < 1 {
		return serviceRecord{}, ErrService
	}
	if r.UID < 1 || r.GID < 1 || !r.Descriptor.Info.Valid() || r.Descriptor.Format != "starter-edge-artifact/v1" || !agentmeta.Digest(r.Descriptor.SHA256, 32) {
		return serviceRecord{}, ErrService
	}
	for _, file := range []struct {
		name, hash string
		limit      int
	}{{"edge.json", r.ConfigSHA, 32768}} {
		b, err := readRegular(slotDir(id, slot)+"/"+file.name, file.limit, 0, false)
		if err != nil || sum(b) != file.hash {
			return serviceRecord{}, ErrService
		}
	}
	// The root-owned record already binds the installation's approved bytes.
	// Status hashes that immutable owned file with a bounded buffer, rather
	// than allocating another complete executable snapshot per CLI read.
	f, err := os.OpenFile(slotDir(id, slot)+"/starteredge", os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return serviceRecord{}, ErrService
	}
	st, err := f.Stat()
	if err != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || st.Sys().(*syscall.Stat_t).Uid != 0 || st.Size() != r.Descriptor.Size || st.Size() < 1 || st.Size() > agentartifact.MaxSize {
		f.Close()
		return serviceRecord{}, ErrService
	}
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, agentartifact.MaxSize+1))
	f.Close()
	if err != nil || n != r.Descriptor.Size || hex.EncodeToString(h.Sum(nil)) != r.Descriptor.SHA256 {
		return serviceRecord{}, ErrService
	}
	return r, nil
}

func currentRecord(id string) (serviceRecord, error) {
	b, err := readRegular(unitFile(id), 8192, 0, false)
	if err != nil {
		return serviceRecord{}, ErrService
	}
	first, _, _ := strings.Cut(string(b), "\n")
	fields := strings.Fields(first)
	if len(fields) != 4 || fields[0] != "#" || fields[1] != "starteredge-service/v1" || fields[2] != id {
		return serviceRecord{}, ErrService
	}
	r, err := readRecord(id, fields[3])
	if err != nil || sum(b) != r.UnitSHA {
		return serviceRecord{}, ErrService
	}
	return r, nil
}

func writeNew(path string, reader io.Reader, mode os.FileMode, uid, gid int) error {
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return ErrService
	}
	ok := false
	defer func() {
		f.Close()
		if !ok {
			os.Remove(path)
		}
	}()
	if f.Chown(uid, gid) != nil || f.Chmod(mode) != nil {
		return ErrService
	}
	if _, err = io.Copy(f, reader); err != nil || f.Sync() != nil {
		return ErrService
	}
	if f.Close() != nil {
		return ErrService
	}
	ok = true
	return nil
}

func Install(parent context.Context, input InstallInput) (Result, error) {
	out := result(input.InstanceID)
	if !agentmeta.CanonicalUUID(input.InstanceID) || input.ExpectedVersion < 0 || !input.ApproveLocalACL || !agentmeta.Digest(input.BinarySHA256, 32) {
		out.Code = "invalid_local_approval"
		return out, ErrService
	}
	if !supported() {
		return out, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	unlock, err := lockInstance(input.InstanceID)
	if err != nil {
		out.Code = "service_operation_busy"
		return out, err
	}
	defer unlock()
	if legacyUpgradeGuard(input.InstanceID) != nil {
		out.Code = "layout_requires_upgrade_commands"
		return out, ErrService
	}
	out.Stage = "preparation"
	out.Code = "preparation_failed"
	b, reason, err := readRegularDetailed(input.ConfigFile, 32768, -1, false)
	if err != nil {
		return preparationFailure(out, "config_"+reason, err)
	}
	cfg, err := edge.ParseConfig(b)
	if err != nil {
		return preparationFailure(out, "config_parse_rejected", ErrService)
	}
	if filepath.Dir(cfg.CredentialFile) != stateDir(input.InstanceID) {
		return preparationFailure(out, "config_credential_directory_mismatch", ErrService)
	}
	if !validCredentialName(filepath.Base(cfg.CredentialFile)) {
		return preparationFailure(out, "config_credential_name_rejected", ErrService)
	}
	self, err := os.Open("/proc/self/exe")
	if err != nil {
		return preparationFailure(out, "self_open_failed", ErrService)
	}
	bundle, err := agentartifact.FromExecutable(self, agentmeta.Current(), input.BinarySHA256)
	self.Close()
	if err != nil {
		return preparationFailure(out, "self_snapshot_rejected", ErrService)
	}
	base := "/opt/starteredge/" + input.InstanceID
	if reason, err := directoryDetailed(base, 0755, 0, 0, true); err != nil {
		return preparationFailure(out, "base_directory_"+reason, ErrService)
	}
	entries, err := os.ReadDir(base)
	if err != nil {
		return preparationFailure(out, "base_entries_read_failed", ErrService)
	}
	if len(entries) >= 2 {
		return preparationFailure(out, "retained_installations_require_review", ErrService)
	}
	var latest int64
	for _, entry := range entries {
		r, err := readRecord(input.InstanceID, entry.Name())
		if err != nil {
			return preparationFailure(out, "base_record_rejected", err)
		}
		if r.Version > latest {
			latest = r.Version
		}
	}
	if _, err = os.Lstat(unitFile(input.InstanceID)); err == nil {
		old, err := currentRecord(input.InstanceID)
		if err != nil {
			return preparationFailure(out, "unit_record_rejected", err)
		}
		if old.Version != input.ExpectedVersion {
			return preparationFailure(out, "unit_version_conflict", ErrService)
		}
		if !inactive(ctx, input.InstanceID) {
			return preparationFailure(out, "unit_inactive_unconfirmed", ErrService)
		}
	} else if !os.IsNotExist(err) {
		return preparationFailure(out, "unit_lookup_failed", ErrService)
	} else if input.ExpectedVersion != 0 {
		return preparationFailure(out, "unit_expected_missing", ErrService)
	}
	if latest == math.MaxInt64 {
		return preparationFailure(out, "base_version_exhausted", ErrService)
	}
	u, err := user.Lookup(userName(input.InstanceID))
	if err != nil {
		if _, ok := err.(user.UnknownUserError); !ok {
			return preparationFailure(out, "account_lookup_failed", ErrService)
		}
		cmd := localCommand(ctx, "/usr/sbin/useradd", "--system", "--user-group", "--no-create-home", "--shell", "/usr/sbin/nologin", "--comment", "Starter edge "+input.InstanceID, userName(input.InstanceID))
		cmd.Stdout = io.Discard
		cmd.Stderr = io.Discard
		if cmd.Run() != nil {
			return preparationFailure(out, "account_create_failed", ErrService)
		}
		u, err = user.Lookup(userName(input.InstanceID))
		if err != nil {
			return preparationFailure(out, "account_recheck_failed", ErrService)
		}
	}
	if u.Name != "Starter edge "+input.InstanceID {
		return preparationFailure(out, "account_ownership_rejected", ErrService)
	}
	group, err := user.LookupGroup(userName(input.InstanceID))
	if err != nil {
		return preparationFailure(out, "group_lookup_failed", ErrService)
	}
	if group.Gid != u.Gid {
		return preparationFailure(out, "group_identity_mismatch", ErrService)
	}
	uid, e1 := strconv.Atoi(u.Uid)
	gid, e2 := strconv.Atoi(u.Gid)
	if e1 != nil {
		return preparationFailure(out, "account_uid_invalid", ErrService)
	}
	if e2 != nil {
		return preparationFailure(out, "group_gid_invalid", ErrService)
	}
	if uid == 0 {
		return preparationFailure(out, "account_root_uid_rejected", ErrService)
	}
	if gid == 0 {
		return preparationFailure(out, "group_root_gid_rejected", ErrService)
	}
	if reason, err := directoryDetailed(stateDir(input.InstanceID), 0700, uid, gid, true); err != nil {
		return preparationFailure(out, "state_directory_"+reason, ErrService)
	}
	if _, err = os.Lstat(cfg.CredentialFile); err == nil {
		stored, reason, e := readRegularDetailed(cfg.CredentialFile, 4096, uid, true)
		if e != nil {
			return preparationFailure(out, "credential_"+reason, ErrService)
		}
		if !credentialFor(stored, input.InstanceID) {
			return preparationFailure(out, "credential_identity_rejected", ErrService)
		}
	} else if !os.IsNotExist(err) {
		return preparationFailure(out, "credential_lookup_failed", ErrService)
	}
	slot := uuid.NewString()
	out.SlotID = slot
	out.NextAction = "inspect_status_then_clean_unpublished_preparation"
	directory := slotDir(input.InstanceID, slot)
	if ensureDir(directory, 0750, 0, 0) != nil {
		return out, ErrService
	}
	// Config is readable by the dedicated group but never writable by it.
	if os.Chown(directory, 0, gid) != nil {
		return out, ErrService
	}
	marker, _ := json.Marshal(preparationRecord{"starter-edge-preparation/v1", input.InstanceID, slot})
	if err = writeNew(directory+"/preparation.json", strings.NewReader(string(marker)), 0600, 0, 0); err != nil {
		return out, err
	}
	config, _ := json.Marshal(cfg)
	unit, err := renderUnit(input.InstanceID, slot)
	if err != nil {
		return out, err
	}
	record := serviceRecord{Format: "starter-edge-service/v1", InstanceID: input.InstanceID, SlotID: slot, Version: latest + 1, UID: uid, GID: gid, Descriptor: bundle.Descriptor(), ConfigSHA: sum(config), UnitSHA: sum(unit)}
	for _, file := range []struct {
		name   string
		reader io.Reader
		mode   os.FileMode
	}{{"starteredge", bundle.Open(), 0755}, {"edge.json", strings.NewReader(string(config)), 0640}} {
		if err = writeNew(directory+"/"+file.name, file.reader, file.mode, 0, gid); err != nil {
			return out, err
		}
	}
	encoded, _ := json.Marshal(record)
	if err = writeNew(directory+"/service.json", strings.NewReader(string(encoded)), 0600, 0, 0); err != nil {
		return out, err
	}
	if syncDirectory(directory) != nil || syncDirectory(base) != nil {
		return out, ErrService
	}
	// The final atomic unit pointer is the publication. A lost result is checked
	// by service-status; no enrollment, start or automatic replay happens here.
	staged := unitFile(input.InstanceID) + ".next-" + slot
	if err = writeNew(staged, strings.NewReader(string(unit)), 0644, 0, 0); err != nil {
		return out, err
	}
	defer os.Remove(staged)
	if err = os.Rename(staged, unitFile(input.InstanceID)); err != nil {
		return out, ErrService
	}
	out.Version = record.Version
	out.Stage = "service_publication"
	out.Code = "reload_result_unknown"
	if syncDirectory(filepath.Dir(unitFile(input.InstanceID))) != nil {
		return out, ErrService
	}
	if systemctl(ctx, "daemon-reload") != nil {
		return out, ErrService
	}
	out.Stage = "complete"
	out.Code = "prepared_not_started"
	out.NextAction = "register_with_private_material_then_start"
	return out, nil
}

func credentialFor(b []byte, id string) bool {
	var c edge.Credential
	if httpinput.Decode(b, &c) != nil || c.AgentID != id || c.Generation < 1 {
		return false
	}
	decoded, err := base64.RawURLEncoding.Strict().DecodeString(c.Secret)
	return err == nil && len(decoded) == 32 && base64.RawURLEncoding.EncodeToString(decoded) == c.Secret
}

func validCredentialName(name string) bool {
	if name == "credential.json" {
		return true
	}
	if !strings.HasPrefix(name, "credential-") || !strings.HasSuffix(name, ".json") || len(name) > 100 {
		return false
	}
	for _, r := range strings.TrimSuffix(strings.TrimPrefix(name, "credential-"), ".json") {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-') {
			return false
		}
	}
	return name != "credential-.json"
}

// pendingPreparations is a bounded, read-only recovery inventory. It exposes
// only UUID references whose private marker belongs to this local instance.
func pendingPreparations(id string) ([]string, error) {
	base := "/opt/starteredge/" + id
	if directory(base, 0755, 0, 0, false) != nil {
		return nil, ErrService
	}
	entries, err := os.ReadDir(base)
	if err != nil || len(entries) > 2 {
		return nil, ErrService
	}
	slots := make([]string, 0, len(entries))
	for _, entry := range entries {
		slot := entry.Name()
		if !agentmeta.CanonicalUUID(slot) || directory(slotDir(id, slot), 0750, 0, 0, false) != nil {
			return nil, ErrService
		}
		if _, err = preparationFiles(slotDir(id, slot), id, slot, 0); err != nil {
			return nil, ErrService
		}
		slots = append(slots, slot)
	}
	return slots, nil
}

func Inspect(parent context.Context, id string) (Result, error) {
	out := result(id)
	if !agentmeta.CanonicalUUID(id) {
		out.Code = "invalid_instance"
		return out, ErrService
	}
	if !supported() {
		return out, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	if hasUpgradeNamespace(id) {
		unlock, err := lockInstance(id)
		if err != nil {
			return out, err
		}
		defer unlock()
		h, err := openUpgradeJournalLocked(id)
		if err != nil {
			return out, err
		}
		defer h.Close()
		return inspectV2Locked(ctx, id, h)
	}
	r, err := currentRecord(id)
	if err != nil {
		out.Stage = "installation"
		out.Code = "installation_unconfirmed"
		if _, e := os.Lstat(unitFile(id)); os.IsNotExist(e) {
			if slots, e := pendingPreparations(id); e == nil && len(slots) > 0 {
				out.PreparedSlots = slots
				out.Code = "unpublished_preparation_requires_review"
				out.NextAction = "clean_exact_unpublished_slot_before_new_install"
			}
		}
		return out, err
	}
	out.Version = r.Version
	out.SlotID = r.SlotID
	if slots, e := pendingPreparations(id); e == nil {
		for _, slot := range slots {
			if slot != r.SlotID {
				out.PreparedSlots = append(out.PreparedSlots, slot)
			}
		}
	}
	out.Stage = "service"
	out.Code = "installed_inactive"
	out.NextAction = "inspect_registration_before_start"
	cmd := localCommand(ctx, "/usr/bin/systemctl", "show", "--property=MainPID", "--value", "--", unitName(id))
	cmd.Stderr = io.Discard
	b, err := cmd.Output()
	if err != nil || len(b) > 32 {
		return out, ErrService
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
	if err != nil || pid < 0 {
		return out, ErrService
	}
	out.MainPID = pid
	out.Running = pid > 0
	if out.Running {
		out.Code = "service_running_not_control_admission"
		out.NextAction = "check_control_status_and_verify"
	}
	return out, nil
}

func Action(parent context.Context, id, verb string, version int64) (Result, error) {
	out := result(id)
	if !agentmeta.CanonicalUUID(id) || version < 1 || verb != "start" && verb != "stop" && verb != "restart" && verb != "uninstall" {
		out.Code = "invalid_service_action"
		return out, ErrService
	}
	if !supported() {
		return out, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	unlock, err := lockInstance(id)
	if err != nil {
		return out, err
	}
	defer unlock()
	if hasUpgradeNamespace(id) {
		return actionV2Locked(ctx, id, verb, version, out)
	}
	r, err := currentRecord(id)
	if err != nil || r.Version != version {
		out.Code = "stale_installation"
		return out, ErrService
	}
	out.Version = r.Version
	out.Stage = "service"
	out.Code = "action_result_unknown"
	if verb == "uninstall" {
		if systemctl(ctx, "stop", "--", unitName(id)) != nil || !inactive(ctx, id) {
			return out, ErrService
		}
		if systemctl(ctx, "disable", "--", unitName(id)) != nil {
			return out, ErrService
		}
		if os.Remove(unitFile(id)) != nil || systemctl(ctx, "daemon-reload") != nil {
			return out, ErrService
		}
		if syncDirectory(filepath.Dir(unitFile(id))) != nil {
			return out, ErrService
		}
		out.Code = "uninstalled_state_and_uid_retained"
		out.NextAction = "retain_private_state_for_upgrade_or_offline_recovery"
		return out, nil
	}
	if verb == "start" || verb == "restart" {
		b, err := readRegular(slotDir(id, r.SlotID)+"/edge.json", 32768, 0, false)
		if err != nil {
			return out, err
		}
		cfg, err := edge.ParseConfig(b)
		if err != nil {
			return out, ErrService
		}
		stored, err := readRegular(cfg.CredentialFile, 4096, r.UID, true)
		if err != nil || !credentialFor(stored, id) {
			out.Code = "registration_not_confirmed"
			return out, ErrService
		}
	}
	// Explicit start enables this exact unit for boot. Install itself never
	// enables or starts it; an unknown result is inspected before retry.
	if verb == "start" && systemctl(ctx, "enable", "--", unitName(id)) != nil {
		return out, ErrService
	}
	if systemctl(ctx, "daemon-reload") != nil || systemctl(ctx, verb, "--", unitName(id)) != nil {
		return out, ErrService
	}
	return Inspect(ctx, id)
}

// Enroll runs the installed, checksum-bound binary as its dedicated UID. The
// selected input remains the operator's file; only this owned temporary copy is
// cleared. A lost child result never causes another exchange or a credential
// overwrite. Inspect the control registration state, then rotate explicitly.
func Enroll(parent context.Context, id, material string, version int64) (Result, error) {
	out := result(id)
	if !agentmeta.CanonicalUUID(id) || version < 1 {
		out.Code = "invalid_instance"
		return out, ErrService
	}
	if !supported() {
		return out, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(parent, 15*time.Second)
	defer cancel()
	unlock, err := lockInstance(id)
	if err != nil {
		return out, err
	}
	defer unlock()
	if legacyUpgradeGuard(id) != nil {
		out.Code = "layout_requires_upgrade_commands"
		return out, ErrService
	}
	r, err := currentRecord(id)
	if err != nil || r.Version != version {
		out.Code = "stale_installation"
		return out, ErrService
	}
	out.Version = r.Version
	out.Stage = "registration"
	out.Code = "registration_not_started"
	if !inactive(ctx, id) {
		out.Code = "stop_service_before_registration"
		return out, ErrService
	}
	b, err := readRegular(material, 8192, -1, true)
	if err != nil {
		return out, err
	}
	var registration edge.Registration
	if httpinput.Decode(b, &registration) != nil || registration.AgentID != id {
		return out, ErrService
	}
	configFile := slotDir(id, r.SlotID) + "/edge.json"
	configBytes, err := readRegular(configFile, 32768, 0, false)
	if err != nil {
		return out, err
	}
	cfg, err := edge.ParseConfig(configBytes)
	if err != nil {
		return out, ErrService
	}
	if _, err = os.Lstat(cfg.CredentialFile); err == nil {
		out.Code = "existing_credential_preserved"
		return out, ErrService
	} else if !os.IsNotExist(err) {
		return out, ErrService
	}
	ownedMaterial := stateDir(id) + "/.enrollment-" + uuid.NewString() + ".json"
	if err = writeNew(ownedMaterial, strings.NewReader(string(b)), 0600, r.UID, r.GID); err != nil {
		return out, err
	}
	defer os.Remove(ownedMaterial)
	cmd := localCommand(ctx, slotDir(id, r.SlotID)+"/starteredge", "register", "-config", configFile, "-enrollment-file", ownedMaterial)
	cmd.SysProcAttr = &syscall.SysProcAttr{Credential: &syscall.Credential{Uid: uint32(r.UID), Gid: uint32(r.GID)}}
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	out.Code = "registration_result_unknown"
	out.NextAction = "check_control_registration_then_rotate_new_private_path_if_needed"
	if cmd.Run() != nil {
		return out, ErrService
	}
	credential, err := readRegular(cfg.CredentialFile, 4096, r.UID, true)
	if err != nil {
		return out, ErrService
	}
	var stored edge.Credential
	if httpinput.Decode(credential, &stored) != nil || stored.AgentID != id || stored.Generation != registration.Generation {
		return out, ErrService
	}
	out.Stage = "complete"
	out.Code = "registered_credential_stored"
	out.NextAction = "start_service_then_control_verify"
	return out, nil
}

// preparationFiles validates the entire finite directory before any removal.
// Unknown entries and symlinks fail closed. The marker is deleted last, so a
// cancelled partial cleanup remains explicitly recoverable by the same UUID.
func preparationFiles(directory, id, slot string, owner int) ([]string, error) {
	b, err := readRegular(directory+"/preparation.json", 2048, owner, true)
	var marker preparationRecord
	if err != nil || httpinput.Decode(b, &marker) != nil || marker != (preparationRecord{"starter-edge-preparation/v1", id, slot}) {
		return nil, ErrService
	}
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) > 5 {
		return nil, ErrService
	}
	allowed := map[string]bool{"starteredge": true, "edge.json": true, "service.json": true, "preparation.json": true}
	names := make([]string, 0, len(entries))
	for _, entry := range entries {
		if !allowed[entry.Name()] {
			return nil, ErrService
		}
		st, e := os.Lstat(filepath.Join(directory, entry.Name()))
		if e != nil || !st.Mode().IsRegular() || st.Mode().Perm()&0022 != 0 || int(st.Sys().(*syscall.Stat_t).Uid) != owner {
			return nil, ErrService
		}
		if entry.Name() != "preparation.json" {
			names = append(names, entry.Name())
		}
	}
	return append(names, "preparation.json"), nil
}

func CleanPreparation(parent context.Context, id, slot string) (Result, error) {
	out := result(id)
	if !agentmeta.CanonicalUUID(id) || !agentmeta.CanonicalUUID(slot) {
		out.Code = "invalid_preparation"
		return out, ErrService
	}
	out.SlotID = slot
	if !supported() {
		return out, ErrUnsupported
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	unlock, err := lockInstance(id)
	if err != nil {
		return out, err
	}
	defer unlock()
	if legacyUpgradeGuard(id) != nil {
		out.Code = "layout_requires_upgrade_commands"
		return out, ErrService
	}
	out.Stage = "preparation_cleanup"
	out.Code = "preparation_cleanup_unconfirmed"
	if !inactive(ctx, id) {
		out.Code = "stop_service_before_cleanup"
		return out, ErrService
	}
	if _, err = os.Lstat(unitFile(id)); err == nil {
		current, e := currentRecord(id)
		if e != nil || current.SlotID == slot {
			out.Code = "published_installation_preserved"
			return out, ErrService
		}
	} else if !os.IsNotExist(err) {
		return out, ErrService
	}
	dir := slotDir(id, slot)
	if directory(dir, 0750, 0, 0, false) != nil {
		return out, ErrService
	}
	names, err := preparationFiles(dir, id, slot, 0)
	if err != nil {
		return out, err
	}
	for _, name := range names {
		if ctx.Err() != nil || os.Remove(filepath.Join(dir, name)) != nil {
			return out, ErrService
		}
	}
	if os.Remove(dir) != nil || syncDirectory(filepath.Dir(dir)) != nil {
		return out, ErrService
	}
	out.Code = "preparation_removed_private_state_preserved"
	out.NextAction = "inspect_service_before_explicit_install"
	return out, nil
}
