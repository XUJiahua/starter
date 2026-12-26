//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"strings"
	"syscall"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

type journalPending struct {
	value          upgradeJournal
	name           string
	identity       journalFileIdentity
	expected       int64
	publishedAlias bool
}

// A complete private .next left by a crash is an observation, not authority to
// replay stop/reload/start. Unknown/truncated/foreign files stay untouched.
func (h *upgradeJournalFiles) pending() (journalPending, bool, error) {
	var out journalPending
	if err := h.checkDirectory(); err != nil {
		return out, false, err
	}
	dir, err := h.root.Open(".")
	if err != nil {
		return out, false, journalFailed("pending_directory_open_failed", err)
	}
	entries, err := dir.ReadDir(3)
	closeErr := dir.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return out, false, journalFailed("pending_directory_read_failed", err)
	}
	if closeErr != nil {
		return out, false, journalFailed("pending_directory_close_failed", closeErr)
	}
	if len(entries) > 2 {
		return out, false, journalFailed("foreign_or_temporary_entry", nil)
	}
	for _, entry := range entries {
		if !entry.Type().IsRegular() {
			return out, false, journalFailed("foreign_or_temporary_entry", nil)
		}
		if entry.Name() == journalFile {
			continue
		}
		op := strings.TrimSuffix(strings.TrimPrefix(entry.Name(), "upgrade-"), ".next")
		if entry.Name() != "upgrade-"+op+".next" || !agentmeta.CanonicalUUID(op) || out.name != "" {
			return out, false, journalFailed("foreign_or_temporary_entry", nil)
		}
		out.name = entry.Name()
	}
	if out.name == "" {
		return out, false, nil
	}
	var current upgradeJournal
	var currentID journalFileIdentity
	found := false
	links := uint64(1)
	st, e := h.root.Lstat(journalFile)
	if e == nil {
		if !st.Mode().IsRegular() {
			return out, false, journalFailed("pending_target_rejected", nil)
		}
		links = uint64(st.Sys().(*syscall.Stat_t).Nlink)
		if links != 1 && links != 2 {
			return out, false, journalFailed("pending_target_rejected", nil)
		}
		current, currentID, found, e = h.readNamed(journalFile, links)
	} else if !errors.Is(e, os.ErrNotExist) {
		return out, false, journalFailed("pending_target_unconfirmed", e)
	}
	if e != nil && !errors.Is(e, os.ErrNotExist) {
		return out, false, e
	}
	value, identity, present, err := h.readNamed(out.name, links)
	if err != nil || !present {
		if err == nil {
			err = ErrService
		}
		return out, false, journalFailed("pending_content_unconfirmed", err)
	}
	if out.name != "upgrade-"+value.OperationID+".next" {
		return out, false, journalFailed("pending_operation_mismatch", nil)
	}
	out.value = value
	out.identity = identity
	if links == 2 {
		a, _ := json.Marshal(current)
		b, _ := json.Marshal(value)
		if !found || currentID != identity || !bytes.Equal(a, b) {
			return out, false, journalFailed("pending_alias_unconfirmed", nil)
		}
		out.expected = current.Version
		out.publishedAlias = true
	} else {
		if err = journalSuccessor(current, value, current.Version); err != nil {
			return out, false, err
		}
		out.expected = current.Version
	}
	return out, true, nil
}
func (h *upgradeJournalFiles) InspectPending() (upgradeJournal, bool, error) {
	h.mu.Lock()
	defer h.mu.Unlock()
	p, found, err := h.pending()
	return p.value, found, err
}

// The fixed native inspector must supply the physical facts; this method only
// confirms already-complete bytes or removes the exact published temp alias.
// It executes no service action and cannot manufacture an old PID's exit.
func (h *upgradeJournalFiles) ConfirmPending(ctx context.Context, expected int64, operation string, observed upgradeObservation) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if ctx == nil {
		return ErrService
	}
	if err := ctx.Err(); err != nil {
		return journalFailed("cancelled", err)
	}
	p, found, err := h.pending()
	if err != nil {
		return err
	}
	if !found || expected != p.expected || operation != p.value.OperationID {
		return errJournalVersion
	}
	if p.publishedAlias {
		if err = h.removeOwnTemp(p.name, p.identity); err != nil {
			return err
		}
		if err = ctx.Err(); err != nil {
			return journalFailed("pending_result_unknown", err)
		}
		return nil
	}
	if decision := decideUpgrade(p.value, observed); decision.NextAction == "inspect_service_without_replaying" {
		return journalFailed("pending_physical_state_unconfirmed", nil)
	}
	file, err := h.root.OpenFile(p.name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return journalFailed("pending_sync_open_failed", err)
	}
	err = file.Sync()
	closeErr := file.Close()
	if err != nil {
		return journalFailed("pending_sync_failed", err)
	}
	if closeErr != nil {
		return journalFailed("pending_close_failed", closeErr)
	}
	if err = ctx.Err(); err != nil {
		return journalFailed("cancelled_before_publication", err)
	}
	if err = h.checkDirectory(); err != nil {
		return err
	}
	if expected == 0 {
		if err = h.root.Link(p.name, journalFile); err != nil {
			return journalFailed("initial_publication_failed", err)
		}
		if err = h.removeOwnTemp(p.name, p.identity); err != nil {
			return err
		}
	} else {
		if err = h.root.Rename(p.name, journalFile); err != nil {
			return journalFailed("publication_failed", err)
		}
		if err = h.sync(); err != nil {
			return err
		}
	}
	if err = ctx.Err(); err != nil {
		return journalFailed("publication_result_unknown", err)
	}
	return nil
}
