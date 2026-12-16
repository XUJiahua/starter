//go:build linux && amd64

package edgeservice

import (
	"bytes"
	"math"
	"strconv"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

// Private observations, not execution authority. The fixed-root caller issues
// the dedicated-UID read under the instance lock and separately proves loaded
// unit/PID/exe/birth/UID/GID.
type ownedUIDProcesses struct {
	uid   uint32
	pids  []int
	known bool
}

func parseOwnedUIDProcesses(uid uint32, raw []byte, exitCode int) ownedUIDProcesses {
	out := ownedUIDProcesses{uid: uid}
	if uid == 0 || len(raw) > 1024 {
		return out
	}
	if exitCode == 1 && len(raw) == 0 {
		out.known = true
		return out
	}
	if exitCode != 0 || len(raw) == 0 || !bytes.HasSuffix(raw, []byte("\n")) {
		return out
	}
	lines := bytes.Split(bytes.TrimSuffix(raw, []byte("\n")), []byte("\n"))
	if len(lines) > 16 {
		return out
	}
	seen := map[int]bool{}
	for _, line := range lines {
		n, e := strconv.ParseInt(string(line), 10, 32)
		if e != nil || n < 1 || strconv.FormatInt(n, 10) != string(line) || seen[int(n)] {
			return ownedUIDProcesses{uid: uid}
		}
		seen[int(n)] = true
		out.pids = append(out.pids, int(n))
	}
	out.known = true
	return out
}
func (p ownedUIDProcesses) onlyCurrent(uid uint32, pid int) bool {
	return p.known && p.uid == uid && pid >= 0 && int64(pid) <= math.MaxInt32 && (pid == 0 && len(p.pids) == 0 || pid > 0 && len(p.pids) == 1 && p.pids[0] == pid)
}

// Computes the proposed metadata-only detach. It does not write it, change a
// journal, authorize cleanup or claim the previous process has been inspected.
func previousDiscardDeployment(d deploymentV2, j upgradeJournal, current, previous slotV2, currentPID int, processes ownedUIDProcesses) (deploymentV2, error) {
	if !d.valid() || !j.valid() || d.Version == math.MaxInt64 || d.PreviousSlot == "" || !processes.onlyCurrent(d.UID, currentPID) {
		return deploymentV2{}, ErrService
	}
	switch j.Phase {
	case "candidate-started":
		if checkSwitchSlotValues(d, j, previous, current) != nil {
			return deploymentV2{}, ErrService
		}
	case "cancelled":
		if j.Operation != "rollback" || j.CandidateOrigin != "previous-slot" || !safetyMatches(d, j) || d.Version != j.ExpectedDeploymentVersion || d.CurrentSlot != j.CurrentSlot || d.PreviousSlot != j.CandidateSlot || !journalSlotMatches(j, current, false) || !journalSlotMatches(j, previous, true) {
			return deploymentV2{}, ErrService
		}
	default:
		return deploymentV2{}, ErrService
	}
	if current.SlotID != d.CurrentSlot || previous.SlotID != d.PreviousSlot || !agentmeta.CanonicalUUID(previous.OperationID) {
		return deploymentV2{}, ErrService
	}
	next := d
	next.Version++
	next.PreviousSlot = ""
	return next, nil
}
