package edgeservice

import (
	"encoding/json"
	"errors"
	"math"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

const journalFormat = "starter-edge-upgrade-journal/v1"
const journalLimit = 8192

type upgradeFileProof struct {
	Name   string `json:"name"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
	Mode   uint32 `json:"mode"`
	UID    uint32 `json:"uid"`
	GID    uint32 `json:"gid"`
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
}
type upgradeDirectoryProof struct {
	Device uint64 `json:"device"`
	Inode  uint64 `json:"inode"`
	UID    uint32 `json:"uid"`
	GID    uint32 `json:"gid"`
	Mode   uint32 `json:"mode"`
}
type upgradeJournal struct {
	Format                    string                         `json:"format"`
	InstanceID                string                         `json:"instanceId"`
	OperationID               string                         `json:"operationId"`
	Version                   int64                          `json:"version"`
	ExpectedDeploymentVersion int64                          `json:"expectedDeploymentVersion"`
	TargetDeploymentVersion   int64                          `json:"targetDeploymentVersion"`
	Operation                 string                         `json:"operation"`
	CandidateOrigin           string                         `json:"candidateOrigin"`
	CurrentSlot               string                         `json:"currentSlot"`
	CandidateSlot             string                         `json:"candidateSlot"`
	CurrentSHA                string                         `json:"currentSHA256"`
	CandidateSHA              string                         `json:"candidateSHA256"`
	CurrentUnitSHA            string                         `json:"currentUnitSHA256"`
	CandidateUnitSHA          string                         `json:"candidateUnitSHA256"`
	SecurityVersion           int64                          `json:"securityVersion"`
	ConfigSHA                 string                         `json:"configSHA256"`
	LegacyConfigSHA           string                         `json:"legacyConfigSHA256"`
	CAHash                    string                         `json:"caSHA256"`
	SecurityDigest            string                         `json:"securityDigest"`
	CatalogRevision           int64                          `json:"catalogRevision"`
	CatalogDigest             string                         `json:"catalogDigest"`
	OldPID                    int                            `json:"oldPID"`
	OldProcessSHA             string                         `json:"oldProcessSHA256"`
	ServiceUID                uint32                         `json:"serviceUID"`
	ServiceGID                uint32                         `json:"serviceGID"`
	CleanupDirectory          upgradeDirectoryProof          `json:"cleanupDirectory"`
	CleanupFiles              []upgradeFileProof             `json:"cleanupFiles"`
	Phase                     string                         `json:"phase"`
	StagePreparation          *upgradeStagePreparation       `json:"stagePreparation,omitempty"`
	PublicationPreparation    *upgradePublicationPreparation `json:"publicationPreparation,omitempty"`
	NextCleanup               *upgradeNextCleanup            `json:"nextCleanup,omitempty"`
}

func (j upgradeJournal) valid() bool {
	if j.Format != journalFormat || !agentmeta.CanonicalUUID(j.InstanceID) || !agentmeta.CanonicalUUID(j.OperationID) || !agentmeta.CanonicalUUID(j.CurrentSlot) || !agentmeta.CanonicalUUID(j.CandidateSlot) || j.CurrentSlot == j.CandidateSlot || j.Version < 1 || j.ExpectedDeploymentVersion < 1 || j.ExpectedDeploymentVersion == math.MaxInt64 || j.TargetDeploymentVersion != j.ExpectedDeploymentVersion+1 || j.SecurityVersion < 1 || j.CatalogRevision < 0 || j.OldPID < 0 || int64(j.OldPID) > math.MaxInt32 || j.ServiceUID == 0 || j.ServiceGID == 0 {
		return false
	}
	for _, hash := range []string{j.CurrentSHA, j.CandidateSHA, j.CurrentUnitSHA, j.CandidateUnitSHA, j.ConfigSHA, j.CAHash, j.SecurityDigest} {
		if !agentmeta.Digest(hash, 32) {
			return false
		}
	}
	if (j.CurrentUnitSHA == j.CandidateUnitSHA) != (j.Operation == "discard-previous") || j.CatalogRevision == 0 && j.CatalogDigest != "" || j.CatalogRevision > 0 && !agentmeta.Digest(j.CatalogDigest, 32) {
		return false
	}
	if j.OldPID == 0 {
		if j.OldProcessSHA != "" {
			return false
		}
	} else if !agentmeta.Digest(j.OldProcessSHA, 32) {
		return false
	}
	switch j.Operation {
	case "adopt":
		if j.CandidateOrigin != "adopt-copy" || j.CurrentSHA != j.CandidateSHA || !agentmeta.Digest(j.LegacyConfigSHA, 32) {
			return false
		}
	case "upgrade":
		if j.CandidateOrigin != "new-slot" || j.CurrentSHA == j.CandidateSHA || j.LegacyConfigSHA != "" || j.CatalogRevision == 0 {
			return false
		}
	case "rollback":
		if j.CandidateOrigin != "previous-slot" || j.CurrentSHA == j.CandidateSHA || j.LegacyConfigSHA != "" || j.CatalogRevision == 0 {
			return false
		}
	case "discard-previous":
		if j.CandidateOrigin != "retained-previous" || j.CurrentSHA == j.CandidateSHA || j.LegacyConfigSHA != "" || j.PublicationPreparation == nil {
			return false
		}
	default:
		return false
	}
	if !j.validPreparation() {
		return false
	}
	if !j.validCleanup() {
		return false
	}
	return phaseIndex(j.Operation, j.Phase) > 0
}
func phaseIndex(operation, phase string) int {
	if phase == "publication-next-cleaning" && operation != "adopt" {
		return 14
	}
	if operation == "discard-previous" {
		switch phase {
		case "discard-planned":
			return 10
		case "discard-detached":
			return 11
		case "discard-cleaning":
			return 12
		case "discarded":
			return 13
		}
		return 0
	}
	if operation == "upgrade" {
		if phase == "stage-planned" {
			return 8
		}
		if phase == "stage-owned" {
			return 9
		}
	}
	if operation == "adopt" {
		switch phase {
		case "adopt-planned":
			return 1
		case "adopt-slot-copied":
			return 2
		case "adopt-security-copied":
			return 3
		case "adopt-published":
			return 4
		case "adopt-reloaded":
			return 5
		case "legacy-cleaning":
			return 6
		case "adopted":
			return 7
		}
		return 0
	}
	switch phase {
	case "staged":
		return 1
	case "old-stopped":
		return 2
	case "published":
		return 3
	case "reloaded":
		return 4
	case "candidate-started":
		return 5
	case "cancelling":
		if operation == "upgrade" {
			return 6
		}
	case "cancelled":
		return 7
	}
	return 0
}
func (j upgradeJournal) validCleanup() bool {
	if j.StagePreparation != nil && (j.Phase == "stage-planned" || j.Phase == "stage-owned" || j.Phase == "cancelling" || j.Phase == "cancelled") {
		return j.plannedCleanup()
	}
	if j.Operation == "rollback" {
		return len(j.CleanupFiles) == 0 && j.CleanupDirectory == (upgradeDirectoryProof{})
	}
	d := j.CleanupDirectory
	if d.Inode == 0 || d.UID != 0 || d.GID != j.ServiceGID || d.Mode != 0750 {
		return false
	}
	names := []string{"starteredge", "slot.json", "preparation.json"}
	if j.Operation == "adopt" {
		names = []string{"starteredge", "edge.json", "control-ca.pem", "service.json", "preparation.json"}
	}
	if len(j.CleanupFiles) != len(names) {
		return false
	}
	for i, p := range j.CleanupFiles {
		if p.Name != names[i] || p.Inode == 0 || p.UID != 0 || !agentmeta.Digest(p.SHA256, 32) || p.Size < 1 || p.Size > proofLimit(p.Name) {
			return false
		}
		mode, gid := uint32(0600), uint32(0)
		switch p.Name {
		case "starteredge":
			mode = 0755
			gid = j.ServiceGID
			if p.SHA256 != mapBinarySHA(j) {
				return false
			}
		case "edge.json":
			mode = 0640
			gid = j.ServiceGID
			if p.SHA256 != j.LegacyConfigSHA {
				return false
			}
		case "control-ca.pem":
			mode = 0640
			gid = j.ServiceGID
			if p.SHA256 != j.CAHash {
				return false
			}
		}
		if p.Mode != mode || p.GID != gid {
			return false
		}
	}
	return true
}
func mapBinarySHA(j upgradeJournal) string {
	if j.Operation == "adopt" {
		return j.CurrentSHA
	}
	return j.CandidateSHA
}
func proofLimit(name string) int64 {
	switch name {
	case "starteredge":
		return 16 << 20
	case "edge.json":
		return 32768
	case "control-ca.pem":
		return 1 << 20
	case "slot.json", "service.json":
		return 8192
	case "preparation.json":
		return 2048
	}
	return 0
}

var errJournalVersion = errors.New("local upgrade journal version changed; inspect service status")

func journalInitial(j upgradeJournal) bool {
	if j.Operation == "adopt" {
		return j.Phase == "adopt-planned"
	}
	if j.Operation == "discard-previous" {
		return j.Phase == "discard-planned"
	}
	if j.StagePreparation != nil {
		return j.Phase == "stage-planned"
	}
	return j.Phase == "staged"
}

// This validates only persistence semantics, NOT physical process facts. The
// fixed-path native executor must additionally inspect every syscall boundary.
func journalSuccessor(old, next upgradeJournal, expected int64) error {
	if !next.valid() {
		return ErrService
	}
	if expected == 0 {
		if old.Version != 0 || next.Version != 1 || !journalInitial(next) {
			return errJournalVersion
		}
		return nil
	}
	if !old.valid() || old.Version != expected || expected == math.MaxInt64 || next.Version != expected+1 {
		return errJournalVersion
	}
	if old.InstanceID != next.InstanceID {
		return ErrService
	}
	if old.OperationID != next.OperationID {
		if next.Operation == "adopt" || next.Operation == "upgrade" && (next.CandidateSlot == old.CurrentSlot || next.CandidateSlot == old.CandidateSlot) {
			return ErrService
		}
		version, slot, sha, unit := old.TargetDeploymentVersion, old.CandidateSlot, old.CandidateSHA, old.CandidateUnitSHA
		previous, previousSHA := old.CurrentSlot, old.CurrentSHA
		switch old.Phase {
		case "candidate-started":
		case "adopted":
			previous, previousSHA = "", ""
		case "cancelled":
			version, slot, sha, unit = old.ExpectedDeploymentVersion, old.CurrentSlot, old.CurrentSHA, old.CurrentUnitSHA
			previous, previousSHA = "", ""
			if old.CandidateOrigin == "previous-slot" {
				previous, previousSHA = old.CandidateSlot, old.CandidateSHA
			}
		case "discarded":
			version, slot, sha, unit = old.TargetDeploymentVersion, old.CurrentSlot, old.CurrentSHA, old.CurrentUnitSHA
			previous, previousSHA = "", ""
		case "published", "reloaded":
			if next.Operation != "rollback" {
				return ErrService
			}
		default:
			return ErrService
		}
		if !journalInitial(next) || next.ExpectedDeploymentVersion != version || next.CurrentSlot != slot || next.CurrentSHA != sha || next.CurrentUnitSHA != unit || next.SecurityVersion < old.SecurityVersion || next.CatalogRevision < old.CatalogRevision {
			return ErrService
		}
		if (next.Operation == "discard-previous" || next.Operation == "rollback") && (previous == "" || next.CandidateSlot != previous || next.CandidateSHA != previousSHA) {
			return ErrService
		}
		if next.SecurityVersion == old.SecurityVersion && (next.ConfigSHA != old.ConfigSHA || next.CAHash != old.CAHash || next.SecurityDigest != old.SecurityDigest) {
			return ErrService
		}
		if next.CatalogRevision == old.CatalogRevision && next.CatalogDigest != old.CatalogDigest {
			return ErrService
		}
		return nil
	}
	legal := false
	check := next
	if old.Phase == "publication-next-cleaning" && old.NextCleanup != nil && next.Phase == old.NextCleanup.ResumePhase && next.NextCleanup == nil {
		legal = true
		check.NextCleanup = old.NextCleanup
	} else if (old.Phase == "old-stopped" || old.Phase == "discard-planned") && next.Phase == "publication-next-cleaning" && next.NextCleanup != nil && next.NextCleanup.ResumePhase == old.Phase {
		legal = true
		check.NextCleanup = old.NextCleanup
	} else if old.Operation == "discard-previous" {
		legal = phaseIndex(old.Operation, next.Phase) == phaseIndex(old.Operation, old.Phase)+1 && old.Phase != "discarded"
	} else if old.Phase == "stage-planned" {
		legal = next.Phase == "stage-owned" || next.Phase == "cancelled"
		if next.Phase == "stage-owned" {
			check.CleanupDirectory = old.CleanupDirectory
		}
	} else if old.Phase == "stage-owned" {
		legal = next.Phase == "staged" || next.Phase == "cancelling"
		check.CleanupFiles = old.CleanupFiles
	} else if old.Operation == "adopt" {
		legal = phaseIndex(old.Operation, next.Phase) == phaseIndex(old.Operation, old.Phase)+1 && old.Phase != "adopted"
	} else {
		switch old.Phase {
		case "staged":
			legal = next.Phase == "old-stopped" || old.Operation == "upgrade" && next.Phase == "cancelling" || old.Operation == "rollback" && next.Phase == "cancelled"
		case "old-stopped":
			legal = next.Phase == "published" || old.Operation == "upgrade" && next.Phase == "cancelling" || old.Operation == "rollback" && next.Phase == "cancelled"
		case "published":
			legal = next.Phase == "reloaded"
		case "reloaded":
			legal = next.Phase == "candidate-started"
		case "cancelling":
			legal = next.Phase == "cancelled"
		}
	}
	if !legal {
		return ErrService
	}
	check.Version = old.Version
	check.Phase = old.Phase
	a, _ := json.Marshal(old)
	b, _ := json.Marshal(check)
	if string(a) != string(b) {
		return ErrService
	}
	return nil
}

type upgradeObservation struct {
	InstanceID                                                     string
	SecurityVersion                                                int64
	ConfigSHA, CAHash, SecurityDigest                              string
	LegacyConfigSHA                                                string
	UnitSHA                                                        string
	RecordVersion                                                  int64
	RecordSlot                                                     string
	CurrentSHA, CandidateSHA                                       string
	ProcessState                                                   string // current, candidate, inactive, unknown
	PID                                                            int
	ProcessSHA                                                     string
	OldProcessGone                                                 bool
	CandidateComplete, SecurityComplete                            bool
	CandidatePreparationVerified, SecurityPreparationVerified      bool
	CleanupComplete, RemainingCleanupVerified                      bool
	PublicationKnown, PublicationOld, PublicationNew, PreparedNext bool
}
type upgradeDecision struct {
	Code, NextAction string
	Running          bool
}

func decideUpgrade(j upgradeJournal, o upgradeObservation) upgradeDecision {
	blocked := func(code string) upgradeDecision {
		return upgradeDecision{Code: code, NextAction: "inspect_service_without_replaying"}
	}
	currentMatch, candidateMatch := o.CurrentSHA == j.CurrentSHA, o.CandidateSHA == j.CandidateSHA
	if j.Operation == "adopt" && j.Phase == "adopt-planned" && !o.CandidateComplete && o.CandidatePreparationVerified && o.CandidateSHA == "" {
		candidateMatch = true
	}
	if j.Operation == "adopt" && (j.Phase == "legacy-cleaning" || j.Phase == "adopted") && (o.RemainingCleanupVerified || o.CleanupComplete) && o.CurrentSHA == "" {
		currentMatch = true
	}
	if (j.CandidateOrigin == "new-slot" && (j.Phase == "cancelling" || j.Phase == "cancelled") || j.Operation == "discard-previous" && (j.Phase == "discard-cleaning" || j.Phase == "discarded")) && (o.RemainingCleanupVerified || o.CleanupComplete) && o.CandidateSHA == "" {
		candidateMatch = true
	}
	if j.StagePreparation != nil && (j.Phase == "stage-planned" || j.Phase == "stage-owned") && o.CandidatePreparationVerified && !o.CandidateComplete && o.CandidateSHA == "" {
		candidateMatch = true
	}
	if o.CleanupComplete && (j.Operation == "adopt" && o.CurrentSHA != "" || j.CandidateOrigin == "new-slot" && o.CandidateSHA != "") {
		return blocked("upgrade_cleanup_absence_inconsistent")
	}
	if !j.valid() || o.InstanceID != j.InstanceID || !currentMatch || !candidateMatch {
		return blocked("upgrade_identity_unconfirmed")
	}
	configMatch, legacyMatch := o.ConfigSHA == j.ConfigSHA, true
	if j.Operation == "adopt" {
		legacyMatch = o.LegacyConfigSHA == j.LegacyConfigSHA
		if (j.Phase == "adopt-planned" || j.Phase == "adopt-slot-copied") && !o.SecurityComplete && o.SecurityPreparationVerified && o.ConfigSHA == "" {
			configMatch = true
		}
		if (j.Phase == "legacy-cleaning" || j.Phase == "adopted") && (o.RemainingCleanupVerified || o.CleanupComplete) && o.LegacyConfigSHA == "" {
			legacyMatch = true
		}
		if o.CleanupComplete && o.LegacyConfigSHA != "" {
			legacyMatch = false
		}
	}
	if o.SecurityVersion != j.SecurityVersion || !configMatch || !legacyMatch || o.CAHash != j.CAHash || o.SecurityDigest != j.SecurityDigest {
		return blocked("upgrade_security_changed")
	}
	if o.ProcessState == "unknown" || o.PID < 0 || int64(o.PID) > math.MaxInt32 {
		return blocked("upgrade_process_unconfirmed")
	}
	before := o.UnitSHA == j.CurrentUnitSHA && o.RecordVersion == j.ExpectedDeploymentVersion && o.RecordSlot == j.CurrentSlot
	after := o.UnitSHA == j.CandidateUnitSHA && o.RecordVersion == j.TargetDeploymentVersion && o.RecordSlot == j.CandidateSlot
	inactive := o.ProcessState == "inactive" && o.PID == 0 && o.ProcessSHA == "" && o.OldProcessGone
	current := o.ProcessState == "current" && j.OldPID > 0 && o.PID == j.OldPID && o.ProcessSHA == j.OldProcessSHA && !o.OldProcessGone
	terminalCurrent := o.ProcessState == "current" && o.PID > 0 && agentmeta.Digest(o.ProcessSHA, 32) && (current || o.OldProcessGone && o.ProcessSHA != j.OldProcessSHA)
	candidate := o.ProcessState == "candidate" && o.PID > 0 && agentmeta.Digest(o.ProcessSHA, 32) && o.ProcessSHA != j.OldProcessSHA && o.OldProcessGone
	known := func(code, action string) upgradeDecision { return upgradeDecision{Code: code, NextAction: action} }
	if j.Phase == "publication-next-cleaning" {
		if before && (current || inactive) && o.SecurityComplete && o.PublicationKnown && o.PublicationOld {
			return upgradeDecision{Code: "publication_preparation_cleanup", NextAction: "explicit_clean_prepared_publication", Running: current}
		}
		return blocked("upgrade_publication_or_process_mismatch")
	}
	if j.Operation == "discard-previous" {
		detached := o.UnitSHA == j.CurrentUnitSHA && o.RecordVersion == j.TargetDeploymentVersion && o.RecordSlot == j.CurrentSlot
		if !(current || terminalCurrent || inactive) || !o.SecurityComplete || !o.PublicationKnown {
			return blocked("upgrade_process_unconfirmed")
		}
		switch j.Phase {
		case "discard-planned":
			if before && o.CandidateComplete && o.PublicationOld {
				action := "explicit_detach_previous"
				if o.PreparedNext {
					action = "explicit_clean_prepared_publication"
				}
				return upgradeDecision{Code: "previous_discard_planned", NextAction: action, Running: current}
			}
			if detached && o.CandidateComplete && o.PublicationNew {
				return upgradeDecision{Code: "previous_detach_unconfirmed", NextAction: "explicit_confirm_previous_detached", Running: current}
			}
		case "discard-detached":
			if detached && o.CandidateComplete && o.PublicationNew {
				return upgradeDecision{Code: "previous_detached", NextAction: "explicit_begin_previous_cleanup", Running: current}
			}
		case "discard-cleaning":
			if detached && o.PublicationNew && (o.RemainingCleanupVerified || o.CleanupComplete) {
				return upgradeDecision{Code: "previous_cleanup_pending", NextAction: "explicit_finish_previous_cleanup", Running: current}
			}
		case "discarded":
			if detached && o.PublicationNew && o.CleanupComplete {
				return upgradeDecision{Code: "previous_discarded", NextAction: "explicit_stage_or_start_after_status", Running: terminalCurrent}
			}
		}
		return blocked("upgrade_publication_or_process_mismatch")
	}
	if j.Phase == "stage-planned" || j.Phase == "stage-owned" {
		if before && (current || inactive) && o.SecurityComplete && o.CandidatePreparationVerified {
			return upgradeDecision{Code: "candidate_preparation_incomplete", NextAction: "explicit_stage_resume_or_cancel", Running: current}
		}
		return blocked("upgrade_publication_or_process_mismatch")
	}
	switch j.Phase {
	case "adopt-planned":
		if before && inactive && o.RemainingCleanupVerified && (o.CandidateComplete || o.CandidatePreparationVerified) && (o.SecurityComplete || o.SecurityPreparationVerified) {
			if o.CandidateComplete {
				return known("adopt_planned", "explicit_confirm_adopt_slot")
			}
			return known("adopt_planned", "explicit_copy_adopt_slot")
		}
	case "adopt-slot-copied":
		if before && inactive && o.CandidateComplete && o.RemainingCleanupVerified && (o.SecurityComplete || o.SecurityPreparationVerified) {
			if o.SecurityComplete {
				return known("adopt_slot_copied", "explicit_confirm_current_security")
			}
			return known("adopt_slot_copied", "explicit_copy_current_security")
		}
	case "adopt-security-copied":
		if before && inactive && o.CandidateComplete && o.SecurityComplete && o.RemainingCleanupVerified {
			return known("adopt_security_copied", "explicit_publish_adopt")
		}
	case "adopt-published":
		if after && inactive && o.CandidateComplete && o.SecurityComplete && o.RemainingCleanupVerified {
			return known("adopt_published", "explicit_reload_adopt")
		}
	case "adopt-reloaded":
		if after && inactive && o.CandidateComplete && o.SecurityComplete && o.RemainingCleanupVerified {
			return known("adopt_reloaded", "explicit_begin_legacy_cleanup")
		}
	case "legacy-cleaning":
		if after && inactive && o.CandidateComplete && o.SecurityComplete && (o.RemainingCleanupVerified || o.CleanupComplete) {
			return known("adopt_legacy_cleaning", "explicit_finish_legacy_cleanup")
		}
	case "adopted":
		if after && (inactive || candidate) && o.CandidateComplete && o.SecurityComplete && o.CleanupComplete {
			if candidate {
				return upgradeDecision{Code: "adopted_local_running", NextAction: "check_control_status_and_verify", Running: true}
			}
			return known("adopted_not_started", "explicit_stage_or_start_after_status")
		}
	case "staged":
		if before && (current || inactive) && o.CandidateComplete && o.SecurityComplete {
			return upgradeDecision{Code: "upgrade_staged", NextAction: "explicit_switch_or_cancel_stage", Running: current}
		}
	case "cancelling":
		if before && (current || inactive) && o.SecurityComplete && (o.RemainingCleanupVerified || o.CleanupComplete) {
			return upgradeDecision{Code: "upgrade_cancelling", NextAction: "explicit_finish_candidate_cleanup", Running: current}
		}
	case "cancelled":
		if before && (terminalCurrent || inactive) && o.SecurityComplete && (j.CandidateOrigin == "previous-slot" && o.CandidateComplete || j.CandidateOrigin == "new-slot" && o.CleanupComplete) {
			if inactive {
				return known("upgrade_cancelled", "explicit_start_current_or_new_stage")
			}
			return upgradeDecision{Code: "upgrade_cancelled", NextAction: "explicit_new_stage", Running: terminalCurrent}
		}
	case "old-stopped":
		if after && inactive && o.CandidateComplete && o.SecurityComplete && o.PublicationKnown && o.PublicationNew {
			return known("upgrade_publication_unconfirmed", "explicit_confirm_publication")
		}
		if before && inactive && o.CandidateComplete && o.SecurityComplete && o.PublicationKnown && o.PublicationOld && o.PreparedNext {
			return known("publication_preparation_pending", "explicit_clean_prepared_publication")
		}
		if before && inactive && o.CandidateComplete && o.SecurityComplete {
			return known("upgrade_old_stopped", "explicit_resume_or_abort_switch")
		}
	case "published":
		if after && inactive && o.CandidateComplete && o.SecurityComplete {
			return known("upgrade_published", "explicit_reload_or_rollback")
		}
	case "reloaded":
		if after && inactive && o.CandidateComplete && o.SecurityComplete {
			return known("upgrade_reloaded", "explicit_start_or_rollback")
		}
		if after && candidate && o.CandidateComplete && o.SecurityComplete {
			return upgradeDecision{Code: "upgrade_start_unconfirmed", NextAction: "explicit_confirm_candidate_started", Running: true}
		}
	case "candidate-started":
		if after && candidate && o.CandidateComplete && o.SecurityComplete {
			return upgradeDecision{Code: "upgrade_local_running", NextAction: "check_control_status_and_verify", Running: true}
		}
		if after && inactive && o.CandidateComplete && o.SecurityComplete {
			return known("upgrade_candidate_stopped", "explicit_rollback_or_inspect")
		}
	}
	return blocked("upgrade_publication_or_process_mismatch")
}

func journalAllowsCleanup(j upgradeJournal) bool {
	return j.valid() && (j.Operation == "adopt" && j.Phase == "legacy-cleaning" || j.Operation == "upgrade" && j.Phase == "cancelling" || j.Operation == "discard-previous" && j.Phase == "discard-cleaning")
}
