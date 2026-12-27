//go:build linux && (amd64 || arm64)

package tunnel

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"testing"
)

const cleanupTestID = "11111111-1111-4111-8111-111111111111"

func cleanupAbsentObject() nativeCleanupObject { return nativeCleanupObject{Presence: "absent"} }
func cleanupFixture(registered bool) nativeCleanupSnapshot {
	a := cleanupAbsentObject()
	s := nativeCleanupSnapshot{InitialAbsent: true, ServiceAbsent: true, AncestorsSafe: true, Account: nativeCleanupAccount{Presence: "absent"}, GroupPresence: "absent", OptParent: a, StateParent: a, Base: a, State: a, Credential: a, Lock: a}
	if registered {
		s.Account = nativeCleanupAccount{"present", "se-111111111111411181111111", "Starter edge " + cleanupTestID, "997", "997"}
		s.GroupPresence = "present"
		s.GroupName = s.Account.Name
		s.GroupGID = "997"
		dir := nativeCleanupObject{Presence: "present", Mode: 0040755, Device: 8, Inode: 2, Links: 2}
		s.OptParent = dir
		s.OptParent.Entries = cleanupTestID + "\n"
		s.StateParent = s.OptParent
		s.Base = dir
		s.Base.Inode = 3
		s.State = dir
		s.State.Mode = 0040700
		s.State.UID = 997
		s.State.GID = 997
		s.State.Inode = 4
		s.State.Entries = "credential.json\n"
		s.Credential = nativeCleanupObject{Presence: "present", Mode: 0100600, UID: 997, GID: 997, Device: 8, Inode: 5, Links: 1, Size: 300}
		s.Lock = nativeCleanupObject{Presence: "present", Mode: 0100600, Device: 8, Inode: 6, Links: 1}
	}
	return s
}
func TestNativeCleanupMissingAccountAndPreRegistrationAreRecoverable(t *testing.T) {
	if !nativeCleanupAllowed(cleanupFixture(false), cleanupTestID) {
		t.Error("explicit absent pre-install account falsely blocks exact cleanup")
	}
	s := cleanupFixture(true)
	s.Credential = cleanupAbsentObject()
	s.State.Entries = ""
	if !nativeCleanupAllowed(s, cleanupTestID) {
		t.Error("pre-registration missing credential falsely blocks owned state/account cleanup")
	}
}

func TestNativeCleanupRejectsForeignUnknownAndChangedObjects(t *testing.T) {
	if !nativeCleanupAllowed(cleanupFixture(true), cleanupTestID) {
		t.Fatal("normal registered state rejected")
	}
	partial := cleanupFixture(false)
	partial.OptParent = nativeCleanupObject{Presence: "present", Mode: 0040700, Device: 8, Inode: 2, Links: 2, Entries: cleanupTestID + "\n"}
	partial.Base = partial.OptParent
	partial.Base.Inode = 3
	partial.Base.Entries = ""
	partial.StateParent = nativeCleanupObject{Presence: "present", Mode: 0040755, Device: 8, Inode: 4, Links: 2}
	partial.Lock = nativeCleanupObject{Presence: "present", Mode: 0100600, Device: 8, Inode: 5, Links: 1}
	if !nativeCleanupAllowed(partial, cleanupTestID) {
		t.Fatal("initially absent partial empty parents/base/lock rejected")
	}
	for _, edit := range []func(*nativeCleanupSnapshot){
		func(s *nativeCleanupSnapshot) { s.InitialAbsent = false }, func(s *nativeCleanupSnapshot) { s.ServiceAbsent = false }, func(s *nativeCleanupSnapshot) { s.AncestorsSafe = false },
		func(s *nativeCleanupSnapshot) { s.Account.Presence = "unknown" }, func(s *nativeCleanupSnapshot) { s.Account.Comment = "foreign" }, func(s *nativeCleanupSnapshot) { s.Account.Name = "foreign" }, func(s *nativeCleanupSnapshot) { s.Account.UID = "0" }, func(s *nativeCleanupSnapshot) { s.Account.GID = "0997" },
		func(s *nativeCleanupSnapshot) { s.GroupPresence = "unknown" }, func(s *nativeCleanupSnapshot) { s.GroupName = "foreign" }, func(s *nativeCleanupSnapshot) { s.GroupGID = "998" },
		func(s *nativeCleanupSnapshot) { s.OptParent.Entries += "foreign\n" }, func(s *nativeCleanupSnapshot) { s.Base.Entries = "foreign\n" }, func(s *nativeCleanupSnapshot) { s.State.Entries = "credential.json\nforeign\n" }, func(s *nativeCleanupSnapshot) { s.State.UID = 998 }, func(s *nativeCleanupSnapshot) { s.State.GID = 998 }, func(s *nativeCleanupSnapshot) { s.State.Mode = 0040755 },
		func(s *nativeCleanupSnapshot) { s.Credential.Mode = 0120777 }, func(s *nativeCleanupSnapshot) { s.Credential.Links = 2 }, func(s *nativeCleanupSnapshot) { s.Credential.UID = 998 }, func(s *nativeCleanupSnapshot) { s.Credential.Size = 4097 }, func(s *nativeCleanupSnapshot) { s.Credential.Presence = "unknown" },
		func(s *nativeCleanupSnapshot) { s.Lock.UID = 997 }, func(s *nativeCleanupSnapshot) { s.Lock.GID = 997 }, func(s *nativeCleanupSnapshot) { s.Lock.Mode = 0100644 }, func(s *nativeCleanupSnapshot) { s.Lock.Size = 1 }, func(s *nativeCleanupSnapshot) { s.StateParent.Mode = 0120777 },
	} {
		s := cleanupFixture(true)
		edit(&s)
		if nativeCleanupAllowed(s, cleanupTestID) {
			t.Fatal("foreign/unknown cleanup permitted")
		}
	}
	s := cleanupFixture(false)
	s.GroupPresence = "present"
	s.GroupName = "orphan"
	s.GroupGID = "997"
	if nativeCleanupAllowed(s, cleanupTestID) {
		t.Fatal("unprovable orphan group accepted")
	}
	original := cleanupFixture(true).Credential
	for _, edit := range []func(*nativeCleanupObject){func(o *nativeCleanupObject) { o.Inode++ }, func(o *nativeCleanupObject) { o.Device++ }, func(o *nativeCleanupObject) { o.UID++ }, func(o *nativeCleanupObject) { o.GID++ }, func(o *nativeCleanupObject) { o.Mode = 0120777 }, func(o *nativeCleanupObject) { o.Size++ }, func(o *nativeCleanupObject) { o.Links++ }, func(o *nativeCleanupObject) { o.Presence = "unknown" }} {
		changed := original
		edit(&changed)
		if nativeCleanupSame(original, changed) {
			t.Fatal("changed object accepted at delete fence")
		}
	}
}
func TestNativeCleanupStatAndClosedOutputRemainPrivateAndBounded(t *testing.T) {
	good := []byte("8180:997:997:2049:5:300:1\n")
	o := nativeCleanupParseStat(good, nil)
	if !nativeCleanupFile(o, 997, 997, 4096) {
		t.Fatal("exact GNU stat projection rejected")
	}
	for _, raw := range []string{"8180:997:997:2049:5:300:1:extra\n", "8180:0997:997:2049:5:300:1\n", "8180:997:997:2049:0:300:1\n", "8180:997:997:2049:5:-1:1\n", "8180:997:997:2049:5:300:1", "8180:4294967296:997:2049:5:300:1\n", "private arbitrary error"} {
		if nativeCleanupParseStat([]byte(raw), nil).Presence != "unknown" {
			t.Fatal("unknown stat accepted")
		}
	}
	if nativeCleanupParseStat(good, os.ErrPermission).Presence != "unknown" {
		t.Fatal("failed stat accepted")
	}
	b := &nativeCleanupBuffer{}
	if n, e := b.Write(make([]byte, 1024)); n != 1024 || e != nil {
		t.Fatal("bounded output")
	}
	if n, e := b.Write([]byte("private")); n != 0 || e == nil || len(b.b) != 1024 {
		t.Fatal("overflow accepted")
	}
	dir := t.TempDir()
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("owned mode")
	}
	p := filepath.Join(dir, "credential.json")
	if os.WriteFile(p, []byte("owned-nonsecret-marker"), 0600) != nil {
		t.Fatal("owned file")
	}
	st, e := os.Lstat(p)
	if e != nil {
		t.Fatal(e)
	}
	x := st.Sys().(*syscall.Stat_t)
	raw := []byte(fmt.Sprintf("%x:%d:%d:%d:%d:%d:%d\n", x.Mode, x.Uid, x.Gid, x.Dev, x.Ino, x.Size, x.Nlink))
	if nativeCleanupParseStat(raw, nil) != nativeCleanupFromInfo(st) {
		t.Fatal("same real metadata differs")
	}
	original := nativeCleanupFromInfo(st)
	link := filepath.Join(dir, "foreign-link")
	if os.Symlink(p, link) != nil {
		t.Fatal("owned symlink")
	}
	st, e = os.Lstat(link)
	if e != nil || nativeCleanupSame(original, nativeCleanupFromInfo(st)) {
		t.Fatal("symlink identity accepted")
	}
	before, _ := os.ReadFile(p)
	// Policy rejection and metadata parsing never remove or read credential data.
	s := cleanupFixture(true)
	s.Credential = nativeCleanupFromInfo(st)
	if nativeCleanupAllowed(s, cleanupTestID) {
		t.Fatal("foreign link allowed")
	}
	after, _ := os.ReadFile(p)
	if string(before) != string(after) {
		t.Fatal("foreign bytes modified")
	}
	if nativeCleanupParseStat(raw, errors.New("unpublishable")).Presence != "unknown" {
		t.Fatal("arbitrary error treated absent")
	}
}

func TestNativeCleanupParentIdentitySurvivesOwnedChildRemoval(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"opt-parent", "state-parent"} {
		parent := filepath.Join(root, name)
		child := filepath.Join(parent, "owned-child")
		if os.Mkdir(parent, 0700) != nil || os.Mkdir(child, 0700) != nil {
			t.Fatal("owned parent child fixture")
		}
		st, e := os.Lstat(parent)
		if e != nil {
			t.Fatal(e)
		}
		before := nativeCleanupFromInfo(st)
		if os.Remove(child) != nil {
			t.Fatal("owned child cleanup")
		}
		st, e = os.Lstat(parent)
		if e != nil {
			t.Fatal(e)
		}
		after := nativeCleanupFromInfo(st)
		if before.Links == after.Links {
			t.Fatal("fixture did not expose real directory link-count transition")
		}
		if !nativeCleanupSame(before, after) {
			t.Errorf("%s stable directory identity rejected after child cleanup: links %d to %d", name, before.Links, after.Links)
		}
	}
}

func TestNativeCleanupEmptyDirectoryFencePreservesForeignObjects(t *testing.T) {
	dir := t.TempDir()
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("owned private directory")
	}
	st, e := os.Lstat(dir)
	if e != nil {
		t.Fatal(e)
	}
	before := nativeCleanupFromInfo(st)
	foreign := filepath.Join(dir, "foreign")
	if os.WriteFile(foreign, []byte("retain"), 0600) != nil {
		t.Fatal("owned foreign marker")
	}
	st, e = os.Lstat(dir)
	if e != nil {
		t.Fatal(e)
	}
	after := nativeCleanupFromInfo(st)
	if !nativeCleanupSame(before, after) {
		t.Fatal("directory identity unexpectedly changed")
	}
	if nativeCleanupEmpty(before, after, "foreign\n", true) || nativeCleanupEmpty(before, after, "", false) {
		t.Fatal("nonempty or unknown contents accepted")
	}
	if os.Remove(dir) == nil {
		t.Fatal("rmdir accepted nonempty owned fixture")
	}
	b, e := os.ReadFile(foreign)
	if e != nil || string(b) != "retain" {
		t.Fatal("foreign bytes changed")
	}
	for _, edit := range []func(*nativeCleanupObject){func(o *nativeCleanupObject) { o.UID++ }, func(o *nativeCleanupObject) { o.GID++ }, func(o *nativeCleanupObject) { o.Inode++ }, func(o *nativeCleanupObject) { o.Device++ }, func(o *nativeCleanupObject) { o.Mode = 0120777 }, func(o *nativeCleanupObject) { o.Mode = 0040755 }, func(o *nativeCleanupObject) { o.Presence = "unknown" }} {
		changed := before
		edit(&changed)
		if nativeCleanupEmpty(before, changed, "", true) {
			t.Fatal("foreign identity accepted for directory cleanup")
		}
	}
	f := cleanupFixture(true).Credential
	double := f
	double.Links = 2
	if nativeCleanupSame(double, double) {
		t.Fatal("multi-link ordinary file accepted")
	}
	changed := f
	changed.Size++
	if nativeCleanupSame(f, changed) {
		t.Fatal("ordinary file size identity weakened")
	}
	// Follow the actual cleanup order: state and base children first, then both parents.
	for _, name := range []string{"opt", "state"} {
		parent := filepath.Join(dir, name)
		child := filepath.Join(parent, cleanupTestID)
		if os.Mkdir(parent, 0700) != nil || os.Mkdir(child, 0700) != nil {
			t.Fatal("owned cleanup sequence")
		}
		initial, e := os.Lstat(parent)
		if e != nil {
			t.Fatal(e)
		}
		if os.Remove(child) != nil {
			t.Fatal("owned child removal")
		}
		current, e := os.Lstat(parent)
		if e != nil {
			t.Fatal(e)
		}
		entries, e := os.ReadDir(parent)
		if e != nil || len(entries) != 0 {
			t.Fatal("owned parent not empty")
		}
		if !nativeCleanupEmpty(nativeCleanupFromInfo(initial), nativeCleanupFromInfo(current), "", true) {
			t.Fatal("empty stable parent blocked")
		}
		if os.Remove(parent) != nil {
			t.Fatal("exact owned empty parent cleanup")
		}
	}
}
