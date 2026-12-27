package tunnel

import (
	"runtime"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
)

func testConnectionHello() agentmeta.Hello {
	return agentmeta.Hello{Info: agentmeta.Info{Revision: strings.Repeat("a", 40), SourceHash: strings.Repeat("b", 64), BuildID: "11111111-1111-4111-8111-111111111111", GOOS: "linux", GOARCH: runtime.GOARCH, Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}, ConfigHash: strings.Repeat("c", 64)}
}

func TestConnectionProofCannotPublishAcrossDetachOrReconnect(t *testing.T) {
	c := NewConnections()
	defer c.Close()
	id := AgentIdentity{AgentID: "device", TenantID: "alpha", SiteID: "site", Generation: 3}
	hello := testConnectionHello()
	old, remove, err := c.attachAtRevision(id, hello, 1, func() {
		if !c.Ready() {
			t.Error("unexpected drain")
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	start, ok := c.snapshot(id.AgentID)
	if !ok || start.Proof != (connectionProof{}) {
		t.Fatal("new connection inherited proof")
	}
	proof := connectionProof{1, 1, 0, hello.ConfigHash, strings.Repeat("d", 64)}
	// Model an approval transaction committed while this network result was
	// in flight, then disconnect before its in-memory publication.
	c.Revoke(id.AgentID, id.Generation)
	newer, _, err := c.attachAtRevision(id, hello, 1, func() {})
	if err != nil || old.Nonce == newer.Nonce || old.brokerKey() == newer.brokerKey() {
		t.Fatal("reconnect reused binding")
	}
	remove() // old detach after the replacement was already published
	if c.publish(start, proof) {
		t.Fatal("old result published on replacement connection")
	}
	now, ok := c.snapshot(id.AgentID)
	if !ok || now.Binding != newer || now.Proof != (connectionProof{}) {
		t.Fatal("old cleanup removed or approved new connection")
	}
	if !c.publish(now, proof) {
		t.Fatal("new bounded verification could not publish")
	}
	got, _ := c.snapshot(id.AgentID)
	if got.Proof != proof {
		t.Fatal("proof not tied to current connection")
	}
}

func TestConnectionInvalidationFencesCommitPublicationAndKeepsManagement(t *testing.T) {
	c := NewConnections()
	defer c.Close()
	id := AgentIdentity{AgentID: "device", Generation: 1}
	hello := testConnectionHello()
	_, _, err := c.attachAtRevision(id, hello, 2, func() {})
	if err != nil {
		t.Fatal(err)
	}
	start, _ := c.snapshot(id.AgentID)
	proof := connectionProof{1, 2, 0, hello.ConfigHash, strings.Repeat("d", 64)}
	if !c.publish(start, proof) {
		t.Fatal("first valid publication failed")
	}
	c.invalidate(id.AgentID)
	if c.publish(start, proof) {
		t.Fatal("revoke-before-publication resurrected old proof")
	}
	now, ok := c.snapshot(id.AgentID)
	if !ok || now.Proof != (connectionProof{}) || now.Binding != start.Binding || now.Fence == start.Fence {
		t.Fatal("invalidation lost management connection or fence")
	}
	wrong := proof
	wrong.SiteRevision++
	if c.publish(now, wrong) {
		t.Fatal("wrong target revision published")
	}
	wrong = proof
	wrong.ConfigHash = strings.Repeat("e", 64)
	if c.publish(now, wrong) {
		t.Fatal("wrong config published")
	}
	wrong = proof
	wrong.TargetsHash = "not-a-target-digest"
	if c.publish(now, wrong) {
		t.Fatal("invalid target set published")
	}
	c.Drain()
	if c.publish(now, proof) {
		t.Fatal("published after drain")
	}
}

func TestLegacyAttachCannotCreateAdmissionProof(t *testing.T) {
	c := NewConnections()
	defer c.Close()
	if _, err := c.Attach("device", 1, func() {}); err != nil {
		t.Fatal(err)
	}
	start, _ := c.snapshot("device")
	if c.publish(start, connectionProof{1, 1, 0, strings.Repeat("c", 64), strings.Repeat("d", 64)}) {
		t.Fatal("legacy connection acquired new capability")
	}
}

func TestDelayedSafetyChangeCannotInvalidateNewerConnectionOrProof(t *testing.T) {
	c := NewConnections()
	defer c.Close()
	id := AgentIdentity{AgentID: "device", Generation: 1}
	hello := testConnectionHello()
	old, remove, err := c.attachAtRevision(id, hello, 1, func() {})
	if err != nil {
		t.Fatal(err)
	}
	c.revokeBinding(old)
	newer, _, err := c.attachAtRevision(id, hello, 3, func() {})
	if err != nil {
		t.Fatal(err)
	}
	remove()
	c.revokeBinding(old) // delayed teardown from revision1
	c.invalidateBeforeRevision(id.AgentID, 2)
	start, ok := c.snapshot(id.AgentID)
	if !ok || start.Binding != newer || start.Fence != 0 {
		t.Fatal("old security event affected new connection")
	}
	if c.publish(start, connectionProof{1, 2, 0, hello.ConfigHash, strings.Repeat("d", 64)}) {
		t.Fatal("older site proof published on newer connection")
	}
	if !c.publish(start, connectionProof{1, 3, 0, hello.ConfigHash, strings.Repeat("d", 64)}) {
		t.Fatal("new current proof refused")
	}
	c.invalidateBeforeRevision(id.AgentID, 2)
	current, _ := c.snapshot(id.AgentID)
	if current.Proof.SiteRevision != 3 || current.Fence != start.Fence {
		t.Fatal("late target event erased newer approval")
	}
	c.invalidateBeforeRevision(id.AgentID, 4)
	current, _ = c.snapshot(id.AgentID)
	if current.Proof != (connectionProof{}) || current.Fence == start.Fence {
		t.Fatal("new security event retained old proof")
	}
}

func TestApprovalWithdrawalFloorFencesOldPublicationWithoutFencingNewCommit(t *testing.T) {
	c := NewConnections()
	defer c.Close()
	id := AgentIdentity{TenantID: "alpha", SiteID: "site", AgentID: "device", Generation: 1}
	hello := testConnectionHello()
	_, _, err := c.attachAtRevision(id, hello, 1, func() {})
	if err != nil {
		t.Fatal(err)
	}
	captured, _ := c.snapshot(id.AgentID)
	proof := connectionProof{1, 1, 0, hello.ConfigHash, strings.Repeat("d", 64)}
	if !c.publish(captured, proof) {
		t.Fatal("initial proof failed")
	}
	c.invalidateApproval(id.AgentID, "other-site", 1, 2)
	c.invalidateApproval(id.AgentID, id.SiteID, 2, 2)
	present, _ := c.snapshot(id.AgentID)
	if present.Proof != proof {
		t.Fatal("wrong ancestry or generation withdrew proof")
	}
	c.invalidateApproval(id.AgentID, id.SiteID, 1, 2)
	if c.publish(captured, proof) {
		t.Fatal("old committed publication crossed withdrawal floor")
	}
	// New approval may have committed before publication while the callback was
	// delayed. It must not require an artificial configuration fence retry.
	proof.ApprovalVersion = 3
	if !c.publish(captured, proof) {
		t.Fatal("withdrawal incorrectly fenced later committed publication")
	}
	c.invalidateApproval(id.AgentID, id.SiteID, 1, 2)
	c.invalidateApproval(id.AgentID, id.SiteID, 1, 1)
	now, _ := c.snapshot(id.AgentID)
	if now.Proof != proof {
		t.Fatal("late duplicate withdrawal erased newer proof")
	}
	stale := proof
	stale.ApprovalVersion = 2
	if c.publish(captured, stale) {
		t.Fatal("stale publication replaced newer proof")
	}
}

func TestConnectionProofCatalogRevisionCannotCrossBinding(t *testing.T) {
	c := NewConnections()
	defer c.Close()
	id := AgentIdentity{AgentID: "device", TenantID: "alpha", SiteID: "site", Generation: 1}
	hello := testConnectionHello()
	_, _, err := c.attachAtCatalogRevision(id, hello, 1, 3, func() {})
	if err != nil {
		t.Fatal(err)
	}
	start, _ := c.snapshot(id.AgentID)
	proof := connectionProof{ApprovalVersion: 1, SiteRevision: 1, CatalogRevision: 2, ConfigHash: hello.ConfigHash, TargetsHash: strings.Repeat("d", 64)}
	if c.publish(start, proof) {
		t.Fatal("another catalogue revision published")
	}
	proof.CatalogRevision = 3
	if !c.publish(start, proof) {
		t.Fatal("exact catalogue proof refused")
	}
	wrong := start
	wrong.Binding.Identity.Generation++
	if c.publish(wrong, proof) {
		t.Fatal("another generation published")
	}
	wrong = start
	wrong.Binding.Hello.SourceHash = strings.Repeat("e", 64)
	if c.publish(wrong, proof) {
		t.Fatal("another actual Source published")
	}
	wrong = start
	wrong.Binding.Hello.BuildID = "22222222-2222-4222-8222-222222222222"
	if c.publish(wrong, proof) {
		t.Fatal("another actual Build published")
	}
	wrong = start
	wrong.Binding.Hello.Capability = "unsupported"
	if c.publish(wrong, proof) {
		t.Fatal("another capability published")
	}
}
