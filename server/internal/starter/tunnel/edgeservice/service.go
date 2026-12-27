// Package edgeservice delivers the first native Ubuntu/systemd agent profile.
// It has no server, remote execution interface, database or background worker.
package edgeservice

import (
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

var ErrService = errors.New("local service operation incomplete; inspect service status before continuing")
var ErrUnsupported = errors.New("native service profile requires root on Ubuntu 24.04 Linux (amd64 or arm64) with systemd")

type InstallInput struct {
	InstanceID      string
	ConfigFile      string
	BinarySHA256    string
	ExpectedVersion int64
	ApproveLocalACL bool
}

type Result struct {
	Registration   string   `json:"registration,omitempty"`
	Generation     int64    `json:"generation,omitempty"`
	Format         string   `json:"format"`
	InstanceID     string   `json:"instanceId"`
	Version        int64    `json:"version"`
	SlotID         string   `json:"slotId,omitempty"`
	PreparedSlots  []string `json:"preparedSlots,omitempty"`
	Stage          string   `json:"stage"`
	Code           string   `json:"code"`
	RequestID      string   `json:"requestId"`
	Running        bool     `json:"running"`
	MainPID        int      `json:"mainPid,omitempty"`
	NextAction     string   `json:"nextAction"`
	JournalVersion int64    `json:"journalVersion,omitempty"`
	OperationID    string   `json:"operationId,omitempty"`
}

// UpgradeInput is an explicit local operator request, never HTTP input. Versions
// select a known local state; catalogue pins are expectations, not authority.
type UpgradeInput struct {
	InstanceID, OperationID                string
	ExpectedVersion, JournalVersion        int64
	BundleDirectory, BuildID, BinarySHA256 string
	CatalogRevision                        int64
	CatalogDigest                          string
	ApproveLocalACL                        bool
	SlotID                                 string
	ApproveDiscardPrevious                 bool
}

func unitName(id string) string { return "starteredge-" + id + ".service" }
func userName(id string) string { return "se-" + strings.ReplaceAll(id, "-", "")[:24] }

// Slot paths and unit arguments are generated from canonical UUIDs only. No
// caller-selected shell, URL, path fragment, environment file or root is used.
func renderUnit(id, slot string) ([]byte, error) { return renderServiceUnit(id, slot, false) }

func renderServiceUnit(id, slot string, stableSecurity bool) ([]byte, error) {
	if !agentmeta.CanonicalUUID(id) || !agentmeta.CanonicalUUID(slot) {
		return nil, ErrService
	}
	root := "/opt/starteredge/" + id + "/" + slot
	format, config := "starteredge-service/v1", root+"/edge.json"
	if stableSecurity {
		format = "starteredge-service/v2"
		config = "/etc/starteredge/" + id + "/edge.json"
	}
	unit := fmt.Sprintf(`# %s %s %s
[Unit]
Description=Starter Edge %s
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=%s
Group=%s
ExecStart=%s/starteredge run -config %s
Restart=on-failure
RestartSec=2
NoNewPrivileges=true
CapabilityBoundingSet=
ProtectSystem=strict
ProtectHome=true
PrivateTmp=true
ReadWritePaths=/var/lib/starteredge/%s
RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6
UMask=0077
StandardOutput=journal
StandardError=journal

[Install]
WantedBy=multi-user.target
`, format, id, slot, id, userName(id), userName(id), root, config, id)
	return []byte(unit), nil
}

// The v2 template is private until explicit inactive layout adoption is wired.
func renderUpgradeUnit(id, slot string) ([]byte, error) { return renderServiceUnit(id, slot, true) }

func validUpgradeInput(verb string, in UpgradeInput) bool {
	if !agentmeta.CanonicalUUID(in.InstanceID) {
		return false
	}
	if verb == "status" {
		return true
	}
	if !agentmeta.CanonicalUUID(in.OperationID) || in.ExpectedVersion < 1 || in.JournalVersion < 0 {
		return false
	}
	switch verb {
	case "adopt":
		return in.ApproveLocalACL && in.JournalVersion == 0 && agentmeta.Digest(in.BinarySHA256, 32)
	case "stage-resume":
		return filepath.IsAbs(in.BundleDirectory) && filepath.Clean(in.BundleDirectory) == in.BundleDirectory && (in.BinarySHA256 == "" || agentmeta.Digest(in.BinarySHA256, 32))
	case "discard-previous":
		return in.ApproveDiscardPrevious && agentmeta.CanonicalUUID(in.SlotID) && agentmeta.Digest(in.BinarySHA256, 32)
	case "stage":
		return filepath.IsAbs(in.BundleDirectory) && agentmeta.CanonicalUUID(in.BuildID) && agentmeta.Digest(in.BinarySHA256, 32) && in.CatalogRevision > 0 && agentmeta.Digest(in.CatalogDigest, 32)
	case "switch", "rollback":
		return in.CatalogRevision > 0 && agentmeta.Digest(in.CatalogDigest, 32)
	case "cancel-stage", "recover":
		return true
	}
	return false
}
