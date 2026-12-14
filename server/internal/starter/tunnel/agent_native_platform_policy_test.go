//go:build linux && amd64

package tunnel

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func platformAbsent() nativeNamespaceFacts {
	return nativeNamespaceFacts{"absent", "absent", "absent", "absent", "absent", "absent", "absent", "absent", "absent", "absent"}
}
func platformSnapshot(mode string) nativePlatformSnapshot {
	root := nativePathFact{true, true, true, true, true, "0755", "8", "2"}
	opt := root
	opt.Mode = mode
	opt.Inode = "3"
	return nativePlatformSnapshot{root, opt}
}
func platformComplete(mode string) nativePlatformReport {
	before := platformSnapshot(mode)
	prepared := before
	prepared.Opt.Mode = "0755"
	state := "not-needed"
	changed := mode == "0777"
	if changed {
		state = "restored"
	}
	return nativePlatformReport{Before: before, Prepared: prepared, After: before, NamespaceBefore: platformAbsent(), NamespacePrepared: platformAbsent(), NamespaceAfter: platformAbsent(), ExclusiveRunner: true, ChangeIntent: changed, Changed: changed, PreparationConfirmed: true, PreparationCode: "prepared", RestoreState: state, NativeCleanup: "success"}
}
func TestNativePlatformPreparationAndRestoration(t *testing.T) {
	for _, mode := range []string{"0755", "0777"} {
		b := platformSnapshot(mode)
		a, c := nativeOptPreparation(true, b, platformAbsent())
		if c != "" || a == nativeOptReject {
			t.Fatal("known mode rejected")
		}
		p := b
		p.Opt.Mode = "0755"
		a, s, c := nativeOptRestoration(b, p, true, platformAbsent())
		if c != "" || (mode == "0755" && (a != nativeOptNoop || s != "not-needed")) || (mode == "0777" && (a != nativeOptRestore || s != "restored")) {
			t.Fatal("restore decision")
		}
		r := platformComplete(mode)
		nativePlatformFinish(&r)
		if r.Status != "passed" {
			t.Fatal("complete proof rejected")
		}
		r.NativeCleanup = "failed"
		nativePlatformFinish(&r)
		if r.Status != "failed" || r.Code != "native_cleanup_unconfirmed" {
			t.Fatal("restore overrode native failure")
		}
	}
	for _, edit := range []func(*nativePlatformSnapshot){func(b *nativePlatformSnapshot) { b.Root.Mode = "0777" }, func(b *nativePlatformSnapshot) { b.Opt.Mode = "0775" }, func(b *nativePlatformSnapshot) { b.Opt.RootOwner = false }, func(b *nativePlatformSnapshot) { b.Opt.NonSymlink = false }, func(b *nativePlatformSnapshot) { b.Opt.NoSpecialBits = false }, func(b *nativePlatformSnapshot) { b.Opt.Available = false }} {
		b := platformSnapshot("0777")
		edit(&b)
		if a, _ := nativeOptPreparation(true, b, platformAbsent()); a != nativeOptReject {
			t.Fatal("unsafe preparation accepted")
		}
	}
	if a, _ := nativeOptPreparation(false, platformSnapshot("0755"), platformAbsent()); a != nativeOptReject {
		t.Fatal("shared host accepted")
	}
	for _, mode := range []string{"0755", "0777"} {
		b := platformSnapshot(mode)
		for _, edit := range []func(*nativePlatformSnapshot){func(s *nativePlatformSnapshot) { s.Opt.Inode = "99" }, func(s *nativePlatformSnapshot) { s.Root.Device = "9" }, func(s *nativePlatformSnapshot) { s.Root.Mode = "0700" }, func(s *nativePlatformSnapshot) { s.Opt.RootOwner = false }, func(s *nativePlatformSnapshot) { s.Opt.Mode = "0775" }} {
			current := b
			current.Opt.Mode = "0755"
			edit(&current)
			if a, _, _ := nativeOptRestoration(b, current, true, platformAbsent()); a != nativeOptReject {
				t.Fatal("changed identity accepted")
			}
		}
		for _, unknown := range []string{"unknown", "present"} {
			for i := 0; i < 10; i++ {
				n := platformAbsent()
				fields := []*string{&n.OptParent, &n.StateParent, &n.Base, &n.State, &n.Unit, &n.Wants, &n.Lock, &n.Account, &n.Group, &n.Service}
				*fields[i] = unknown
				if a, _ := nativeOptPreparation(true, b, n); a != nativeOptReject {
					t.Fatal("namespace accepted")
				}
				current := b
				current.Opt.Mode = "0755"
				if a, _, _ := nativeOptRestoration(b, current, true, n); a != nativeOptReject {
					t.Fatal("namespace restore accepted")
				}
			}
		}
	}
	b := platformSnapshot("0777")
	if a, s, c := nativeOptRestoration(b, b, false, platformAbsent()); a != nativeOptNoop || s != "not-changed" || c != "" {
		t.Fatal("unchanged failed preparation")
	}
	for _, edit := range []func(*nativePlatformReport){func(r *nativePlatformReport) { r.PreparationConfirmed = false }, func(r *nativePlatformReport) { r.ChangeIntent = false }, func(r *nativePlatformReport) { r.Changed = false }, func(r *nativePlatformReport) { r.RestoreState = "blocked" }, func(r *nativePlatformReport) { r.PreparationCode = "mode_change_unconfirmed" }, func(r *nativePlatformReport) { r.RestoreCode = "restore_command_unconfirmed" }, func(r *nativePlatformReport) { r.NamespaceAfter.Lock = "unknown" }} {
		r := platformComplete("0777")
		edit(&r)
		nativePlatformFinish(&r)
		if r.Status == "passed" {
			t.Fatal("incomplete report passed")
		}
	}
}
func TestNativePlatformAbsenceAndOwnedMetadata(t *testing.T) {
	if nativeAbsence(os.ErrNotExist) != "absent" || nativeAbsence(os.ErrPermission) != "unknown" || nativeAbsence(errors.New("not found")) != "unknown" || nativeAbsence(nil) != "present" {
		t.Fatal("absence predicate")
	}
	good := []byte("LoadState=not-found\nActiveState=inactive\nSubState=dead\nMainPID=0\n")
	if nativeUnitAbsence(good, nil) != "absent" {
		t.Fatal("exact unit absence rejected")
	}
	for _, raw := range []string{string(good) + "MainPID=0\n", strings.Replace(string(good), "inactive", "active", 1), strings.Replace(string(good), "MainPID=0\n", "", 1), string(good) + "Secret=raw\n", strings.Repeat("x", 1025)} {
		if nativeUnitAbsence([]byte(raw), nil) != "unknown" {
			t.Fatal("unknown unit accepted")
		}
	}
	if nativeUnitAbsence(good, os.ErrPermission) != "unknown" {
		t.Fatal("failed query accepted")
	}
	dir := t.TempDir()
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("owned fixture mode")
	}
	st, e := os.Lstat(dir)
	if e != nil {
		t.Fatal(e)
	}
	f := nativeFact(st)
	if !f.Directory || !f.NonSymlink || f.Mode != "0700" || f.Device == "" || f.Inode == "" {
		t.Fatal("metadata projection")
	}
	link := filepath.Join(dir, "link")
	if os.Symlink(dir, link) != nil {
		t.Fatal("owned link")
	}
	st, e = os.Lstat(link)
	if e != nil || nativeFact(st).NonSymlink {
		t.Fatal("symlink projected trusted")
	}
}
func TestNativePlatformRecorderRejectsForeignOrChangedReport(t *testing.T) {
	dir := t.TempDir()
	if os.Chmod(dir, 0700) != nil {
		t.Fatal("private fixture")
	}
	path := filepath.Join(dir, "native-platform.json")
	save, closeFile, e := nativePlatformRecorder(path)
	if e != nil {
		t.Fatal(e)
	}
	defer closeFile()
	if e = save(platformComplete("0755")); e != nil {
		t.Fatal(e)
	}
	if _, _, e = nativePlatformRecorder(path); e == nil {
		t.Fatal("overwrote existing report")
	}
	b, e := os.ReadFile(path)
	if e != nil || strings.Contains(string(b), dir) {
		t.Fatal("report leaked path")
	}
	if e = os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	if save(platformComplete("0755")) == nil {
		t.Fatal("mode change accepted")
	}
	os.Chmod(path, 0600)
	tooLarge := platformComplete("0755")
	tooLarge.Code = strings.Repeat("x", 8193)
	if save(tooLarge) == nil {
		t.Fatal("unbounded report accepted")
	}
	old := path + ".old"
	if os.Rename(path, old) != nil {
		t.Fatal("move owned report")
	}
	if os.WriteFile(path, []byte("foreign"), 0600) != nil {
		t.Fatal("create foreign replacement")
	}
	if save(platformComplete("0755")) == nil {
		t.Fatal("replacement accepted")
	}
	after, _ := os.ReadFile(path)
	if string(after) != "foreign" {
		t.Fatal("foreign modified")
	}
	os.Remove(path)
	if os.Symlink(old, path) != nil {
		t.Fatal("owned symlink")
	}
	if _, _, e = nativePlatformRecorder(path); e == nil {
		t.Fatal("symlink accepted")
	}
	if closeFile() != nil {
		t.Fatal("close report")
	}
	if save(platformComplete("0755")) == nil {
		t.Fatal("closed report accepted")
	}
}
