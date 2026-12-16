//go:build linux && amd64

package tunnel

import (
	"sort"
	"strconv"
	"strings"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

type nativeMaintenanceObservation struct {
	Stage                    string `json:"stage"`
	Version                  int64  `json:"version"`
	JournalVersion           int64  `json:"journalVersion"`
	CurrentSlot              string `json:"currentSlot"`
	PreviousSlot             string `json:"previousSlot"`
	MainPID                  int    `json:"mainPid"`
	NonceHash                string `json:"nonceHash"`
	SlotCount                int    `json:"slotCount"`
	AgentVersion             int64  `json:"agentVersion"`
	ApprovalVersion          int64  `json:"approvalVersion"`
	Generation               int64  `json:"generation"`
	AccessVerified           bool   `json:"accessVerified"`
	SecurityPreserved        bool   `json:"securityPreserved"`
	CredentialPreserved      bool   `json:"credentialPreserved"`
	RetiredAbsenceVerified   bool   `json:"retiredAbsenceVerified"`
	CandidateAbsenceVerified bool   `json:"candidateAbsenceVerified"`
}
type nativeMaintenanceReport struct {
	Format                string                         `json:"format"`
	CurrentBuildID        string                         `json:"currentBuildId"`
	CurrentSlot           string                         `json:"currentSlot"`
	RetiredSlot           string                         `json:"retiredSlot"`
	CandidateSlot         string                         `json:"candidateSlot"`
	DiscardOperation      string                         `json:"discardOperation"`
	StageOperation        string                         `json:"stageOperation"`
	NormalProcessGuard    string                         `json:"normalProcessGuard"`
	ExtraProcessRejection string                         `json:"extraProcessRejection"`
	Observations          []nativeMaintenanceObservation `json:"observations"`
}

// Pure finite consumers shared with the real fixture. They grant no service
// authority and perform no fixed-root reads, command execution or mutation.
func nativeMaintenanceDeployment(raw []byte, pinned nativeUpgradeDeployment, version int64, previous string) (nativeUpgradeDeployment, bool) {
	var actual nativeUpgradeDeployment
	if len(raw) == 0 || len(raw) > 8192 || version < 1 || !agentmeta.CanonicalUUID(pinned.InstanceID) || !agentmeta.CanonicalUUID(pinned.CurrentSlot) || previous != "" && (!agentmeta.CanonicalUUID(previous) || previous == pinned.CurrentSlot) || httpinput.Decode(raw, &actual) != nil {
		return actual, false
	}
	want := pinned
	want.Version = version
	want.PreviousSlot = previous
	return actual, actual == want
}
func nativeMaintenanceSlotCount(names, current, other string) (int, bool) {
	if len(names) > 1024 || !agentmeta.CanonicalUUID(current) || other != "" && (!agentmeta.CanonicalUUID(other) || other == current) {
		return 0, false
	}
	slots := []string{current}
	if other != "" {
		slots = append(slots, other)
	}
	sort.Strings(slots)
	return len(slots), names == strings.Join(slots, "\n")+"\n"
}
func nativeMaintenanceRetainsCurrent(baseline, next nativeMaintenanceObservation) bool {
	return agentmeta.CanonicalUUID(next.CurrentSlot) && next.CurrentSlot == baseline.CurrentSlot && next.MainPID > 0 && next.MainPID <= 0x7fffffff && next.MainPID == baseline.MainPID && agentmeta.Digest(next.NonceHash, 32) && next.NonceHash == baseline.NonceHash && next.AgentVersion > 0 && next.AgentVersion == baseline.AgentVersion && next.ApprovalVersion > 0 && next.ApprovalVersion == baseline.ApprovalVersion && next.Generation > 0 && next.Generation == baseline.Generation && next.AccessVerified && next.SecurityPreserved && next.CredentialPreserved
}
func nativeDiscardPreviousArgs(version, journalVersion int64, operation, slot, sha string) ([]string, error) {
	if version < 1 || journalVersion < 1 || !agentmeta.CanonicalUUID(operation) || !agentmeta.CanonicalUUID(slot) || !agentmeta.Digest(sha, 32) {
		return nil, ErrInvalid
	}
	return []string{"-version", strconv.FormatInt(version, 10), "-journal-version", strconv.FormatInt(journalVersion, 10), "-operation", operation, "-slot", slot, "-binary-sha256", sha, "-approve-discard-previous"}, nil
}
