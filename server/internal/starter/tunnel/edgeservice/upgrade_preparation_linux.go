//go:build linux && amd64

package edgeservice

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

// These are private FD observations only. Expected contents/owner/mode and the
// directory identity come from the durable plan in the fixed-root factory,
// not from a caller path or from whatever files happen to be present.
func captureUpgradePreparation(root *os.Root, directory upgradeDirectoryProof, expected []upgradeFileProof) ([]upgradeFileProof, bool, error) {
	if len(expected) != 3 || expected[0].Name != "starteredge" || expected[1].Name != "slot.json" || expected[2].Name != "preparation.json" {
		return nil, false, ErrService
	}
	for _, p := range expected {
		if !agentmeta.Digest(p.SHA256, 32) || p.Size < 1 || p.Size > proofLimit(p.Name) || p.Mode != map[string]uint32{"starteredge": 0755, "slot.json": 0600, "preparation.json": 0600}[p.Name] {
			return nil, false, ErrService
		}
	}
	if err := checkUpgradeSlotDirectory(root, directory); err != nil {
		return nil, false, err
	}
	dir, err := root.Open(".")
	if err != nil {
		return nil, false, journalFailed("preparation_directory_open_failed", err)
	}
	entries, err := dir.ReadDir(4)
	closeErr := dir.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, false, journalFailed("preparation_directory_read_failed", err)
	}
	if closeErr != nil {
		return nil, false, journalFailed("preparation_directory_close_failed", closeErr)
	}
	present := map[string]bool{}
	for _, e := range entries {
		if present[e.Name()] || !e.Type().IsRegular() || e.Name() != "starteredge" && e.Name() != "slot.json" && e.Name() != "preparation.json" {
			return nil, false, ErrService
		}
		present[e.Name()] = true
	}
	if len(present) > 0 && !present["preparation.json"] || present["slot.json"] && !present["starteredge"] {
		return nil, false, ErrService
	}
	var proofs []upgradeFileProof
	for _, p := range expected {
		if !present[p.Name] {
			if _, err = root.Lstat(p.Name); !errors.Is(err, os.ErrNotExist) {
				return nil, false, journalFailed("preparation_absence_unconfirmed", err)
			}
			continue
		}
		st, e := root.Lstat(p.Name)
		if e != nil {
			return nil, false, journalFailed("preparation_file_unconfirmed", e)
		}
		identity, ok := journalIdentity(st)
		if !ok {
			return nil, false, ErrService
		}
		if p.Inode != 0 && (p.Device != identity.device || p.Inode != identity.inode) {
			return nil, false, ErrService
		}
		p.Device, p.Inode = identity.device, identity.inode
		if err = readUpgradeFileProof(root, p); err != nil {
			return nil, false, err
		}
		proofs = append(proofs, p)
	}
	if err = checkUpgradeSlotDirectory(root, directory); err != nil {
		return nil, false, err
	}
	return proofs, len(proofs) == 3, nil
}
func validUpgradeNextName(name string) bool {
	base, operation, ok := strings.Cut(name, ".next-")
	return ok && agentmeta.CanonicalUUID(operation) && (base == "deployment.json" || unitNameFromFile(base) != "")
}
func captureCompleteUpgradeNext(root *os.Root, directory upgradeDirectoryProof, expected upgradeFileProof) (upgradeFileProof, bool, error) {
	p := expected
	if !validUpgradeNextName(p.Name) || !agentmeta.Digest(p.SHA256, 32) || p.Size < 1 || p.Size > 8192 || p.Mode != 0600 && p.Mode != 0644 {
		return upgradeFileProof{}, false, ErrService
	}
	if strings.HasPrefix(p.Name, "deployment.json.next-") && p.Mode != 0600 || !strings.HasPrefix(p.Name, "deployment.json.next-") && p.Mode != 0644 {
		return upgradeFileProof{}, false, ErrService
	}
	if err := checkUpgradeSlotDirectory(root, directory); err != nil {
		return upgradeFileProof{}, false, err
	}
	st, err := root.Lstat(p.Name)
	if errors.Is(err, os.ErrNotExist) {
		return upgradeFileProof{}, false, nil
	}
	if err != nil {
		return upgradeFileProof{}, false, journalFailed("preparation_file_unconfirmed", err)
	}
	identity, ok := journalIdentity(st)
	if !ok {
		return upgradeFileProof{}, false, ErrService
	}
	if p.Inode != 0 && (p.Device != identity.device || p.Inode != identity.inode) {
		return upgradeFileProof{}, false, ErrService
	}
	p.Device, p.Inode = identity.device, identity.inode
	// Reuse the original strict bounded reader; a temp's base kind determines its
	// size bound, while the full name remains fixed to the operation UUID.
	raw, err := strictFile(root, p.Name, 8192, os.FileMode(p.Mode), p.UID, p.GID)
	if err != nil {
		return upgradeFileProof{}, false, err
	}
	if int64(len(raw)) != p.Size || sum(raw) != p.SHA256 {
		return upgradeFileProof{}, false, ErrService
	}
	now, err := root.Lstat(p.Name)
	if err != nil {
		return upgradeFileProof{}, false, journalFailed("preparation_file_unconfirmed", err)
	}
	if !os.SameFile(st, now) {
		return upgradeFileProof{}, false, ErrService
	}
	if err = checkUpgradeSlotDirectory(root, directory); err != nil {
		return upgradeFileProof{}, false, err
	}
	return p, true, nil
}

// Authority must already be durable in publication-next-cleaning. No root path
// override is added here; the fixed-root caller supplies only that sealed file.
func removeCompleteUpgradeNext(ctx context.Context, root *os.Root, directory upgradeDirectoryProof, p upgradeFileProof) error {
	if ctx == nil {
		return ErrService
	}
	if err := ctx.Err(); err != nil {
		return journalFailed("preparation_cancelled", err)
	}
	current, found, err := captureCompleteUpgradeNext(root, directory, p)
	if err != nil {
		return err
	}
	if !found || current != p {
		return ErrService
	}
	if err = ctx.Err(); err != nil {
		return journalFailed("preparation_cancelled", err)
	}
	if err = root.Remove(p.Name); err != nil {
		return journalFailed("preparation_remove_failed", err)
	}
	if err = syncDirectory(root.Name()); err != nil {
		return journalFailed("preparation_sync_failed", err)
	}
	return nil
}

// An intentionally empty stage-owned directory has no marker yet. This narrow
// primitive needs its durable directory seal and a fresh closed-empty read;
// it never relaxes the marker-last rules for a nonempty preparation.
func emptyUpgradeDirectory(root *os.Root, p upgradeDirectoryProof) error {
	if e := checkUpgradeSlotDirectory(root, p); e != nil {
		return e
	}
	dir, e := root.Open(".")
	if e != nil {
		return journalFailed("cleanup_directory_open_failed", e)
	}
	entries, e := dir.ReadDir(1)
	ce := dir.Close()
	if e != nil && !errors.Is(e, io.EOF) {
		return journalFailed("cleanup_empty_unconfirmed", e)
	}
	if ce != nil {
		return journalFailed("cleanup_directory_close_failed", ce)
	}
	if len(entries) != 0 {
		return ErrService
	}
	return checkUpgradeSlotDirectory(root, p)
}
func removeEmptyUpgradeDirectory(ctx context.Context, root *os.Root, p upgradeDirectoryProof) error {
	if ctx == nil {
		return ErrService
	}
	if e := ctx.Err(); e != nil {
		return journalFailed("cleanup_cancelled", e)
	}
	if e := emptyUpgradeDirectory(root, p); e != nil {
		return e
	}
	if e := checkUpgradeSlotDirectory(root, p); e != nil {
		return e
	}
	if e := ctx.Err(); e != nil {
		return journalFailed("cleanup_cancelled", e)
	}
	if e := os.Remove(root.Name()); e != nil {
		return journalFailed("cleanup_rmdir_failed", e)
	}
	if e := syncDirectory(filepath.Dir(root.Name())); e != nil {
		return journalFailed("cleanup_parent_sync_failed", e)
	}
	return nil
}
