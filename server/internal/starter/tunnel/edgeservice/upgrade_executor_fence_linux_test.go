//go:build linux && amd64

package edgeservice

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

func TestV2ExecutorJournalAndSafetyReadRetainFiniteIOCause(t *testing.T) {
	h, _ := ownedJournal(t)
	if err := h.root.Close(); err != nil {
		t.Fatal(err)
	}
	_, err := inspectV2Locked(context.Background(), testInstance, h)
	var finite *journalFailure
	if !errors.Is(err, os.ErrClosed) || !errors.As(err, &finite) {
		t.Fatal("executor replaced journal IO cause with semantic rejection")
	}
	if strings.Contains(err.Error(), h.root.Name()) {
		t.Fatal("ordinary error exposes private path")
	}
	_, err = readSafetyV2(h.root, deploymentV2{InstanceID: testInstance}, []byte("record"))
	if !errors.Is(err, os.ErrClosed) || !errors.As(err, &finite) {
		t.Fatal("safety read replaced finite original IO cause")
	}

	empty, _ := ownedJournal(t)
	if _, err = empty.requireRecord(); !errors.Is(err, ErrService) || errors.As(err, &finite) {
		t.Fatal("missing journal is not semantic refusal")
	}
	malformed, directory := ownedJournal(t)
	const privateText = "private-untrusted-record-content"
	if err = os.WriteFile(filepath.Join(directory, journalFile), []byte(privateText), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err = malformed.requireRecord(); !errors.Is(err, ErrService) || strings.Contains(err.Error(), privateText) {
		t.Fatal("semantic content mismatch accepted or disclosed")
	}
}

// Values stand for slots already validated by the production reader. No ELF,
// fresh network authority or actual system call is fabricated in this test.
func switchPinFixture(operation string) (deploymentV2, upgradeJournal, slotV2, slotV2) {
	j := upgradeFixture(operation)
	d := deploymentV2{Format: "starter-edge-deployment/v2", InstanceID: j.InstanceID, Version: j.ExpectedDeploymentVersion, CurrentSlot: j.CurrentSlot, UID: j.ServiceUID, GID: j.ServiceGID, SecurityVersion: j.SecurityVersion, ConfigSHA: j.ConfigSHA, CAHash: j.CAHash, SecurityDigest: j.SecurityDigest, CredentialName: "credential.json"}
	if operation == "rollback" {
		d.PreviousSlot = j.CandidateSlot
	}
	info := agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: "77777777-7777-4777-8777-777777777777", GOOS: "linux", GOARCH: "amd64", Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
	current := slotV2{Format: "starter-edge-slot/v2", InstanceID: j.InstanceID, SlotID: j.CurrentSlot, OperationID: "88888888-8888-4888-8888-888888888888", Descriptor: agentartifact.Descriptor{Format: "starter-edge-artifact/v1", Filename: "starteredge", Info: info, GoVersion: runtime.Version(), Size: 1, SHA256: j.CurrentSHA}}
	candidate := current
	candidate.SlotID = j.CandidateSlot
	candidate.OperationID = j.OperationID
	candidate.Descriptor.SHA256 = j.CandidateSHA
	candidate.Descriptor.Info.BuildID = "99999999-9999-4999-8999-999999999999"
	if operation == "rollback" {
		candidate.OperationID = "aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa"
	}
	return d, j, current, candidate
}
func TestV2SwitchSlotIdentityRejectsAcceptedReplacementAndKeepsPreviousHistory(t *testing.T) {
	for _, operation := range []string{"upgrade", "rollback"} {
		t.Run(operation, func(t *testing.T) {
			d, j, current, candidate := switchPinFixture(operation)
			for _, phase := range []string{"staged", "old-stopped", "published", "reloaded", "candidate-started"} {
				j.Phase = phase
				actual := d
				if phase == "published" || phase == "reloaded" || phase == "candidate-started" {
					actual.Version = j.TargetDeploymentVersion
					actual.CurrentSlot = j.CandidateSlot
					actual.PreviousSlot = j.CurrentSlot
				}
				if err := checkSwitchSlotValues(actual, j, current, candidate); err != nil {
					t.Fatal("normal phase or previous historical creation operation refused", phase)
				}
				// Published/reloaded phases already point at the candidate. They
				// still pin both roles, rather than treating CurrentSlot as old A.
				replacement := candidate
				replacement.Descriptor = current.Descriptor
				if checkSwitchSlotValues(actual, j, current, replacement) == nil {
					t.Fatal("accepted replacement crossed phase pin", phase)
				}
				changedCurrent := current
				changedCurrent.Descriptor.SHA256 = candidate.Descriptor.SHA256
				if checkSwitchSlotValues(actual, j, changedCurrent, candidate) == nil {
					t.Fatal("changed old current crossed phase pin", phase)
				}
				if operation == "upgrade" {
					foreignOperation := candidate
					foreignOperation.OperationID = current.OperationID
					if checkSwitchSlotValues(actual, j, current, foreignOperation) == nil {
						t.Fatal("new slot from another operation crossed phase pin", phase)
					}
				}
			}
			j.Phase = "staged"
			for _, kind := range []string{"accepted replacement", "current SHA", "candidate identity", "current identity", "new creation op", "mixed deployment"} {
				if kind == "new creation op" && operation == "rollback" {
					continue
				}
				t.Run(kind, func(t *testing.T) {
					a, b, record := current, candidate, d
					switch kind {
					case "accepted replacement":
						b.Descriptor = a.Descriptor // still one of the approved descriptor values
					case "current SHA":
						a.Descriptor.SHA256 = b.Descriptor.SHA256
					case "candidate identity":
						b.SlotID = j.CurrentSlot
					case "current identity":
						a.InstanceID = "bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb"
					case "new creation op":
						b.OperationID = "cccccccc-cccc-4ccc-8ccc-cccccccccccc"
					case "mixed deployment":
						record.CurrentSlot = j.CandidateSlot
					}
					if err := checkSwitchSlotValues(record, j, a, b); err == nil {
						t.Fatal("journal pin failed before switch effects", kind)
					}
				})
			}
		})
	}
}
