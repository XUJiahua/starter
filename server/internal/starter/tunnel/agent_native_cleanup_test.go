//go:build linux && amd64

package tunnel

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"os/user"
	"strconv"
	"strings"
	"syscall"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
)

// Only the existing native fixture's fixed objects. No product API or variable root.
type nativeCleanupObject struct {
	Presence                   string
	Mode                       uint32 // Linux stat type and permissions, never follow a symlink.
	UID, GID                   uint32
	Device, Inode, Size, Links uint64
	Entries                    string // closed, bounded ls projection, private (never in reports).
}
type nativeCleanupAccount struct{ Presence, Name, Comment, UID, GID string }
type nativeCleanupSnapshot struct {
	InitialAbsent, ServiceAbsent, AncestorsSafe           bool
	Account                                               nativeCleanupAccount
	GroupPresence, GroupName, GroupGID                    string
	OptParent, StateParent, Base, State, Credential, Lock nativeCleanupObject
}

func nativeCleanupAbsent(o nativeCleanupObject) bool {
	return o == nativeCleanupObject{Presence: "absent"}
}
func nativeCleanupDirectory(o nativeCleanupObject, uid, gid uint32) bool {
	return o.Presence == "present" && o.Inode > 0 && o.Mode == 0040700 && o.UID == uid && o.GID == gid
}
func nativeCleanupRootDirectory(o nativeCleanupObject) bool {
	return nativeCleanupDirectory(o, 0, 0) || o.Presence == "present" && o.Inode > 0 && o.Mode == 0040755 && o.UID == 0 && o.GID == 0
}
func nativeCleanupFile(o nativeCleanupObject, uid, gid uint32, max uint64) bool {
	return o.Presence == "present" && o.Inode > 0 && o.Mode == 0100600 && o.UID == uid && o.GID == gid && o.Links == 1 && o.Size <= max && o.Entries == ""
}
func nativeCleanupUID(raw string) (uint32, bool) {
	n, e := strconv.ParseUint(raw, 10, 32)
	return uint32(n), e == nil && n > 0 && strconv.FormatUint(n, 10) == raw
}
func nativeCleanupOwnedAccount(s nativeCleanupSnapshot, id string) bool {
	_, u := nativeCleanupUID(s.Account.UID)
	_, g := nativeCleanupUID(s.Account.GID)
	return s.Account.Presence == "present" && s.Account.Name == "se-"+strings.ReplaceAll(id, "-", "")[:24] && s.Account.Comment == "Starter edge "+id && u && g && s.GroupPresence == "present" && s.GroupName == s.Account.Name && s.GroupGID == s.Account.GID
}
func nativeCleanupAllowed(s nativeCleanupSnapshot, id string) bool {
	if !agentmeta.CanonicalUUID(id) || !s.InitialAbsent || !s.ServiceAbsent || !s.AncestorsSafe {
		return false
	}
	accountAbsent := s.Account == nativeCleanupAccount{Presence: "absent"}
	if accountAbsent {
		if s.GroupPresence != "absent" || s.GroupName != "" || s.GroupGID != "" {
			return false
		}
	} else if !nativeCleanupOwnedAccount(s, id) {
		return false
	}
	for _, pair := range [][2]nativeCleanupObject{{s.OptParent, s.Base}, {s.StateParent, s.State}} {
		parent, child := pair[0], pair[1]
		if nativeCleanupAbsent(parent) {
			if !nativeCleanupAbsent(child) {
				return false
			}
			continue
		}
		if !nativeCleanupRootDirectory(parent) {
			return false
		}
		expected := ""
		if !nativeCleanupAbsent(child) {
			expected = id + "\n"
		}
		if parent.Entries != expected {
			return false
		}
	}
	if !nativeCleanupAbsent(s.Base) && (!nativeCleanupRootDirectory(s.Base) || s.Base.Entries != "") {
		return false
	}
	if nativeCleanupAbsent(s.State) {
		if !nativeCleanupAbsent(s.Credential) {
			return false
		}
	} else {
		uid, _ := nativeCleanupUID(s.Account.UID)
		gid, _ := nativeCleanupUID(s.Account.GID)
		// mkdir/chown can stop before leaf ownership publication; only an empty
		// root-owned0700 leaf is then recoverable under the recorded absent UUID.
		leafOwned := !accountAbsent && nativeCleanupDirectory(s.State, uid, gid)
		partialEmpty := nativeCleanupDirectory(s.State, 0, 0) && s.State.Entries == "" && nativeCleanupAbsent(s.Credential)
		if !leafOwned && !partialEmpty {
			return false
		}
		if nativeCleanupAbsent(s.Credential) {
			if s.State.Entries != "" {
				return false
			}
		} else if !leafOwned || s.State.Entries != "credential.json\n" || !nativeCleanupFile(s.Credential, uid, gid, 4096) {
			return false
		}
	}
	return nativeCleanupAbsent(s.Lock) || nativeCleanupFile(s.Lock, 0, 0, 0)
}

// This bounded buffer never publishes command output, filenames or errors.
type nativeCleanupBuffer struct{ b []byte }

func (b *nativeCleanupBuffer) Write(p []byte) (int, error) {
	if len(p) > 1024-len(b.b) {
		return 0, errors.New("finite native inspection exceeded")
	}
	b.b = append(b.b, p...)
	return len(p), nil
}
func nativeCleanupCommand(ctx context.Context, program string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "/usr/bin/sudo", append([]string{"-n", "--", program}, args...)...)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	out := &nativeCleanupBuffer{}
	cmd.Stdout = out
	cmd.Stderr = io.Discard
	err := cmd.Run()
	return out.b, err
}
func nativeCleanupParseStat(raw []byte, err error) nativeCleanupObject {
	unknown := nativeCleanupObject{Presence: "unknown"}
	if err != nil || len(raw) > 256 || !strings.HasSuffix(string(raw), "\n") {
		return unknown
	}
	f := strings.Split(strings.TrimSuffix(string(raw), "\n"), ":")
	if len(f) != 7 {
		return unknown
	}
	nums := make([]uint64, 7)
	for i, v := range f {
		base, bits := 10, 64
		if i == 0 {
			base, bits = 16, 32
		}
		if i == 1 || i == 2 {
			bits = 32
		}
		n, e := strconv.ParseUint(v, base, bits)
		if e != nil || strconv.FormatUint(n, base) != v {
			return unknown
		}
		nums[i] = n
	}
	if nums[4] == 0 || nums[6] == 0 {
		return unknown
	}
	return nativeCleanupObject{Presence: "present", Mode: uint32(nums[0]), UID: uint32(nums[1]), GID: uint32(nums[2]), Device: nums[3], Inode: nums[4], Size: nums[5], Links: nums[6]}
}
func nativeCleanupFromInfo(st os.FileInfo) nativeCleanupObject {
	x, ok := st.Sys().(*syscall.Stat_t)
	if !ok || x.Size < 0 {
		return nativeCleanupObject{Presence: "unknown"}
	}
	return nativeCleanupObject{Presence: "present", Mode: x.Mode, UID: x.Uid, GID: x.Gid, Device: uint64(x.Dev), Inode: x.Ino, Size: uint64(x.Size), Links: uint64(x.Nlink)}
}
func nativeCleanupLstat(path string) nativeCleanupObject {
	st, e := os.Lstat(path)
	if e != nil {
		return nativeCleanupObject{Presence: nativeAbsence(e)}
	}
	return nativeCleanupFromInfo(st)
}
func nativeCleanupStat(ctx context.Context, path string) nativeCleanupObject {
	raw, e := nativeCleanupCommand(ctx, "/usr/bin/stat", "--printf=%f:%u:%g:%d:%i:%s:%h\n", "--", path)
	return nativeCleanupParseStat(raw, e)
}
func nativeCleanupList(ctx context.Context, path string) (string, bool) {
	raw, e := nativeCleanupCommand(ctx, "/usr/bin/ls", "-A1", "--color=never", "--quoting-style=escape", "--", path)
	return string(raw), e == nil && len(raw) <= 1024
}
func nativeCleanupAccountNow(name string) (nativeCleanupAccount, string, string, string) {
	a := nativeCleanupAccount{Presence: "unknown"}
	gp, gn, gg := "unknown", "", ""
	u, e := user.Lookup(name)
	var absentUser user.UnknownUserError
	if e == nil {
		a = nativeCleanupAccount{"present", u.Username, u.Name, u.Uid, u.Gid}
	} else if errors.As(e, &absentUser) {
		a = nativeCleanupAccount{Presence: "absent"}
	}
	g, e := user.LookupGroup(name)
	var absentGroup user.UnknownGroupError
	if e == nil {
		gp, gn, gg = "present", g.Name, g.Gid
	} else if errors.As(e, &absentGroup) {
		gp = "absent"
	}
	return a, gp, gn, gg
}
func nativeCleanupInspect(ctx context.Context, id string, initial nativeNamespaceFacts) (nativeCleanupSnapshot, bool) {
	var s nativeCleanupSnapshot
	if !agentmeta.CanonicalUUID(id) || !nativeExclusiveVM() {
		return s, false
	}
	s.InitialAbsent = initial.absent()
	if !s.InitialAbsent {
		return s, false
	}
	s.AncestorsSafe = true
	for _, path := range []string{"/", "/opt", "/var", "/var/lib", "/run", "/etc", "/etc/systemd", "/etc/systemd/system", "/etc/systemd/system/multi-user.target.wants"} {
		st, e := os.Lstat(path)
		if e != nil || !nativeSafeRoot(nativeFact(st)) {
			s.AncestorsSafe = false
			return s, false
		}
	}
	n := nativeFixedNamespaces(ctx, id)
	s.ServiceAbsent = n.Unit == "absent" && n.Wants == "absent" && n.Service == "absent"
	if !s.ServiceAbsent {
		return s, false
	}
	s.Account, s.GroupPresence, s.GroupName, s.GroupGID = nativeCleanupAccountNow("se-" + strings.ReplaceAll(id, "-", "")[:24])
	s.OptParent = nativeCleanupLstat("/opt/starteredge")
	s.StateParent = nativeCleanupLstat("/var/lib/starteredge")
	s.Lock = nativeCleanupLstat("/run/starteredge-" + id + ".lock")
	s.Base, s.State, s.Credential = nativeCleanupObject{Presence: "absent"}, nativeCleanupObject{Presence: "absent"}, nativeCleanupObject{Presence: "absent"}
	for _, pair := range []struct {
		path         string
		parent, leaf *nativeCleanupObject
	}{{"/opt/starteredge", &s.OptParent, &s.Base}, {"/var/lib/starteredge", &s.StateParent, &s.State}} {
		if nativeCleanupAbsent(*pair.parent) {
			continue
		}
		if !nativeCleanupRootDirectory(*pair.parent) {
			return s, false
		}
		entries, ok := nativeCleanupList(ctx, pair.path)
		if !ok || (entries != "" && entries != id+"\n") {
			return s, false
		}
		pair.parent.Entries = entries
		if entries != "" {
			*pair.leaf = nativeCleanupStat(ctx, pair.path+"/"+id)
		}
	}
	if !nativeCleanupAbsent(s.Base) {
		if !nativeCleanupRootDirectory(s.Base) {
			return s, false
		}
		entries, ok := nativeCleanupList(ctx, "/opt/starteredge/"+id)
		if !ok {
			return s, false
		}
		s.Base.Entries = entries
	}
	if !nativeCleanupAbsent(s.State) {
		uid, _ := nativeCleanupUID(s.Account.UID)
		gid, _ := nativeCleanupUID(s.Account.GID)
		if !nativeCleanupDirectory(s.State, 0, 0) && !(s.Account.Presence == "present" && nativeCleanupDirectory(s.State, uid, gid)) {
			return s, false
		}
		entries, ok := nativeCleanupList(ctx, "/var/lib/starteredge/"+id)
		if !ok || (entries != "" && entries != "credential.json\n") {
			return s, false
		}
		s.State.Entries = entries
		if entries != "" {
			s.Credential = nativeCleanupStat(ctx, "/var/lib/starteredge/"+id+"/credential.json")
		}
	}
	return s, nativeCleanupAllowed(s, id)
}
func nativeCleanupSame(a, b nativeCleanupObject) bool {
	if a.Presence != "present" || b.Presence != "present" || a.Mode != b.Mode || a.UID != b.UID || a.GID != b.GID || a.Device != b.Device || a.Inode != b.Inode {
		return false
	}
	if a.Mode&syscall.S_IFMT == syscall.S_IFDIR {
		// Child removal changes directory size/nlink, not its identity. The
		// caller must independently recheck closed empty contents before rmdir.
		return true
	}
	return a.Mode&syscall.S_IFMT == syscall.S_IFREG && a.Links == 1 && b.Links == 1 && a.Size == b.Size
}

func nativeCleanupEmpty(original, current nativeCleanupObject, entries string, read bool) bool {
	return original.Mode&syscall.S_IFMT == syscall.S_IFDIR && nativeCleanupSame(original, current) && read && entries == ""
}

// Invoked only after original versioned uninstall/slot cleanup. The function
// exposes neither a configurable path nor an injected privileged callback.
func nativeCleanupExact(ctx context.Context, id string, initial nativeNamespaceFacts) bool {
	s, ok := nativeCleanupInspect(ctx, id, initial)
	if !ok {
		return false
	}
	account := "se-" + strings.ReplaceAll(id, "-", "")[:24]
	base := "/opt/starteredge/" + id
	state := "/var/lib/starteredge/" + id
	run := func(program string, args ...string) bool {
		_, e := nativeCleanupCommand(ctx, program, args...)
		return e == nil
	}
	sameAccount := func() bool {
		a, g, n, gid := nativeCleanupAccountNow(account)
		return a == s.Account && g == s.GroupPresence && n == s.GroupName && gid == s.GroupGID
	}
	removeEmpty := func(path string, original nativeCleanupObject) bool {
		if nativeCleanupAbsent(original) {
			return true
		}
		now := nativeCleanupStat(ctx, path)
		entries, read := nativeCleanupList(ctx, path)
		return nativeCleanupEmpty(original, now, entries, read) && run("/usr/bin/rmdir", "--", path)
	}
	if !nativeCleanupAbsent(s.Credential) {
		// Recheck the parent leaf/closed set and dedicated account before unlink.
		now := nativeCleanupStat(ctx, state)
		entries, read := nativeCleanupList(ctx, state)
		if !nativeCleanupSame(s.State, now) || !read || entries != "credential.json\n" || !sameAccount() || !nativeCleanupSame(s.Credential, nativeCleanupStat(ctx, state+"/credential.json")) || !run("/usr/bin/rm", "--", state+"/credential.json") {
			return false
		}
	}
	if !removeEmpty(state, s.State) {
		return false
	}
	if s.Account.Presence == "present" {
		if !sameAccount() || !run("/usr/sbin/userdel", "--", account) {
			return false
		}
		a, g, n, gid := nativeCleanupAccountNow(account)
		if a.Presence != "absent" {
			return false
		}
		if g == "present" {
			if n != s.GroupName || gid != s.GroupGID || !run("/usr/sbin/groupdel", "--", account) {
				return false
			}
		} else if g != "absent" {
			return false
		}
	}
	if !removeEmpty(base, s.Base) {
		return false
	}
	if !nativeCleanupAbsent(s.Lock) {
		if !nativeCleanupSame(s.Lock, nativeCleanupLstat("/run/starteredge-"+id+".lock")) || !run("/usr/bin/rm", "--", "/run/starteredge-"+id+".lock") {
			return false
		}
	}
	if !removeEmpty("/var/lib/starteredge", s.StateParent) || !removeEmpty("/opt/starteredge", s.OptParent) {
		return false
	}
	return nativeFixedNamespaces(ctx, id).absent()
}
