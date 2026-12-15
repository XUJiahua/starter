package edgeservice

import (
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"runtime"
)

type upgradeStagePreparation struct {
	Descriptor    agentartifact.Descriptor `json:"descriptor"`
	SlotRecordSHA string                   `json:"slotRecordSHA256"`
	MarkerSHA     string                   `json:"markerSHA256"`
}
type upgradePublicationPreparation struct {
	UnitDirectory       upgradeDirectoryProof `json:"unitDirectory"`
	DeploymentDirectory upgradeDirectoryProof `json:"deploymentDirectory"`
	BeforeDeploymentSHA string                `json:"beforeDeploymentSHA256"`
	AfterDeploymentSHA  string                `json:"afterDeploymentSHA256"`
}
type upgradeNextCleanup struct {
	ResumePhase string           `json:"resumePhase"`
	Kind        string           `json:"kind"`
	File        upgradeFileProof `json:"file"`
}

func (j upgradeJournal) validPreparation() bool {
	if (j.Phase == "stage-planned" || j.Phase == "stage-owned") && j.StagePreparation == nil {
		return false
	}
	if p := j.StagePreparation; p != nil {
		d := p.Descriptor
		if j.Operation != "upgrade" || j.PublicationPreparation == nil || d.Format != "starter-edge-artifact/v1" || d.Filename != "starteredge" || !d.Info.Valid() || d.GoVersion != runtime.Version() || d.Size < 1 || d.Size > agentartifact.MaxSize || d.SHA256 != j.CandidateSHA || !agentmeta.Digest(p.SlotRecordSHA, 32) || !agentmeta.Digest(p.MarkerSHA, 32) {
			return false
		}
	}
	if p := j.PublicationPreparation; p != nil {
		u, d := p.UnitDirectory, p.DeploymentDirectory
		if u.Inode == 0 || u.UID != 0 || u.GID != 0 || u.Mode != 0755 || d.Inode == 0 || d.UID != 0 || d.GID != j.ServiceGID || d.Mode != 0750 || !agentmeta.Digest(p.AfterDeploymentSHA, 32) || (j.Operation != "adopt" || p.BeforeDeploymentSHA != "") && !agentmeta.Digest(p.BeforeDeploymentSHA, 32) {
			return false
		}
	}
	if n := j.NextCleanup; n != nil {
		p := j.PublicationPreparation
		if p == nil || j.Phase != "publication-next-cleaning" || n.ResumePhase != "old-stopped" && n.ResumePhase != "discard-planned" || j.Operation == "discard-previous" != (n.ResumePhase == "discard-planned") {
			return false
		}
		file := n.File
		expected := unitName(j.InstanceID) + ".next-" + j.OperationID
		sha, mode := j.CandidateUnitSHA, uint32(0644)
		if n.Kind == "deployment" {
			expected = "deployment.json.next-" + j.OperationID
			sha, mode = p.AfterDeploymentSHA, 0600
		} else if n.Kind != "unit" || j.Operation == "discard-previous" {
			return false
		}
		if file.Name != expected || file.SHA256 != sha || file.Mode != mode || file.UID != 0 || file.GID != 0 || file.Inode == 0 || file.Size < 1 || file.Size > 8192 {
			return false
		}
	} else if j.Phase == "publication-next-cleaning" {
		return false
	}
	return true
}
func (j upgradeJournal) plannedCleanup() bool {
	if j.StagePreparation == nil {
		return false
	}
	d := j.CleanupDirectory
	if d == (upgradeDirectoryProof{}) {
		return (j.Phase == "stage-planned" || j.Phase == "cancelled") && len(j.CleanupFiles) == 0
	}
	if d.Inode == 0 || d.UID != 0 || d.GID != j.ServiceGID || d.Mode != 0750 {
		return false
	}
	if j.Phase == "stage-owned" {
		return len(j.CleanupFiles) == 0
	}
	if j.Phase != "cancelling" && j.Phase != "cancelled" {
		return false
	}
	if len(j.CleanupFiles) > 3 {
		return false
	}
	last := -1
	for i, p := range j.CleanupFiles {
		index := -1
		sha, size, mode, gid := "", int64(0), uint32(0600), uint32(0)
		switch p.Name {
		case "starteredge":
			index = 0
			sha, size, mode, gid = j.CandidateSHA, j.StagePreparation.Descriptor.Size, 0755, j.ServiceGID
		case "slot.json":
			index = 1
			sha = j.StagePreparation.SlotRecordSHA
		case "preparation.json":
			index = 2
			sha = j.StagePreparation.MarkerSHA
		}
		if index < 0 || index <= last || p.SHA256 != sha || p.Size < 1 || p.Size > proofLimit(p.Name) || size > 0 && size != p.Size || p.Mode != mode || p.UID != 0 || p.GID != gid || p.Inode == 0 || i == len(j.CleanupFiles)-1 && p.Name != "preparation.json" {
			return false
		}
		last = index
	}
	return true
}
