//go:build linux && amd64

package edgeservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"sync"
	"syscall"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

const journalFile = "upgrade.json"

type journalFailure struct {
	code  string
	cause error
}

func (e *journalFailure) Error() string {
	return "local upgrade journal " + e.code + "; inspect service status"
}
func (e *journalFailure) Unwrap() error { return e.cause }
func (e *journalFailure) Is(target error) bool {
	return target == ErrService || errors.Is(e.cause, target)
}
func journalFailed(code string, cause error) error {
	if cause == nil {
		cause = ErrService
	}
	return &journalFailure{code, cause}
}

type journalFileIdentity struct {
	device, inode uint64
	uid, gid      uint32
	mode          os.FileMode
}

func journalIdentity(st os.FileInfo) (journalFileIdentity, bool) {
	raw, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return journalFileIdentity{}, false
	}
	return journalFileIdentity{uint64(raw.Dev), raw.Ino, raw.Uid, raw.Gid, st.Mode()}, true
}

// root is an internal FD seam, not an install-root option. The only production
// factory below validates the fixed UUID root and owns the original instance
// flock until Close. Tests construct an owned private FD, never relax that gate.
type upgradeJournalFiles struct {
	mu       sync.Mutex
	root     *os.Root
	identity journalFileIdentity
	instance string
	unlock   func()
}

func openUpgradeJournal(id string) (*upgradeJournalFiles, error) {
	if !agentmeta.CanonicalUUID(id) {
		return nil, ErrService
	}
	if !supported() {
		return nil, ErrUnsupported
	}
	unlock, err := lockInstance(id)
	if err != nil {
		return nil, err
	}
	h, err := openUpgradeJournalLocked(id)
	if err != nil {
		unlock()
		return nil, err
	}
	h.unlock = unlock
	return h, nil
}

// Caller owns the original instance flock for the full local operation.
func openUpgradeJournalLocked(id string) (*upgradeJournalFiles, error) {
	if !agentmeta.CanonicalUUID(id) || !supported() {
		return nil, ErrService
	}
	path := "/etc/starteredge/" + id + "/journal"
	if directory(path, 0700, 0, 0, false) != nil {
		return nil, ErrService
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, journalFailed("open_failed", err)
	}
	st, err := root.Stat(".")
	if err != nil {
		root.Close()
		return nil, journalFailed("stat_failed", err)
	}
	identity, ok := journalIdentity(st)
	if !ok || identity.uid != 0 || identity.gid != 0 || st.Mode() != os.ModeDir|0700 {
		root.Close()
		return nil, ErrService
	}
	return &upgradeJournalFiles{root: root, identity: identity, instance: id}, nil
}
func (h *upgradeJournalFiles) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	err := h.root.Close()
	if h.unlock != nil {
		h.unlock()
		h.unlock = nil
	}
	if err != nil {
		return journalFailed("close_failed", err)
	}
	return nil
}
func (h *upgradeJournalFiles) checkDirectory() error {
	st, err := h.root.Stat(".")
	if err != nil {
		return journalFailed("directory_unconfirmed", err)
	}
	id, ok := journalIdentity(st)
	if !ok || id != h.identity || st.Mode() != os.ModeDir|0700 {
		return journalFailed("directory_identity_changed", nil)
	}
	path, err := os.Lstat(h.root.Name())
	if err != nil {
		return journalFailed("directory_path_unconfirmed", err)
	}
	named, ok := journalIdentity(path)
	if !ok || named != id {
		return journalFailed("directory_path_changed", nil)
	}
	return nil
}
func (h *upgradeJournalFiles) closedDirectory() error {
	if err := h.checkDirectory(); err != nil {
		return err
	}
	f, err := h.root.Open(".")
	if err != nil {
		return journalFailed("directory_open_failed", err)
	}
	defer f.Close()
	entries, err := f.ReadDir(2)
	if err != nil && !errors.Is(err, io.EOF) {
		return journalFailed("directory_read_failed", err)
	}
	if len(entries) > 1 || len(entries) == 1 && (entries[0].Name() != journalFile || !entries[0].Type().IsRegular()) {
		return journalFailed("foreign_or_temporary_entry", nil)
	}
	return nil
}
func (h *upgradeJournalFiles) readOnly() (upgradeJournal, journalFileIdentity, bool, error) {
	return h.readNamed(journalFile, 1)
}
func (h *upgradeJournalFiles) readNamed(name string, links uint64) (upgradeJournal, journalFileIdentity, bool, error) {
	var value upgradeJournal
	f, err := h.root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if errors.Is(err, os.ErrNotExist) {
		return value, journalFileIdentity{}, false, nil
	}
	if err != nil {
		return value, journalFileIdentity{}, false, journalFailed("open_failed", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return value, journalFileIdentity{}, false, journalFailed("stat_failed", err)
	}
	identity, ok := journalIdentity(st)
	if !ok || st.Mode() != 0600 || identity.uid != h.identity.uid || identity.gid != h.identity.gid || st.Sys().(*syscall.Stat_t).Nlink != links || st.Size() < 1 || st.Size() > journalLimit {
		return value, identity, false, journalFailed("file_metadata_rejected", nil)
	}
	raw, err := io.ReadAll(io.LimitReader(f, journalLimit+1))
	if err != nil {
		return value, identity, false, journalFailed("read_failed", err)
	}
	if len(raw) > journalLimit || int64(len(raw)) != st.Size() || httpinput.Decode(raw, &value) != nil || !value.valid() || value.InstanceID != h.instance {
		return upgradeJournal{}, identity, false, journalFailed("content_rejected", nil)
	}
	canonical, err := json.Marshal(value)
	if err != nil || !bytes.Equal(raw, canonical) {
		return upgradeJournal{}, identity, false, journalFailed("noncanonical_content", nil)
	}
	return value, identity, true, nil
}
func (h *upgradeJournalFiles) Read() (upgradeJournal, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := h.closedDirectory(); err != nil {
		return upgradeJournal{}, false, err
	}
	value, _, found, err := h.readOnly()
	return value, found, err
}
func (h *upgradeJournalFiles) sync() error {
	f, err := h.root.OpenFile(".", os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return journalFailed("directory_sync_open_failed", err)
	}
	err = f.Sync()
	closeErr := f.Close()
	if err != nil {
		return journalFailed("directory_sync_failed", err)
	}
	if closeErr != nil {
		return journalFailed("directory_close_failed", closeErr)
	}
	return nil
}

// A completed rename followed by an uncertain directory Sync returns failure;
// it does not roll back or delete the published record. Status must read it.
func (h *upgradeJournalFiles) Write(ctx context.Context, expected int64, next upgradeJournal) (outErr error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx == nil {
		return ErrService
	}
	if err := ctx.Err(); err != nil {
		return journalFailed("cancelled", err)
	}
	next.CleanupFiles = append([]upgradeFileProof(nil), next.CleanupFiles...)
	if next.StagePreparation != nil {
		copy := *next.StagePreparation
		next.StagePreparation = &copy
	}
	if next.PublicationPreparation != nil {
		copy := *next.PublicationPreparation
		next.PublicationPreparation = &copy
	}
	if next.NextCleanup != nil {
		copy := *next.NextCleanup
		next.NextCleanup = &copy
	}
	if err := h.closedDirectory(); err != nil {
		return err
	}
	old, oldID, found, err := h.readOnly()
	if err != nil {
		return err
	}
	if found != (expected > 0) {
		return errJournalVersion
	}
	if next.InstanceID != h.instance {
		return ErrService
	}
	if err = journalSuccessor(old, next, expected); err != nil {
		return err
	}
	raw, err := json.Marshal(next)
	if err != nil || len(raw) > journalLimit {
		return journalFailed("content_rejected", nil)
	}
	if err = ctx.Err(); err != nil {
		return journalFailed("cancelled", err)
	}
	name := "upgrade-" + next.OperationID + ".next"
	f, err := h.root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return journalFailed("temporary_create_failed", err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return journalFailed("temporary_stat_failed", err)
	}
	created, ok := journalIdentity(st)
	if !ok || created.uid != h.identity.uid || !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink != 1 {
		f.Close()
		return journalFailed("temporary_identity_unconfirmed", nil)
	}
	pending, closed := true, false
	defer func() {
		if !closed {
			if e := f.Close(); e != nil {
				outErr = errors.Join(outErr, journalFailed("temporary_close_failed", e))
			}
		}
		if pending {
			if e := h.removeOwnTemp(name, created); e != nil {
				outErr = errors.Join(outErr, e)
			}
		}
	}()
	// Only this O_EXCL-created fd is normalized; existing/foreign objects are
	// never chmod/chowned. Explicit mode also survives a stricter caller umask.
	if err = f.Chown(int(h.identity.uid), int(h.identity.gid)); err != nil {
		return journalFailed("temporary_owner_failed", err)
	}
	created.uid = h.identity.uid
	created.gid = h.identity.gid
	if err = f.Chmod(0600); err != nil {
		return journalFailed("temporary_mode_failed", err)
	}
	created.mode = 0600
	confirmed, e := f.Stat()
	if e != nil {
		return journalFailed("temporary_stat_failed", e)
	}
	identity, valid := journalIdentity(confirmed)
	if !valid || identity != created || confirmed.Sys().(*syscall.Stat_t).Nlink != 1 {
		return journalFailed("temporary_identity_unconfirmed", nil)
	}
	if n, e := f.Write(raw); e != nil {
		return journalFailed("temporary_write_failed", e)
	} else if n != len(raw) {
		return journalFailed("temporary_write_short", io.ErrShortWrite)
	}
	if err = f.Sync(); err != nil {
		return journalFailed("temporary_sync_failed", err)
	}
	if err = f.Close(); err != nil {
		closed = true
		return journalFailed("temporary_close_failed", err)
	}
	closed = true
	if err = h.checkDirectory(); err != nil {
		return err
	}
	current, currentID, currentFound, err := h.readOnly()
	if err != nil {
		return err
	}
	a, _ := json.Marshal(old)
	b, _ := json.Marshal(current)
	if currentFound != found || found && (currentID != oldID || !bytes.Equal(a, b)) {
		return errJournalVersion
	}
	if err = ctx.Err(); err != nil {
		return journalFailed("cancelled_before_publication", err)
	}
	if !found {
		// Initial publication cannot replace a concurrent/foreign existing target.
		if err = h.root.Link(name, journalFile); err != nil {
			return journalFailed("initial_publication_failed", err)
		}
		pending = false
		if err = h.removeOwnTemp(name, created); err != nil {
			return err
		}
	} else {
		// Original instance flock protects this expected-version replacement.
		if err = h.root.Rename(name, journalFile); err != nil {
			return journalFailed("publication_failed", err)
		}
		pending = false
		if err = h.sync(); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return journalFailed("publication_result_unknown", err)
	}
	return nil
}
func (h *upgradeJournalFiles) removeOwnTemp(name string, expected journalFileIdentity) error {
	st, err := h.root.Lstat(name)
	if err != nil {
		return journalFailed("temporary_cleanup_unconfirmed", err)
	}
	actual, ok := journalIdentity(st)
	if !ok || actual != expected || !st.Mode().IsRegular() || st.Sys().(*syscall.Stat_t).Nlink < 1 || st.Sys().(*syscall.Stat_t).Nlink > 2 {
		return journalFailed("temporary_cleanup_identity_changed", nil)
	}
	if err = h.root.Remove(name); err != nil {
		return journalFailed("temporary_cleanup_failed", err)
	}
	return h.sync()
}

// requireRecord is the common executor read boundary, not IO authority.
func (h *upgradeJournalFiles) requireRecord() (upgradeJournal, error) {
	j, found, err := h.Read()
	if err != nil {
		return upgradeJournal{}, err
	}
	if !found {
		return upgradeJournal{}, ErrService
	}
	return j, nil
}
