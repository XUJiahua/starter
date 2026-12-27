//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

func hasUpgradeNamespace(id string) bool {
	_, err := os.Lstat(securityDir(id))
	return !errors.Is(err, os.ErrNotExist)
}
func readUnitBytes(id string) ([]byte, error) {
	// A pre-existing enable link must still belong to this exact unit. Never
	// let enable/disable silently adopt a foreign object in the fixed namespace.
	wants := filepath.Dir(unitFile(id)) + "/multi-user.target.wants"
	if st, err := os.Lstat(wants); err == nil {
		if !st.IsDir() || st.Mode()&os.ModeSymlink != 0 || st.Mode().Perm()&0022 != 0 || st.Sys().(*syscall.Stat_t).Uid != 0 {
			return nil, ErrService
		}
		link := wants + "/" + unitName(id)
		if st, err = os.Lstat(link); err == nil {
			if st.Mode()&os.ModeSymlink == 0 || st.Sys().(*syscall.Stat_t).Uid != 0 {
				return nil, ErrService
			}
			target, err := os.Readlink(link)
			if err != nil || target != unitFile(id) && target != "../"+unitName(id) {
				return nil, ErrService
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, ErrService
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, ErrService
	}
	r, err := fixedRoot("/etc/systemd/system", 0755, 0, 0)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return strictFile(r, unitName(id), 8192, 0644, 0, 0)
}

// Existing public service verbs retain their v1 behavior. An explicitly adopted
// v2 instance uses the current stable configuration and a fresh catalogue for
// start/restart, never the old slot's material or a retained catalogue receipt.
func actionV2Locked(ctx context.Context, id, verb string, version int64, out Result) (Result, error) {
	d, _, cfg, err := readDeploymentV2(id)
	if err != nil {
		return out, err
	}
	if d.Version != version {
		return out, ErrService
	}
	h, err := openUpgradeJournalLocked(id)
	if err != nil {
		return out, err
	}
	defer h.Close()
	j, err := h.requireRecord()
	if err != nil {
		return out, err
	}
	if j.Phase != "adopted" && j.Phase != "candidate-started" && j.Phase != "cancelled" && j.Phase != "discarded" {
		return out, ErrService
	}
	if _, _, err = observeJournal(ctx, d, j); err != nil {
		return out, err
	}
	slot, old, birth, err := loadedCurrent(ctx, d)
	if err != nil {
		return out, err
	}
	out.Version = d.Version
	out.SlotID = d.CurrentSlot
	out.OperationID = j.OperationID
	out.JournalVersion = j.Version
	out.Stage = "upgrade"
	out.Code = "action_result_unknown"
	if verb == "start" || verb == "restart" {
		if _, err = freshAcceptance(ctx, d, cfg, UpgradeInput{}, slot.Descriptor); err != nil {
			return upgradeTrustFailure(out, err)
		}
	}
	if verb == "uninstall" {
		if err = systemctl(ctx, "stop", "--", unitName(id)); err != nil {
			return out, journalFailed("stop_unknown", err)
		}
		s, err := readSystemd(ctx, id)
		if err != nil {
			return out, err
		}
		if !s.inactive() || !processGone(old.PID, birth) {
			return out, ErrService
		}
		if err = systemctl(ctx, "disable", "--", unitName(id)); err != nil {
			return out, journalFailed("disable_unknown", err)
		}
		unit, err := readUnitBytes(id)
		expected, _ := renderUpgradeUnit(id, d.CurrentSlot)
		if err != nil {
			return out, err
		}
		if !bytes.Equal(unit, expected) {
			return out, ErrService
		}
		if err = os.Remove(unitFile(id)); err != nil {
			return out, journalFailed("unit_remove_failed", err)
		}
		if syncDirectory(filepath.Dir(unitFile(id))) != nil {
			return out, ErrService
		}
		if err = systemctl(ctx, "daemon-reload"); err != nil {
			return out, journalFailed("reload_unknown", err)
		}
		out.Code = "uninstalled_state_and_uid_retained"
		out.NextAction = "retain_private_state_for_upgrade_or_offline_recovery"
		return out, nil
	}
	if verb == "start" {
		if !old.inactive() {
			return out, ErrService
		}
		if err = systemctl(ctx, "enable", "--", unitName(id)); err != nil {
			return out, journalFailed("enable_unknown", err)
		}
	}
	if err = systemctl(ctx, verb, "--", unitName(id)); err != nil {
		return out, journalFailed("service_action_unknown", err)
	}
	_, after, afterBirth, err := loadedCurrent(ctx, d)
	if err != nil {
		return out, err
	}
	if verb == "stop" {
		if !after.inactive() || !processGone(old.PID, birth) {
			return out, ErrService
		}
	} else {
		if after.inactive() {
			return out, ErrService
		}
		if old.PID > 0 && (afterBirth == birth || !processGone(old.PID, birth)) {
			return out, ErrService
		}
	}
	return inspectV2Locked(ctx, id, h)
}
