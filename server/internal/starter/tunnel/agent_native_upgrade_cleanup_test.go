//go:build linux && amd64

package tunnel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/httpinput"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentartifact"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

type nativeUpgradeNamespace struct {
	Parent           string `json:"parent"`
	Instance         string `json:"instance"`
	Deployment       string `json:"deployment"`
	Config           string `json:"config"`
	CA               string `json:"ca"`
	JournalDirectory string `json:"journalDirectory"`
	Journal          string `json:"journal"`
}

func nativeUpgradeAbsent() nativeUpgradeNamespace {
	return nativeUpgradeNamespace{"absent", "absent", "absent", "absent", "absent", "absent", "absent"}
}
func nativeUpgradeNamespaces(id string) nativeUpgradeNamespace {
	unknown := nativeUpgradeNamespace{"unknown", "unknown", "unknown", "unknown", "unknown", "unknown", "unknown"}
	if !agentmeta.CanonicalUUID(id) {
		return unknown
	}
	etc, e := os.Lstat("/etc")
	if e != nil || !nativeSafeRoot(nativeFact(etc)) {
		return unknown
	}
	_, e = os.Lstat("/etc/starteredge")
	if errors.Is(e, os.ErrNotExist) {
		return nativeUpgradeAbsent()
	}
	if e == nil {
		unknown.Parent = "present"
	}
	// A private child is never falsely labelled absent after EACCES. Only the
	// independently absent fixed parent proves the entire subtree absent.
	return unknown
}

type nativeUpgradeDeployment struct {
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
type nativeUpgradeSlot struct {
	Format      string                   `json:"format"`
	InstanceID  string                   `json:"instanceId"`
	SlotID      string                   `json:"slotId"`
	OperationID string                   `json:"operationId"`
	Descriptor  agentartifact.Descriptor `json:"descriptor"`
}
type nativeUpgradeMarker struct{ Format, InstanceID, SlotID, OperationID string }
type nativeUpgradeExpectedSlot struct {
	Descriptor agentartifact.Descriptor
	Operation  string
	Legacy     bool
}
type nativeUpgradeFile struct {
	Path   string
	Object nativeCleanupObject
	SHA    string
}
type nativeUpgradeDir struct {
	Path   string
	Object nativeCleanupObject
	Names  string
}
type nativeUpgradeTree struct {
	Files []nativeUpgradeFile
	Dirs  []nativeUpgradeDir
}

// Private bounded JSON is consumed in memory only; this is not a report field.
type nativeUpgradePrivateBuffer struct{ bytes []byte }

func (b *nativeUpgradePrivateBuffer) Write(p []byte) (int, error) {
	if len(p) > 8192-len(b.bytes) {
		return 0, errors.New("finite native upgrade inspection exceeded")
	}
	b.bytes = append(b.bytes, p...)
	return len(p), nil
}
func nativeUpgradeRead(ctx context.Context, id, kind, slot string) ([]byte, error) {
	if !nativeExclusiveVM() || !agentmeta.CanonicalUUID(id) {
		return nil, ErrInvalid
	}
	path := "/etc/starteredge/" + id
	switch kind {
	case "deployment":
		path += "/deployment.json"
	case "journal":
		path += "/journal/upgrade.json"
	case "slot", "marker":
		if !agentmeta.CanonicalUUID(slot) {
			return nil, ErrInvalid
		}
		path = "/opt/starteredge/" + id + "/" + slot + "/"
		if kind == "slot" {
			path += "slot.json"
		} else {
			path += "preparation.json"
		}
	default:
		return nil, ErrInvalid
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/sudo", "-n", "--", "/usr/bin/cat", "--", path)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	out := &nativeUpgradePrivateBuffer{}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	e := cmd.Run()
	return out.bytes, e
}
func nativeUpgradeHash(ctx context.Context, path string) (string, bool) {
	raw, e := nativeCleanupCommand(ctx, "/usr/bin/sha256sum", "--", path)
	if e != nil || !strings.HasSuffix(string(raw), "  "+path+"\n") {
		return "", false
	}
	s := strings.TrimSuffix(string(raw), "  "+path+"\n")
	return s, agentmeta.Digest(s, 32)
}
func nativeUpgradeFileSame(a, b nativeUpgradeFile) bool {
	return a.Path == b.Path && nativeCleanupSame(a.Object, b.Object) && a.SHA == b.SHA && agentmeta.Digest(a.SHA, 32)
}
func nativeUpgradeSlotBound(s nativeUpgradeSlot, m nativeUpgradeMarker, id, slot string, want nativeUpgradeExpectedSlot) bool {
	return !want.Legacy && agentmeta.CanonicalUUID(want.Operation) && s.Format == "starter-edge-slot/v2" && s.InstanceID == id && s.SlotID == slot && s.OperationID == want.Operation && s.Descriptor == want.Descriptor && m == (nativeUpgradeMarker{"starter-edge-preparation/v2", id, slot, want.Operation})
}
func nativeUpgradeJournalBound(raw []byte, id, operation string, version int64) bool {
	var fields map[string]json.RawMessage
	if len(raw) > 8192 || httpinput.Decode(raw, &fields) != nil {
		return false
	}
	keys := strings.Fields("format instanceId operationId version expectedDeploymentVersion targetDeploymentVersion operation candidateOrigin currentSlot candidateSlot currentSHA256 candidateSHA256 currentUnitSHA256 candidateUnitSHA256 securityVersion configSHA256 legacyConfigSHA256 caSHA256 securityDigest catalogRevision catalogDigest oldPID oldProcessSHA256 serviceUID serviceGID cleanupDirectory cleanupFiles phase")
	if len(fields) < len(keys) || len(fields) > len(keys)+2 {
		return false
	}
	for _, k := range keys {
		if _, ok := fields[k]; !ok {
			return false
		}
	}
	allowed := map[string]bool{}
	for _, key := range keys {
		allowed[key] = true
	}
	for _, key := range []string{"stagePreparation", "publicationPreparation"} {
		allowed[key] = true
	}
	for key := range fields {
		if !allowed[key] {
			return false
		}
	}
	if value, ok := fields["stagePreparation"]; ok {
		var candidateSHA string
		if json.Unmarshal(fields["candidateSHA256"], &candidateSHA) != nil || !agentmeta.Digest(candidateSHA, 32) || fields["publicationPreparation"] == nil {
			return false
		}
		var stage *struct {
			Descriptor    agentartifact.Descriptor `json:"descriptor"`
			SlotRecordSHA string                   `json:"slotRecordSHA256"`
			MarkerSHA     string                   `json:"markerSHA256"`
		}
		if httpinput.Decode(value, &stage) != nil || stage == nil || !stage.Descriptor.Info.Valid() || stage.Descriptor.Format != "starter-edge-artifact/v1" || stage.Descriptor.Filename != "starteredge" || stage.Descriptor.GoVersion != runtime.Version() || stage.Descriptor.SHA256 != candidateSHA || stage.Descriptor.Size < 1 || stage.Descriptor.Size > agentartifact.MaxSize || !agentmeta.Digest(stage.Descriptor.SHA256, 32) || !agentmeta.Digest(stage.SlotRecordSHA, 32) || !agentmeta.Digest(stage.MarkerSHA, 32) {
			return false
		}
	}
	if value, ok := fields["publicationPreparation"]; ok {
		type directory struct {
			Device uint64 `json:"device"`
			Inode  uint64 `json:"inode"`
			UID    uint32 `json:"uid"`
			GID    uint32 `json:"gid"`
			Mode   uint32 `json:"mode"`
		}
		var publication *struct {
			Unit       directory `json:"unitDirectory"`
			Deployment directory `json:"deploymentDirectory"`
			Before     string    `json:"beforeDeploymentSHA256"`
			After      string    `json:"afterDeploymentSHA256"`
		}
		if httpinput.Decode(value, &publication) != nil || publication == nil || publication.Unit.Inode == 0 || publication.Unit.UID != 0 || publication.Unit.GID != 0 || publication.Unit.Mode != 0755 || publication.Deployment.Inode == 0 || publication.Deployment.UID != 0 || publication.Deployment.GID == 0 || publication.Deployment.Mode != 0750 || !agentmeta.Digest(publication.After, 32) || publication.Before != "" && !agentmeta.Digest(publication.Before, 32) {
			return false
		}
	}
	var format, instance, op, phase string
	var v int64
	if json.Unmarshal(fields["format"], &format) != nil || json.Unmarshal(fields["instanceId"], &instance) != nil || json.Unmarshal(fields["operationId"], &op) != nil || json.Unmarshal(fields["version"], &v) != nil || json.Unmarshal(fields["phase"], &phase) != nil {
		return false
	}
	return format == "starter-edge-upgrade-journal/v1" && instance == id && op == operation && v == version && (phase == "adopted" || phase == "candidate-started" || phase == "cancelled" || phase == "discarded")
}
func nativeUpgradeCapture(ctx context.Context, id string, version, journalVersion int64, operation string, known map[string]nativeUpgradeExpectedSlot) (nativeUpgradeTree, nativeUpgradeDeployment, bool) {
	var tree nativeUpgradeTree
	var d nativeUpgradeDeployment
	if !nativeExclusiveVM() || !agentmeta.CanonicalUUID(id) || !agentmeta.CanonicalUUID(operation) {
		return tree, d, false
	}
	raw, e := nativeUpgradeRead(ctx, id, "deployment", "")
	if e != nil || httpinput.Decode(raw, &d) != nil || d.Format != "starter-edge-deployment/v2" || d.InstanceID != id || d.Version != version || d.UID == 0 || d.GID == 0 || d.CredentialName != "credential.json" || d.SecurityVersion != 1 {
		return tree, d, false
	}
	a, g, n, gid := nativeCleanupAccountNow("se-" + strings.ReplaceAll(id, "-", "")[:24])
	uid, ok := nativeCleanupUID(a.UID)
	group, okg := nativeCleanupUID(a.GID)
	if !ok || !okg || uid != d.UID || group != d.GID || !nativeCleanupOwnedAccount(nativeCleanupSnapshot{Account: a, GroupPresence: g, GroupName: n, GroupGID: gid}, id) {
		return tree, d, false
	}
	j, e := nativeUpgradeRead(ctx, id, "journal", "")
	if e != nil || !nativeUpgradeJournalBound(j, id, operation, journalVersion) {
		return tree, d, false
	}
	addDir := func(path string, mode uint32, gid uint32, names string) bool {
		o := nativeCleanupStat(ctx, path)
		actual, read := nativeCleanupList(ctx, path)
		if o.Presence != "present" || o.Mode != mode || o.UID != 0 || o.GID != gid || o.Inode == 0 || !read || actual != names {
			return false
		}
		tree.Dirs = append(tree.Dirs, nativeUpgradeDir{path, o, names})
		return true
	}
	addFile := func(path string, mode, gid uint32, max uint64, expected string) bool {
		o := nativeCleanupStat(ctx, path)
		h, ok := nativeUpgradeHash(ctx, path)
		if o.Presence != "present" || o.Mode != mode || o.UID != 0 || o.GID != gid || o.Links != 1 || o.Size < 1 || o.Size > max || !ok || expected != "" && h != expected {
			return false
		}
		tree.Files = append(tree.Files, nativeUpgradeFile{path, o, h})
		return true
	}
	base := "/opt/starteredge/" + id
	security := "/etc/starteredge/" + id
	names, read := nativeCleanupList(ctx, base)
	if !read {
		return tree, d, false
	}
	slots := strings.Fields(names)
	if len(slots) < 1 || len(slots) > 2 || !containsNativeSlot(slots, d.CurrentSlot) || d.PreviousSlot != "" && !containsNativeSlot(slots, d.PreviousSlot) {
		return tree, d, false
	}
	// Directories are ordered child-before-parent for exact rmdir later.
	for _, slot := range slots {
		want, exists := known[slot]
		if !agentmeta.CanonicalUUID(slot) || !exists || want.Legacy {
			return tree, d, false
		}
		slotRaw, e := nativeUpgradeRead(ctx, id, "slot", slot)
		markerRaw, me := nativeUpgradeRead(ctx, id, "marker", slot)
		var s nativeUpgradeSlot
		var m nativeUpgradeMarker
		if e != nil || me != nil || httpinput.Decode(slotRaw, &s) != nil || httpinput.Decode(markerRaw, &m) != nil || !nativeUpgradeSlotBound(s, m, id, slot, want) {
			return tree, d, false
		}
		path := base + "/" + slot
		if !addDir(path, 0040750, d.GID, "preparation.json\nslot.json\nstarteredge\n") {
			return tree, d, false
		}
		for _, f := range []struct {
			name      string
			mode, gid uint32
			max       uint64
			sha       string
		}{{"starteredge", 0100755, d.GID, 16 << 20, want.Descriptor.SHA256}, {"slot.json", 0100600, 0, 8192, ""}, {"preparation.json", 0100600, 0, 2048, ""}} {
			if !addFile(path+"/"+f.name, f.mode, f.gid, f.max, f.sha) {
				return tree, d, false
			}
		}
	}
	if !addDir(security+"/journal", 0040700, 0, "upgrade.json\n") || !addDir(security, 0040750, d.GID, "control-ca.pem\ndeployment.json\nedge.json\njournal\n") || !addDir("/etc/starteredge", 0040755, 0, id+"\n") || !addDir(base, 0040755, 0, names) {
		return tree, d, false
	}
	for _, f := range []struct {
		name      string
		mode, gid uint32
		max       uint64
		sha       string
	}{{"edge.json", 0100640, d.GID, 32768, d.ConfigSHA}, {"control-ca.pem", 0100640, d.GID, 1 << 20, d.CAHash}, {"deployment.json", 0100600, 0, 8192, ""}, {"journal/upgrade.json", 0100600, 0, 8192, ""}} {
		if !addFile(security+"/"+f.name, f.mode, f.gid, f.max, f.sha) {
			return tree, d, false
		}
	}
	return tree, d, true
}
func nativeUpgradeSync(ctx context.Context, path string) bool {
	// Fixture-only fixed command. The caller derives every directory from the
	// recorded UUID/closed tree, never an external input or install-root override.
	_, e := nativeCleanupCommand(ctx, "/usr/bin/python3", "-c", "import os,sys; f=os.open(sys.argv[1],os.O_RDONLY|os.O_DIRECTORY|os.O_NOFOLLOW); os.fsync(f); os.close(f)", path)
	return e == nil
}

// The capture is private, but deletion still revalidates a finite fixed path
// grammar and a closed tree, not arbitrary paths carried in a snapshot.
func nativeUpgradeTreeBound(id string, tree nativeUpgradeTree) bool {
	if !agentmeta.CanonicalUUID(id) || len(tree.Files) < 7 || len(tree.Files) > 10 || len(tree.Dirs) < 5 || len(tree.Dirs) > 6 {
		return false
	}
	security, base := "/etc/starteredge/"+id, "/opt/starteredge/"+id
	dirs := map[string]nativeUpgradeDir{}
	order := map[string]int{}
	for i, d := range tree.Dirs {
		if _, ok := dirs[d.Path]; ok {
			return false
		}
		dirs[d.Path] = d
		order[d.Path] = i
	}
	leaf, ok := dirs[security]
	if !ok || leaf.Object.GID == 0 {
		return false
	}
	gid := leaf.Object.GID
	slots := map[string]bool{}
	for _, d := range tree.Dirs {
		mode, group := uint32(0040755), uint32(0)
		switch d.Path {
		case security:
			mode, group = 0040750, gid
		case security + "/journal":
			mode = 0040700
		case "/etc/starteredge", base:
		default:
			slot := strings.TrimPrefix(d.Path, base+"/")
			if !agentmeta.CanonicalUUID(slot) || d.Path != base+"/"+slot {
				return false
			}
			slots[slot] = true
			mode, group = 0040750, gid
		}
		if d.Object.Presence != "present" || d.Object.Mode != mode || d.Object.UID != 0 || d.Object.GID != group || d.Object.Inode == 0 {
			return false
		}
	}
	if len(slots) < 1 || len(slots) > 2 || len(dirs) != 4+len(slots) {
		return false
	}
	for _, path := range []string{security, security + "/journal", "/etc/starteredge", base} {
		if _, ok := dirs[path]; !ok {
			return false
		}
	}
	names := map[string][]string{}
	seen := map[string]bool{}
	for _, f := range tree.Files {
		if seen[f.Path] {
			return false
		}
		seen[f.Path] = true
		parent, name := filepath.Dir(f.Path), filepath.Base(f.Path)
		mode, group, max := uint32(0100600), uint32(0), uint64(8192)
		switch parent {
		case security:
			switch name {
			case "edge.json":
				mode, group, max = 0100640, gid, 32768
			case "control-ca.pem":
				mode, group, max = 0100640, gid, 1<<20
			case "deployment.json":
			default:
				return false
			}
		case security + "/journal":
			if name != "upgrade.json" {
				return false
			}
		default:
			slot := strings.TrimPrefix(parent, base+"/")
			if !slots[slot] || parent != base+"/"+slot {
				return false
			}
			switch name {
			case "starteredge":
				mode, group, max = 0100755, gid, 16<<20
			case "slot.json":
			case "preparation.json":
				max = 2048
			default:
				return false
			}
		}
		if f.Object.Presence != "present" || f.Object.Mode != mode || f.Object.UID != 0 || f.Object.GID != group || f.Object.Inode == 0 || f.Object.Links != 1 || f.Object.Size < 1 || f.Object.Size > max || !agentmeta.Digest(f.SHA, 32) {
			return false
		}
		names[parent] = append(names[parent], name)
	}
	for _, d := range tree.Dirs {
		parent := filepath.Dir(d.Path)
		if _, ok := dirs[parent]; ok {
			if order[parent] <= order[d.Path] {
				return false
			}
			names[parent] = append(names[parent], filepath.Base(d.Path))
		}
	}
	for path, d := range dirs {
		sort.Strings(names[path])
		expected := strings.Join(names[path], "\n")
		if len(names[path]) > 0 {
			expected += "\n"
		}
		if d.Names != expected {
			return false
		}
	}
	// All mandatory fixed files must be present, not merely an allowed subset.
	for _, name := range []string{"edge.json", "control-ca.pem", "deployment.json", "journal/upgrade.json"} {
		if !seen[security+"/"+name] {
			return false
		}
	}
	for slot := range slots {
		for _, name := range []string{"starteredge", "slot.json", "preparation.json"} {
			if !seen[base+"/"+slot+"/"+name] {
				return false
			}
		}
	}
	return true
}
func nativeUpgradeCleanupTree(ctx context.Context, id string, tree nativeUpgradeTree) bool {
	if !nativeExclusiveVM() || !nativeUpgradeTreeBound(id, tree) {
		return false
	}
	n := nativeFixedNamespaces(ctx, id)
	if n.Unit != "absent" || n.Wants != "absent" || n.Service != "absent" {
		return false
	}
	remaining := map[string]string{}
	dirs := map[string]nativeUpgradeDir{}
	for _, d := range tree.Dirs {
		remaining[d.Path] = d.Names
		dirs[d.Path] = d
	}
	unchangedDir := func(path string) bool {
		d, ok := dirs[path]
		if !ok {
			return false
		}
		now := nativeCleanupStat(ctx, path)
		names, read := nativeCleanupList(ctx, path)
		return nativeCleanupSame(d.Object, now) && read && names == remaining[path]
	}
	removeName := func(parent, name string) {
		values := strings.Fields(remaining[parent])
		var next []string
		for _, v := range values {
			if v != name {
				next = append(next, v)
			}
		}
		sort.Strings(next)
		remaining[parent] = strings.Join(next, "\n")
		if len(next) > 0 {
			remaining[parent] += "\n"
		}
	}
	pending := map[string]bool{}
	for _, f := range tree.Files {
		pending[f.Path] = true
	}
	for _, f := range tree.Files {
		// Before each unlink, all remaining markers/records/bytes and every
		// closed directory must still match. A changed marker or foreign sibling
		// cannot be discovered only after deleting its binary. At most 10 files.
		for path := range dirs {
			if !unchangedDir(path) {
				return false
			}
		}
		for _, proof := range tree.Files {
			if !pending[proof.Path] {
				continue
			}
			now := nativeCleanupStat(ctx, proof.Path)
			h, ok := nativeUpgradeHash(ctx, proof.Path)
			if !ok || !nativeUpgradeFileSame(proof, nativeUpgradeFile{proof.Path, now, h}) {
				return false
			}
		}
		parent := filepath.Dir(f.Path)
		if _, e := nativeCleanupCommand(ctx, "/usr/bin/rm", "--", f.Path); e != nil || !nativeUpgradeSync(ctx, parent) {
			return false
		}
		delete(pending, f.Path)
		removeName(parent, filepath.Base(f.Path))
	}
	for _, d := range tree.Dirs {
		if !unchangedDir(d.Path) || remaining[d.Path] != "" {
			return false
		}
		parent := filepath.Dir(d.Path)
		if _, e := nativeCleanupCommand(ctx, "/usr/bin/rmdir", "--", d.Path); e != nil || !nativeUpgradeSync(ctx, parent) {
			return false
		}
		if _, ok := dirs[parent]; ok {
			removeName(parent, filepath.Base(d.Path))
		}
	}
	return nativeUpgradeNamespaces(id) == nativeUpgradeAbsent()
}
func nativeUpgradeFileDigest(raw []byte) string {
	s := sha256.Sum256(raw)
	return hex.EncodeToString(s[:])
}
