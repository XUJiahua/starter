//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"syscall"
)

// These private FD primitives do not grant cleanup authority. The native caller
// must hold the instance lock, validate the root-owned journal intent and open
// the exact fixed UUID slot. An owned TempDir exercises IO without changing
// those production roots/owner gates or claiming native acceptance.
func upgradeDirectorySame(st os.FileInfo, p upgradeDirectoryProof) bool {
	actual, ok := journalIdentity(st)
	return ok && st.Mode() == os.ModeDir|os.FileMode(p.Mode) && actual.device == p.Device && actual.inode == p.Inode && actual.uid == p.UID && actual.gid == p.GID
}
func checkUpgradeSlotDirectory(root *os.Root, proof upgradeDirectoryProof) error {
	st, err := root.Stat(".")
	if err != nil {
		return journalFailed("cleanup_directory_unconfirmed", err)
	}
	named, e := os.Lstat(root.Name())
	if e != nil {
		return journalFailed("cleanup_path_unconfirmed", e)
	}
	if !upgradeDirectorySame(st, proof) || !upgradeDirectorySame(named, proof) {
		return journalFailed("cleanup_directory_changed", nil)
	}
	return nil
}
func readUpgradeFileProof(root *os.Root, p upgradeFileProof) error {
	if proofLimit(p.Name) == 0 || p.Size < 1 || p.Size > proofLimit(p.Name) {
		return journalFailed("cleanup_proof_rejected", nil)
	}
	f, err := root.OpenFile(p.Name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return journalFailed("cleanup_file_open_failed", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return journalFailed("cleanup_file_stat_failed", err)
	}
	actual, ok := journalIdentity(st)
	if !ok || st.Mode() != os.FileMode(p.Mode) || !st.Mode().IsRegular() || st.Size() != p.Size || st.Sys().(*syscall.Stat_t).Nlink != 1 || actual.device != p.Device || actual.inode != p.Inode || actual.uid != p.UID || actual.gid != p.GID {
		return journalFailed("cleanup_file_identity_changed", nil)
	}
	hash := sha256.New()
	n, err := io.Copy(hash, io.LimitReader(f, proofLimit(p.Name)+1))
	if err != nil {
		return journalFailed("cleanup_file_read_failed", err)
	}
	if n != p.Size || hex.EncodeToString(hash.Sum(nil)) != p.SHA256 {
		return journalFailed("cleanup_file_hash_changed", nil)
	}
	named, err := root.Lstat(p.Name)
	if err != nil {
		return journalFailed("cleanup_file_path_unconfirmed", err)
	}
	current, ok := journalIdentity(named)
	if !ok || current != actual || !os.SameFile(st, named) {
		return journalFailed("cleanup_file_path_changed", nil)
	}
	return nil
}
func remainingUpgradeFiles(root *os.Root, directory upgradeDirectoryProof, files []upgradeFileProof) ([]upgradeFileProof, error) {
	if len(files) < 1 || len(files) > 5 || files[len(files)-1].Name != "preparation.json" {
		return nil, journalFailed("cleanup_proof_rejected", nil)
	}
	if err := checkUpgradeSlotDirectory(root, directory); err != nil {
		return nil, err
	}
	allowed := map[string]upgradeFileProof{}
	for _, p := range files {
		if proofLimit(p.Name) == 0 {
			return nil, journalFailed("cleanup_proof_rejected", nil)
		}
		if _, found := allowed[p.Name]; found {
			return nil, journalFailed("cleanup_proof_rejected", nil)
		}
		allowed[p.Name] = p
	}
	dir, err := root.Open(".")
	if err != nil {
		return nil, journalFailed("cleanup_directory_open_failed", err)
	}
	entries, err := dir.ReadDir(6)
	closeErr := dir.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, journalFailed("cleanup_directory_read_failed", err)
	}
	if closeErr != nil {
		return nil, journalFailed("cleanup_directory_close_failed", closeErr)
	}
	if len(entries) > len(files) {
		return nil, journalFailed("cleanup_foreign_entry", nil)
	}
	present := map[string]bool{}
	for _, entry := range entries {
		if _, ok := allowed[entry.Name()]; !ok || !entry.Type().IsRegular() {
			return nil, journalFailed("cleanup_foreign_entry", nil)
		}
		present[entry.Name()] = true
	}
	if len(entries) > 0 && !present["preparation.json"] {
		return nil, journalFailed("cleanup_marker_missing_before_files", nil)
	}
	out := make([]upgradeFileProof, 0, len(entries))
	for _, p := range files {
		if !present[p.Name] {
			// Recheck absence: an arbitrary lookup error is never treated as removed.
			if _, e := root.Lstat(p.Name); !errors.Is(e, os.ErrNotExist) {
				return nil, journalFailed("cleanup_absence_unconfirmed", e)
			}
			continue
		}
		if err = readUpgradeFileProof(root, p); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, nil
}
func removeRemainingUpgradeFiles(root *os.Root, directory upgradeDirectoryProof, files []upgradeFileProof) error {
	remaining, err := remainingUpgradeFiles(root, directory, files)
	if err != nil {
		return err
	}
	for _, p := range remaining {
		if err = checkUpgradeSlotDirectory(root, directory); err != nil {
			return err
		}
		if err = readUpgradeFileProof(root, p); err != nil {
			return err
		}
		if err = root.Remove(p.Name); err != nil {
			return journalFailed("cleanup_remove_failed", err)
		}
		if err = syncDirectory(root.Name()); err != nil {
			return journalFailed("cleanup_sync_failed", err)
		}
	}
	if err = checkUpgradeSlotDirectory(root, directory); err != nil {
		return err
	}
	dir, err := root.Open(".")
	if err != nil {
		return journalFailed("cleanup_directory_open_failed", err)
	}
	entries, readErr := dir.ReadDir(1)
	closeErr := dir.Close()
	if readErr != nil && !errors.Is(readErr, io.EOF) {
		return journalFailed("cleanup_empty_unconfirmed", readErr)
	}
	if closeErr != nil {
		return journalFailed("cleanup_directory_close_failed", closeErr)
	}
	if len(entries) != 0 {
		return journalFailed("cleanup_not_empty", nil)
	}
	// The fixed-path native factory establishes this parent. No recursive delete
	// or caller-selected install root is accepted by a production operation.
	if err = os.Remove(root.Name()); err != nil {
		return journalFailed("cleanup_rmdir_failed", err)
	}
	if err = syncDirectory(filepath.Dir(root.Name())); err != nil {
		return journalFailed("cleanup_parent_sync_failed", err)
	}
	return nil
}
