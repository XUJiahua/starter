package tunnel

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/google/uuid"
)

var ErrCapacity = errors.New("tunnel device capacity reached")
var ErrDraining = errors.New("tunnel is draining")

type deviceConnection struct {
	binding       connectionBinding
	proof         connectionProof
	fence         uint64
	approvalFloor int64
	recoverAfter  time.Time
	close         func()
}

// A binding is minted only after credential authentication. Nonce is unique
// across Module restarts, while sequence also fences late cleanup in one owner.
// Never construct one from Agent headers or reuse its broker key on reconnect.
type connectionBinding struct {
	Identity        AgentIdentity
	Sequence        uint64
	Nonce           string
	Hello           agentmeta.Hello
	SiteRevision    int64
	CatalogRevision int64
}

func (b connectionBinding) brokerKey() string {
	return fmt.Sprintf("%s.%d.%s", b.Identity.AgentID, b.Identity.Generation, b.Nonce)
}

type connectionProof struct {
	ApprovalVersion, SiteRevision, CatalogRevision int64
	ConfigHash, TargetsHash                        string
}

type connectionSnapshot struct {
	Binding connectionBinding
	Proof   connectionProof
	Fence   uint64
}

// Connections owns upgraded sockets independently of http.Server.Shutdown.
// No identity is created here: callers must authenticate device credentials
// and load the tenant/site/device/generation binding before attaching a socket.
type Connections struct {
	mu       sync.Mutex
	draining bool
	next     uint64
	devices  map[string]deviceConnection
}

func NewConnections() *Connections { return &Connections{devices: map[string]deviceConnection{}} }
func (c *Connections) Ready() bool { c.mu.Lock(); defer c.mu.Unlock(); return !c.draining }

// Attach refuses duplicates; reconnect must wait for the old socket to leave.
// The returned cleanup compares a connection sequence as well as generation.
func (c *Connections) Attach(deviceID string, generation int64, closeSocket func()) (func(), error) {
	_, remove, err := c.attach(AgentIdentity{AgentID: deviceID, Generation: generation}, agentmeta.Hello{}, closeSocket)
	return remove, err
}

func (c *Connections) attach(identity AgentIdentity, hello agentmeta.Hello, closeSocket func()) (connectionBinding, func(), error) {
	return c.attachAtRevision(identity, hello, 0, closeSocket)
}

func (c *Connections) attachAtRevision(identity AgentIdentity, hello agentmeta.Hello, siteRevision int64, closeSocket func()) (connectionBinding, func(), error) {
	return c.attachAtCatalogRevision(identity, hello, siteRevision, 0, closeSocket)
}
func (c *Connections) attachAtCatalogRevision(identity AgentIdentity, hello agentmeta.Hello, siteRevision, catalogRevision int64, closeSocket func()) (connectionBinding, func(), error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.draining {
		return connectionBinding{}, nil, ErrDraining
	}
	deviceID, generation := identity.AgentID, identity.Generation
	if deviceID == "" || generation < 1 || catalogRevision < 0 || closeSocket == nil {
		return connectionBinding{}, nil, errors.New("invalid device connection")
	}
	if _, exists := c.devices[deviceID]; exists || len(c.devices) >= 2 || c.next == ^uint64(0) {
		return connectionBinding{}, nil, ErrCapacity
	}
	c.next++
	seq := c.next
	binding := connectionBinding{Identity: identity, Sequence: seq, Nonce: uuid.NewString(), Hello: hello, SiteRevision: siteRevision, CatalogRevision: catalogRevision}
	c.devices[deviceID] = deviceConnection{binding: binding, close: closeSocket}
	return binding, func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		if current, ok := c.devices[deviceID]; ok && current.binding == binding {
			delete(c.devices, deviceID)
		}
	}, nil
}

func (c *Connections) snapshot(agentID string) (connectionSnapshot, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current, ok := c.devices[agentID]
	return connectionSnapshot{current.binding, current.proof, current.fence}, ok && !c.draining
}

// publish runs only after the approval+audit transaction commits. A concurrent
// detach, reconnect or explicit invalidation wins over its captured snapshot.
// No database, network, callback or socket close occurs under this mutex.
func (c *Connections) publish(start connectionSnapshot, proof connectionProof) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	id := start.Binding.Identity.AgentID
	current, ok := c.devices[id]
	if !ok || c.draining || current.binding != start.Binding || current.fence != start.Fence ||
		!start.Binding.Hello.Valid() || proof.CatalogRevision != start.Binding.CatalogRevision || proof.ApprovalVersion <= current.approvalFloor || proof.ApprovalVersion < current.proof.ApprovalVersion || proof.ApprovalVersion < 1 || proof.SiteRevision < 1 || start.Binding.SiteRevision > 0 && proof.SiteRevision != start.Binding.SiteRevision ||
		proof.ConfigHash != start.Binding.Hello.ConfigHash || !agentmeta.Digest(proof.TargetsHash, 32) {
		return false
	}
	current.proof = proof
	c.devices[id] = current
	return true
}

// invalidate retains the management connection but clears business proof. The
// local fence prevents an earlier commit's publication from resurrecting it.
func (c *Connections) invalidate(agentID string) {
	c.invalidateBeforeRevision(agentID, 0)
}

func (c *Connections) invalidateBeforeRevision(agentID string, revision int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if current, ok := c.devices[agentID]; ok {
		if revision > 0 && (current.binding.SiteRevision >= revision || current.proof.SiteRevision >= revision) {
			return
		}
		current.proof = connectionProof{}
		current.fence++
		c.devices[agentID] = current
	}
}

// A committed withdrawal establishes a monotonic floor, separate from the
// configuration fence. It blocks old publication without fencing a newer
// approval that committed before this delayed callback reached memory.
func (c *Connections) invalidateApproval(agent, site string, generation, revision int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	current, ok := c.devices[agent]
	if !ok || revision < 1 || current.binding.Identity.SiteID != site || current.binding.Identity.Generation != generation {
		return
	}
	if current.approvalFloor < revision {
		current.approvalFloor = revision
	}
	if current.proof.ApprovalVersion <= revision {
		current.proof = connectionProof{}
	}
	c.devices[agent] = current
}

func (c *Connections) revokeBinding(binding connectionBinding) {
	c.mu.Lock()
	current, ok := c.devices[binding.Identity.AgentID]
	if ok && current.binding == binding {
		delete(c.devices, binding.Identity.AgentID)
	} else {
		ok = false
	}
	c.mu.Unlock()
	if ok {
		current.close()
	}
}

func (c *Connections) claimRecovery(start connectionSnapshot, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	current, ok := c.devices[start.Binding.Identity.AgentID]
	if !ok || c.draining || current.binding != start.Binding || current.fence != start.Fence || current.proof != (connectionProof{}) || now.Before(current.recoverAfter) {
		return false
	}
	current.recoverAfter = now.Add(30 * time.Second)
	c.devices[start.Binding.Identity.AgentID] = current
	return true
}

// Revoke is called after the credential transaction commits. Network teardown
// is deliberately not described as atomic with the database mutation.
func (c *Connections) Revoke(deviceID string, generation int64) {
	c.mu.Lock()
	current, ok := c.devices[deviceID]
	if ok && current.binding.Identity.Generation == generation {
		delete(c.devices, deviceID)
	} else {
		ok = false
	}
	c.mu.Unlock()
	if ok {
		current.close()
	}
}
func (c *Connections) Drain() {
	c.mu.Lock()
	c.draining = true
	sockets := make([]deviceConnection, 0, len(c.devices))
	for _, v := range c.devices {
		sockets = append(sockets, v)
	}
	c.devices = map[string]deviceConnection{}
	c.mu.Unlock()
	for _, socket := range sockets {
		socket.close()
	}
}
func (c *Connections) Close() { c.Drain() }
