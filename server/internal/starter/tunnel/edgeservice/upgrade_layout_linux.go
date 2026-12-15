//go:build linux && amd64

package edgeservice

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"syscall"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
)

type deploymentV2 struct {
	Format          string `json:"format"`
	InstanceID      string `json:"instanceId"`
	Version         int64  `json:"version"`
	CurrentSlot     string `json:"currentSlot"`
	PreviousSlot    string `json:"previousSlot"`
	UID             uint32 `json:"uid"`
	GID             uint32 `json:"gid"`
	SecurityVersion int64  `json:"securityVersion"`
	ConfigSHA       string `json:"configSHA256"`
	CAHash          string `json:"caSHA256"`
	SecurityDigest  string `json:"securityDigest"`
	CredentialName  string `json:"credentialName"`
}

func (d deploymentV2) valid() bool {
	return d.Format == "starter-edge-deployment/v2" && agentmeta.CanonicalUUID(d.InstanceID) && d.Version > 0 && agentmeta.CanonicalUUID(d.CurrentSlot) && (d.PreviousSlot == "" || agentmeta.CanonicalUUID(d.PreviousSlot) && d.PreviousSlot != d.CurrentSlot) && d.UID > 0 && d.GID > 0 && d.SecurityVersion > 0 && agentmeta.Digest(d.ConfigSHA, 32) && agentmeta.Digest(d.CAHash, 32) && agentmeta.Digest(d.SecurityDigest, 32) && validCredentialName(d.CredentialName)
}

type slotV2 struct {
	Format      string                   `json:"format"`
	InstanceID  string                   `json:"instanceId"`
	SlotID      string                   `json:"slotId"`
	OperationID string                   `json:"operationId"`
	Descriptor  agentartifact.Descriptor `json:"descriptor"`
}
type markerV2 struct {
	Format, InstanceID, SlotID, OperationID string
}

func (s slotV2) valid() bool {
	d := s.Descriptor
	return s.Format == "starter-edge-slot/v2" && agentmeta.CanonicalUUID(s.InstanceID) && agentmeta.CanonicalUUID(s.SlotID) && agentmeta.CanonicalUUID(s.OperationID) && d.Format == "starter-edge-artifact/v1" && d.Filename == "starteredge" && d.Info.Valid() && d.GoVersion == runtime.Version() && d.Size > 0 && d.Size <= agentartifact.MaxSize && agentmeta.Digest(d.SHA256, 32)
}
func securityDir(id string) string    { return "/etc/starteredge/" + id }
func deploymentFile(id string) string { return securityDir(id) + "/deployment.json" }

func strictFile(root *os.Root, name string, limit int64, mode os.FileMode, uid, gid uint32) ([]byte, error) {
	f, err := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return nil, journalFailed("layout_open_failed", err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return nil, journalFailed("layout_stat_failed", err)
	}
	id, ok := journalIdentity(st)
	if !ok || st.Mode() != mode || !st.Mode().IsRegular() || id.uid != uid || id.gid != gid || st.Sys().(*syscall.Stat_t).Nlink != 1 || st.Size() < 1 || st.Size() > limit {
		return nil, ErrService
	}
	raw, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, journalFailed("layout_read_failed", err)
	}
	named, err := root.Lstat(name)
	if err != nil {
		return nil, journalFailed("layout_path_failed", err)
	}
	actual, ok := journalIdentity(named)
	if !ok || actual != id || named.Size() != st.Size() || int64(len(raw)) != st.Size() {
		return nil, ErrService
	}
	return raw, nil
}
func strictJSON(raw []byte, out any) error {
	if httpinput.Decode(raw, out) != nil {
		return ErrService
	}
	canonical, err := json.Marshal(out)
	if err != nil || !bytes.Equal(canonical, raw) {
		return ErrService
	}
	return nil
}
func fixedRoot(path string, mode os.FileMode, uid, gid uint32) (*os.Root, error) {
	if directory(path, mode, int(uid), int(gid), false) != nil {
		return nil, ErrService
	}
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, journalFailed("layout_directory_open_failed", err)
	}
	st, err := root.Stat(".")
	if err != nil {
		root.Close()
		return nil, journalFailed("layout_directory_stat_failed", err)
	}
	id, ok := journalIdentity(st)
	named, e := os.Lstat(path)
	if !ok || id.uid != uid || id.gid != gid || st.Mode() != os.ModeDir|mode || e != nil || !os.SameFile(st, named) {
		root.Close()
		return nil, ErrService
	}
	return root, nil
}
func closedLayout(root *os.Root, allowed map[string]bool) error {
	dir, err := root.Open(".")
	if err != nil {
		return journalFailed("layout_inventory_failed", err)
	}
	entries, err := dir.ReadDir(len(allowed) + 1)
	e := dir.Close()
	if err != nil && !errors.Is(err, io.EOF) {
		return journalFailed("layout_inventory_failed", err)
	}
	if e != nil {
		return journalFailed("layout_close_failed", e)
	}
	if len(entries) > len(allowed) {
		return ErrService
	}
	for _, entry := range entries {
		directory, known := allowed[entry.Name()]
		if !known || entry.IsDir() != directory || entry.Type()&os.ModeSymlink != 0 || !directory && !entry.Type().IsRegular() {
			return ErrService
		}
	}
	return nil
}

// Only an already-opened, fixed-root FD reaches this primitive in production.
// The expected old bytes and instance flock fence replacements. New-file
// publication is exclusive; tests use owned FDs without an install-root option.
func publishLayout(ctx context.Context, root *os.Root, name, operation string, raw, expected []byte, mode os.FileMode, uid, gid uint32) (out error) {
	if ctx == nil || !agentmeta.CanonicalUUID(operation) || len(raw) < 1 || len(raw) > 8192 || (name != "deployment.json" && unitNameFromFile(name) == "") {
		return ErrService
	}
	if err := ctx.Err(); err != nil {
		return journalFailed("layout_cancelled", err)
	}
	identityBefore, err := layoutDirectoryIdentity(root)
	if err != nil {
		return err
	}
	tmp := name + ".next-" + operation
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return journalFailed("layout_temporary_failed", err)
	}
	st, err := f.Stat()
	if err != nil {
		f.Close()
		return journalFailed("layout_stat_failed", err)
	}
	identity, ok := journalIdentity(st)
	if !ok {
		f.Close()
		return ErrService
	}
	closed, pending := false, true
	defer func() {
		if !closed {
			if e := f.Close(); e != nil {
				out = errors.Join(out, journalFailed("layout_close_failed", e))
			}
		}
		if pending {
			h := upgradeJournalFiles{root: root}
			out = errors.Join(out, h.removeOwnTemp(tmp, identity))
		}
	}()
	if err = f.Chown(int(uid), int(gid)); err != nil {
		return journalFailed("layout_owner_failed", err)
	}
	identity.uid = uid
	identity.gid = gid
	if err = f.Chmod(mode); err != nil {
		return journalFailed("layout_mode_failed", err)
	}
	identity.mode = mode
	if n, e := f.Write(raw); e != nil {
		return journalFailed("layout_write_failed", e)
	} else if n != len(raw) {
		return journalFailed("layout_short_write", io.ErrShortWrite)
	}
	if err = f.Sync(); err != nil {
		return journalFailed("layout_sync_failed", err)
	}
	err = f.Close()
	closed = true
	if err != nil {
		return journalFailed("layout_close_failed", err)
	}
	if expected == nil {
		if _, e := root.Lstat(name); !errors.Is(e, os.ErrNotExist) {
			return ErrService
		}
	} else {
		old, e := strictFile(root, name, 8192, mode, uid, gid)
		if e != nil {
			return e
		}
		if !bytes.Equal(old, expected) {
			return errJournalVersion
		}
	}
	if err = ctx.Err(); err != nil {
		return journalFailed("layout_cancelled", err)
	}
	currentDirectory, e := layoutDirectoryIdentity(root)
	if e != nil {
		return e
	}
	if currentDirectory != identityBefore {
		return journalFailed("layout_directory_changed", nil)
	}
	if expected == nil {
		if err = root.Link(tmp, name); err != nil {
			return journalFailed("layout_publication_failed", err)
		}
		pending = false
		h := upgradeJournalFiles{root: root}
		err = h.removeOwnTemp(tmp, identity)
	} else {
		if err = root.Rename(tmp, name); err != nil {
			return journalFailed("layout_publication_failed", err)
		}
		pending = false
		h := upgradeJournalFiles{root: root}
		err = h.sync()
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return journalFailed("layout_publication_unknown", err)
	}
	return nil
}
func layoutDirectoryIdentity(root *os.Root) (journalFileIdentity, error) {
	st, err := root.Stat(".")
	if err != nil {
		return journalFileIdentity{}, journalFailed("layout_directory_unconfirmed", err)
	}
	named, err := os.Lstat(root.Name())
	if err != nil {
		return journalFileIdentity{}, journalFailed("layout_directory_path_unconfirmed", err)
	}
	id, ok := journalIdentity(st)
	if !ok || !st.IsDir() || !os.SameFile(st, named) || named.Mode() != st.Mode() {
		return journalFileIdentity{}, journalFailed("layout_directory_changed", nil)
	}
	return id, nil
}
func unitNameFromFile(name string) string {
	if len(name) != len(unitName("11111111-1111-4111-8111-111111111111")) {
		return ""
	}
	id := name[len("starteredge-") : len(name)-len(".service")]
	if !agentmeta.CanonicalUUID(id) || unitName(id) != name {
		return ""
	}
	return name
}
func slotProof(root *os.Root, names []string) (upgradeDirectoryProof, []upgradeFileProof, error) {
	st, err := root.Stat(".")
	if err != nil {
		return upgradeDirectoryProof{}, nil, ErrService
	}
	id, ok := journalIdentity(st)
	if !ok {
		return upgradeDirectoryProof{}, nil, ErrService
	}
	d := upgradeDirectoryProof{Device: id.device, Inode: id.inode, UID: id.uid, GID: id.gid, Mode: uint32(st.Mode().Perm())}
	var proofs []upgradeFileProof
	for _, name := range names {
		st, e := root.Lstat(name)
		if e != nil {
			return d, nil, ErrService
		}
		id, ok := journalIdentity(st)
		if !ok || !st.Mode().IsRegular() || st.Size() < 1 || st.Size() > proofLimit(name) {
			return d, nil, ErrService
		}
		f, e := root.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW, 0)
		if e != nil {
			return d, nil, ErrService
		}
		h := sha256.New()
		n, e := io.Copy(h, io.LimitReader(f, proofLimit(name)+1))
		ce := f.Close()
		if e != nil || ce != nil || n != st.Size() {
			return d, nil, ErrService
		}
		p := upgradeFileProof{Name: name, SHA256: hex.EncodeToString(h.Sum(nil)), Size: n, Mode: uint32(st.Mode().Perm()), UID: id.uid, GID: id.gid, Device: id.device, Inode: id.inode}
		if readUpgradeFileProof(root, p) != nil {
			return d, nil, ErrService
		}
		proofs = append(proofs, p)
	}
	return d, proofs, nil
}

func closedCandidateBundle(path string) error {
	r, err := os.OpenRoot(path)
	if err != nil {
		return journalFailed("bundle_open_failed", err)
	}
	defer r.Close()
	if err = closedLayout(r, map[string]bool{"starteredge": false, "starteredge-artifact.json": false}); err != nil {
		return err
	}
	for _, name := range []string{"starteredge", "starteredge-artifact.json"} {
		if _, err = r.Lstat(name); err != nil {
			return ErrService
		}
	}
	return nil
}
func readSlotV2(id, slot string, gid uint32) (slotV2, error) {
	var s slotV2
	if !agentmeta.CanonicalUUID(id) || !agentmeta.CanonicalUUID(slot) {
		return s, ErrService
	}
	r, err := fixedRoot(slotDir(id, slot), 0750, 0, gid)
	if err != nil {
		return s, err
	}
	defer r.Close()
	if err := closedLayout(r, map[string]bool{"starteredge": false, "slot.json": false, "preparation.json": false}); err != nil {
		return s, err
	}
	raw, err := strictFile(r, "slot.json", 8192, 0600, 0, 0)
	if err != nil {
		return slotV2{}, err
	}
	if strictJSON(raw, &s) != nil || !s.valid() || s.InstanceID != id || s.SlotID != slot {
		return slotV2{}, ErrService
	}
	raw, err = strictFile(r, "preparation.json", 2048, 0600, 0, 0)
	var marker markerV2
	if err != nil {
		return slotV2{}, err
	}
	if strictJSON(raw, &marker) != nil || marker != (markerV2{"starter-edge-preparation/v2", id, slot, s.OperationID}) {
		return slotV2{}, ErrService
	}
	st, err := r.Lstat("starteredge")
	if err != nil {
		return slotV2{}, ErrService
	}
	identity, ok := journalIdentity(st)
	if !ok {
		return slotV2{}, ErrService
	}
	p := upgradeFileProof{Name: "starteredge", SHA256: s.Descriptor.SHA256, Size: s.Descriptor.Size, Mode: 0755, UID: 0, GID: gid, Device: identity.device, Inode: identity.inode}
	if err = readUpgradeFileProof(r, p); err != nil {
		return slotV2{}, err
	}
	return s, nil
}
func verifyAccount(id string, uid, gid uint32) error {
	u, err := user.Lookup(userName(id))
	if err != nil || u.Name != "Starter edge "+id || u.Uid != strconv.FormatUint(uint64(uid), 10) || u.Gid != strconv.FormatUint(uint64(gid), 10) {
		return ErrService
	}
	g, err := user.LookupGroup(userName(id))
	if err != nil || g.Gid != u.Gid {
		return ErrService
	}
	return nil
}
func readDeploymentV2(id string) (deploymentV2, []byte, edge.Config, error) {
	return readDeploymentPrepared(id, "")
}
func readDeploymentForJournal(id string, j upgradeJournal, prepare bool) (deploymentV2, []byte, edge.Config, error) {
	name := ""
	if prepare && j.PublicationPreparation != nil && (j.Phase == "old-stopped" || j.Phase == "publication-next-cleaning" || j.Phase == "discard-planned") {
		name = "deployment.json.next-" + j.OperationID
	}
	return readDeploymentPrepared(id, name)
}
func readDeploymentPrepared(id, prepared string) (deploymentV2, []byte, edge.Config, error) {
	var d deploymentV2
	var cfg edge.Config
	if !agentmeta.CanonicalUUID(id) {
		return d, nil, cfg, ErrService
	}
	// Read the private owner-bound record first; its GID is checked against the
	// directory/account before it can select any operation or configuration.
	raw, err := readRegular(deploymentFile(id), 8192, 0, true)
	if err != nil {
		return d, nil, cfg, err
	}
	if strictJSON(raw, &d) != nil || !d.valid() || d.InstanceID != id {
		return d, nil, cfg, ErrService
	}
	r, err := fixedRoot(securityDir(id), 0750, 0, d.GID)
	if err != nil {
		return d, nil, cfg, err
	}
	defer r.Close()
	if verifyAccount(id, d.UID, d.GID) != nil {
		return d, nil, cfg, ErrService
	}
	allowed := map[string]bool{"deployment.json": false, "edge.json": false, "control-ca.pem": false, "journal": true}
	if prepared != "" {
		allowed[prepared] = false
	}
	if err := closedLayout(r, allowed); err != nil {
		return d, nil, cfg, err
	}
	cfg, err = readSafetyV2(r, d, raw)
	if err != nil {
		return d, nil, cfg, err
	}
	return d, raw, cfg, nil
}

func readSafetyV2(r *os.Root, d deploymentV2, raw []byte) (edge.Config, error) {
	var cfg edge.Config
	id := d.InstanceID
	checked, err := strictFile(r, "deployment.json", 8192, 0600, 0, 0)
	if err != nil {
		return cfg, err
	}
	if !bytes.Equal(raw, checked) {
		return cfg, ErrService
	}
	config, err := strictFile(r, "edge.json", 32768, 0640, 0, d.GID)
	if err != nil {
		return cfg, err
	}
	if sum(config) != d.ConfigSHA {
		return cfg, ErrService
	}
	cfg, err = edge.ParseConfig(config)
	if err != nil || cfg.CAFile != securityDir(id)+"/control-ca.pem" || cfg.CredentialFile != stateDir(id)+"/"+d.CredentialName {
		return cfg, ErrService
	}
	ca, err := strictFile(r, "control-ca.pem", 1<<20, 0640, 0, d.GID)
	if err != nil {
		return cfg, err
	}
	if sum(ca) != d.CAHash {
		return cfg, ErrService
	}
	digest, err := edge.SecurityDigest(cfg, ca)
	if err != nil || digest != d.SecurityDigest {
		return cfg, ErrService
	}
	return cfg, nil
}

func currentCredential(id string, d deploymentV2, cfg edge.Config) (edge.Credential, error) {
	var c edge.Credential
	r, err := fixedRoot(stateDir(id), 0700, d.UID, d.GID)
	if err != nil {
		return c, err
	}
	defer r.Close()
	raw, err := strictFile(r, d.CredentialName, 4096, 0600, d.UID, d.GID)
	if err != nil {
		return edge.Credential{}, err
	}
	if !credentialFor(raw, id) || httpinput.Decode(raw, &c) != nil || cfg.CredentialFile != stateDir(id)+"/"+d.CredentialName {
		return edge.Credential{}, ErrService
	}
	return c, nil
}

func legacyUpgradeGuard(id string) error {
	_, err := os.Lstat(securityDir(id))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	// Any explicit layout attempt (including unknown/partial) blocks old writes.
	// The operator must inspect the v2/journal path; never replay an old action.
	return ErrService
}

// These value builders do not authorize IO. The executor supplies already
// inspected inputs, then independently checks files, loaded unit and process.
func adoptedDeployment(old serviceRecord, cfg edge.Config, ca []byte, slot string) (deploymentV2, edge.Config, []byte, error) {
	var d deploymentV2
	if old.Version < 1 || old.Version == int64(^uint64(0)>>1) || old.UID < 1 || old.GID < 1 || uint64(old.UID) > 1<<32-1 || uint64(old.GID) > 1<<32-1 || !agentmeta.CanonicalUUID(old.InstanceID) || !agentmeta.CanonicalUUID(slot) || slot == old.SlotID || cfg.CAFile != slotDir(old.InstanceID, old.SlotID)+"/control-ca.pem" || cfg.CredentialFile != stateDir(old.InstanceID)+"/"+filepath.Base(cfg.CredentialFile) {
		return d, edge.Config{}, nil, ErrService
	}
	digest, err := edge.SecurityDigest(cfg, ca)
	if err != nil {
		return d, edge.Config{}, nil, err
	}
	next := cfg
	next.CAFile = securityDir(old.InstanceID) + "/control-ca.pem"
	newDigest, err := edge.SecurityDigest(next, ca)
	if err != nil || newDigest != digest {
		return d, edge.Config{}, nil, ErrService
	}
	raw, err := json.Marshal(next)
	if err != nil {
		return d, edge.Config{}, nil, ErrService
	}
	d = deploymentV2{Format: "starter-edge-deployment/v2", InstanceID: old.InstanceID, Version: old.Version + 1, CurrentSlot: slot, UID: uint32(old.UID), GID: uint32(old.GID), SecurityVersion: 1, ConfigSHA: sum(raw), CAHash: sum(ca), SecurityDigest: digest, CredentialName: filepath.Base(cfg.CredentialFile)}
	if !d.valid() {
		return deploymentV2{}, edge.Config{}, nil, ErrService
	}
	return d, next, raw, nil
}
func switchedDeployment(d deploymentV2, j upgradeJournal) (deploymentV2, error) {
	if !d.valid() || !j.valid() || !safetyMatches(d, j) || d.CurrentSlot != j.CurrentSlot || d.Version != j.ExpectedDeploymentVersion || j.Phase != "old-stopped" || j.Operation == "adopt" || j.Operation == "rollback" && d.PreviousSlot != j.CandidateSlot || j.Operation == "upgrade" && d.PreviousSlot != "" {
		return deploymentV2{}, ErrService
	}
	next := d
	next.Version = j.TargetDeploymentVersion
	next.CurrentSlot = j.CandidateSlot
	next.PreviousSlot = j.CurrentSlot
	if !next.valid() {
		return deploymentV2{}, ErrService
	}
	return next, nil
}

// Slot values have already passed the fixed-root reader. This shared boundary
// runs before each switch effect; it grants no authority by itself.
func checkSwitchSlotValues(d deploymentV2, j upgradeJournal, current, candidate slotV2) error {
	if !d.valid() || !j.valid() || !safetyMatches(d, j) || j.Operation == "adopt" || !journalSlotMatches(j, current, false) || !journalSlotMatches(j, candidate, true) {
		return ErrService
	}
	switch j.Phase {
	case "staged", "old-stopped":
		if d.Version == j.ExpectedDeploymentVersion && d.CurrentSlot == j.CurrentSlot && (j.Operation == "upgrade" && d.PreviousSlot == "" || j.Operation == "rollback" && d.PreviousSlot == j.CandidateSlot) {
			return nil
		}
	case "published", "reloaded", "candidate-started":
		if d.Version == j.TargetDeploymentVersion && d.CurrentSlot == j.CandidateSlot && d.PreviousSlot == j.CurrentSlot {
			return nil
		}
	}
	return ErrService
}

func journalSlotMatches(j upgradeJournal, s slotV2, candidate bool) bool {
	if !s.valid() || s.InstanceID != j.InstanceID {
		return false
	}
	if !candidate {
		return s.SlotID == j.CurrentSlot && s.Descriptor.SHA256 == j.CurrentSHA
	}
	// A rollback uses a slot created by an earlier operation. Only a new slot
	// must have been created by this journal's operation.
	return s.SlotID == j.CandidateSlot && s.Descriptor.SHA256 == j.CandidateSHA && (j.CandidateOrigin != "new-slot" || s.OperationID == j.OperationID)
}
