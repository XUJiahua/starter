//go:build linux && (amd64 || arm64)

package edgeservice

import "testing"

func TestServiceRegistrationOnlyAfterCompletedLayoutOperation(t *testing.T) {
	for _, phase := range []string{"adopted", "candidate-started", "cancelled", "discarded"} {
		if !registrationStable(phase) {
			t.Errorf("terminal layout blocked: %s", phase)
		}
	}
	for _, phase := range []string{"", "unknown", "staged", "old-stopped", "published", "reloaded", "legacy-cleaning", "stage-planned", "stage-owned", "discard-planned", "discard-cleaning", "cancelling"} {
		if registrationStable(phase) {
			t.Errorf("unstable layout accepted: %s", phase)
		}
	}
}
