package edgeservice

import (
	"strings"
	"testing"
)

const testInstance = "11111111-1111-4111-8111-111111111111"
const testSlot = "22222222-2222-4222-8222-222222222222"

func TestUnitOnlyAcceptsCanonicalReferencesAndUsesLowPrivilegeProfile(t *testing.T) {
	for _, bad := range []string{"", "../unit", testInstance + "\nUser=root", "AAAAAAAA-1111-4111-8111-111111111111", "00000000-0000-0000-0000-000000000000"} {
		if _, err := renderUnit(bad, testSlot); err == nil {
			t.Fatal("untrusted instance accepted")
		}
		if _, err := renderUnit(testInstance, bad); err == nil {
			t.Fatal("untrusted slot accepted")
		}
	}
	unit, err := renderUnit(testInstance, testSlot)
	if err != nil {
		t.Fatal(err)
	}
	text := string(unit)
	for _, want := range []string{"User=" + userName(testInstance), "Group=" + userName(testInstance), "NoNewPrivileges=true", "CapabilityBoundingSet=\n", "ProtectSystem=strict", "UMask=0077", "ReadWritePaths=/var/lib/starteredge/" + testInstance, "/opt/starteredge/" + testInstance + "/" + testSlot + "/starteredge run -config "} {
		if !strings.Contains(text, want) {
			t.Fatal("missing fixed service constraint")
		}
	}
	if strings.Contains(text, "User=root") || strings.Contains(text, "Environment=") || strings.Contains(text, "/bin/sh") {
		t.Fatal("unit escalated or introduced shell/config evaluation")
	}
}
