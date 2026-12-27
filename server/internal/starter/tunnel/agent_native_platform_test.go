//go:build linux && (amd64 || arm64)

package tunnel

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
)

// Test-only facts for two fixed paths. This is not a product installer option.
type nativePathFact struct {
	Available     bool   `json:"available"`
	Directory     bool   `json:"directory"`
	NonSymlink    bool   `json:"nonSymlink"`
	RootOwner     bool   `json:"rootOwner"`
	UID           uint32 `json:"uid"`
	GID           uint32 `json:"gid"`
	NoSpecialBits bool   `json:"noSpecialBits"`
	Mode          string `json:"mode"`
	Device        string `json:"device"`
	Inode         string `json:"inode"`
}
type nativePlatformSnapshot struct {
	Root nativePathFact `json:"root"`
	Opt  nativePathFact `json:"opt"`
}
type nativeNamespaceFacts struct {
	OptParent   string `json:"optParent"`
	StateParent string `json:"stateParent"`
	Base        string `json:"base"`
	State       string `json:"state"`
	Unit        string `json:"unit"`
	Wants       string `json:"wants"`
	Lock        string `json:"lock"`
	Account     string `json:"account"`
	Group       string `json:"group"`
	Service     string `json:"service"`
}
type nativePlatformReport struct {
	Format               string                 `json:"format"`
	Status               string                 `json:"status"`
	ManagerID            string                 `json:"managerId"`
	AllocationID         string                 `json:"allocationId"`
	SourceHash           string                 `json:"sourceHash"`
	BuildID              string                 `json:"buildId"`
	AgentID              string                 `json:"agentId"`
	ExclusiveRunner      bool                   `json:"exclusiveRunner"`
	Before               nativePlatformSnapshot `json:"before"`
	Prepared             nativePlatformSnapshot `json:"prepared"`
	After                nativePlatformSnapshot `json:"after"`
	NamespaceBefore      nativeNamespaceFacts   `json:"namespaceBefore"`
	NamespacePrepared    nativeNamespaceFacts   `json:"namespacePrepared"`
	NamespaceAfter       nativeNamespaceFacts   `json:"namespaceAfter"`
	ChangeIntent         bool                   `json:"changeIntent"`
	Changed              bool                   `json:"changed"`
	PreparationConfirmed bool                   `json:"preparationConfirmed"`
	RestoreState         string                 `json:"restoreState"`
	Code                 string                 `json:"code"`
	PreparationCode      string                 `json:"preparationCode"`
	RestoreCode          string                 `json:"restoreCode"`
	NativeCleanup        string                 `json:"nativeCleanup"`
}

type nativeOptAction uint8

const (
	nativeOptReject nativeOptAction = iota
	nativeOptNoop
	nativeOptPrepare
	nativeOptRestore
)

func nativeTrustedDirectory(f nativePathFact) bool {
	return f.Available && f.Directory && f.NonSymlink && f.RootOwner && f.UID == 0 && f.NoSpecialBits && f.Device != "" && f.Inode != "" && f.Inode != "0"
}
func nativeSafeRoot(f nativePathFact) bool {
	mode, e := strconv.ParseUint(f.Mode, 8, 16)
	return nativeTrustedDirectory(f) && len(f.Mode) == 4 && e == nil && mode <= 0777 && mode&0022 == 0
}
func nativeSameObject(a, b nativePathFact) bool {
	return nativeTrustedDirectory(a) && nativeTrustedDirectory(b) && a.Device == b.Device && a.Inode == b.Inode && a.UID == b.UID && a.GID == b.GID
}
func (n nativeNamespaceFacts) absent() bool {
	return n == (nativeNamespaceFacts{"absent", "absent", "absent", "absent", "absent", "absent", "absent", "absent", "absent", "absent"})
}
func nativeOptPreparation(exclusive bool, before nativePlatformSnapshot, namespace nativeNamespaceFacts) (nativeOptAction, string) {
	if !exclusive {
		return nativeOptReject, "exclusive_runner_required"
	}
	if !nativeSafeRoot(before.Root) {
		return nativeOptReject, "root_trust_rejected"
	}
	if !nativeTrustedDirectory(before.Opt) {
		return nativeOptReject, "opt_trust_rejected"
	}
	if !namespace.absent() {
		return nativeOptReject, "starter_namespace_not_absent"
	}
	switch before.Opt.Mode {
	case "0755":
		return nativeOptNoop, ""
	case "0777":
		return nativeOptPrepare, ""
	default:
		return nativeOptReject, "opt_mode_unsupported"
	}
}
func nativePreparedIdentity(before, current nativePlatformSnapshot) bool {
	return nativeSafeRoot(current.Root) && nativeSameObject(before.Root, current.Root) && before.Root.Mode == current.Root.Mode && nativeSameObject(before.Opt, current.Opt) && current.Opt.Mode == "0755"
}
func nativeOptRestoration(before, current nativePlatformSnapshot, prepared bool, namespace nativeNamespaceFacts) (nativeOptAction, string, string) {
	if _, code := nativeOptPreparation(true, before, nativeNamespaceFacts{"absent", "absent", "absent", "absent", "absent", "absent", "absent", "absent", "absent", "absent"}); code != "" {
		return nativeOptReject, "blocked", "restore_initial_facts_rejected"
	}
	if !nativeSafeRoot(current.Root) || !nativeSameObject(before.Root, current.Root) || before.Root.Mode != current.Root.Mode || !nativeSameObject(before.Opt, current.Opt) {
		return nativeOptReject, "blocked", "restore_identity_changed"
	}
	if !namespace.absent() {
		return nativeOptReject, "blocked", "restore_namespace_not_absent"
	}
	if before.Opt.Mode == "0755" && current.Opt.Mode == "0755" {
		return nativeOptNoop, "not-needed", ""
	}
	if before.Opt.Mode == "0777" && current.Opt.Mode == "0755" {
		return nativeOptRestore, "restored", ""
	}
	if before.Opt.Mode == "0777" && current.Opt.Mode == "0777" && !prepared {
		return nativeOptNoop, "not-changed", ""
	}
	return nativeOptReject, "blocked", "restore_mode_unexpected"
}

func nativeOriginalIdentity(before, current nativePlatformSnapshot) bool {
	return nativeSafeRoot(current.Root) && nativeSameObject(before.Root, current.Root) && before.Root.Mode == current.Root.Mode && nativeSameObject(before.Opt, current.Opt) && before.Opt.Mode == current.Opt.Mode
}
func nativePlatformFinish(r *nativePlatformReport) {
	r.Status = "failed"
	if r.PreparationCode != "prepared" {
		r.Code = r.PreparationCode
		return
	}
	if r.RestoreCode != "" {
		r.Code = r.RestoreCode
		return
	}
	if r.NativeCleanup != "success" {
		r.Code = "native_cleanup_unconfirmed"
		return
	}
	wantState := "not-needed"
	if r.Before.Opt.Mode == "0777" {
		wantState = "restored"
	}
	change := r.Before.Opt.Mode == "0777"
	action, code := nativeOptPreparation(r.ExclusiveRunner, r.Before, r.NamespaceBefore)
	if action == nativeOptReject || code != "" || !r.PreparationConfirmed || r.ChangeIntent != change || r.Changed != change || !r.NamespacePrepared.absent() || !r.NamespaceAfter.absent() || !nativePreparedIdentity(r.Before, r.Prepared) || !nativeOriginalIdentity(r.Before, r.After) || r.RestoreState != wantState {
		r.Code = "platform_proof_incomplete"
		return
	}
	r.Status, r.Code = "passed", "complete"
}

func nativeFact(st os.FileInfo) nativePathFact {
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return nativePathFact{}
	}
	return nativePathFact{Available: true, Directory: st.IsDir(), NonSymlink: st.Mode()&os.ModeSymlink == 0, RootOwner: sys.Uid == 0, UID: sys.Uid, GID: sys.Gid, NoSpecialBits: st.Mode()&(os.ModeSetuid|os.ModeSetgid|os.ModeSticky) == 0, Mode: fmt.Sprintf("%04o", st.Mode().Perm()), Device: strconv.FormatUint(uint64(sys.Dev), 10), Inode: strconv.FormatUint(sys.Ino, 10)}
}
func nativeFixedPlatformFacts() nativePlatformSnapshot {
	var out nativePlatformSnapshot
	if st, e := os.Lstat("/"); e == nil {
		out.Root = nativeFact(st)
	}
	if st, e := os.Lstat("/opt"); e == nil {
		out.Opt = nativeFact(st)
	}
	return out
}
func nativeAbsence(err error) string {
	if err == nil {
		return "present"
	}
	if os.IsNotExist(err) {
		return "absent"
	}
	return "unknown"
}
func nativeUnitAbsence(raw []byte, err error) string {
	if err != nil || len(raw) > 1024 {
		return "unknown"
	}
	fields := map[string]string{}
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || fields[key] != "" || value == "" {
			return "unknown"
		}
		switch key {
		case "LoadState", "ActiveState", "SubState", "MainPID":
		default:
			return "unknown"
		}
		fields[key] = value
	}
	if len(fields) == 4 && fields["LoadState"] == "not-found" && fields["ActiveState"] == "inactive" && fields["SubState"] == "dead" && fields["MainPID"] == "0" {
		return "absent"
	}
	return "unknown"
}
func nativeFixedNamespaces(ctx context.Context, id string) nativeNamespaceFacts {
	if !agentmeta.CanonicalUUID(id) {
		return nativeNamespaceFacts{}
	}
	stat := func(path string) string { _, err := os.Lstat(path); return nativeAbsence(err) }
	unit, account := "starteredge-"+id+".service", "se-"+strings.ReplaceAll(id, "-", "")[:24]
	out := nativeNamespaceFacts{OptParent: stat("/opt/starteredge"), StateParent: stat("/var/lib/starteredge"), Base: stat("/opt/starteredge/" + id), State: stat("/var/lib/starteredge/" + id), Unit: stat("/etc/systemd/system/" + unit), Wants: stat("/etc/systemd/system/multi-user.target.wants/" + unit), Lock: stat("/run/starteredge-" + id + ".lock"), Account: "unknown", Group: "unknown"}
	var unknownUser user.UnknownUserError
	if _, err := user.Lookup(account); err == nil {
		out.Account = "present"
	} else if errors.As(err, &unknownUser) {
		out.Account = "absent"
	}
	var unknownGroup user.UnknownGroupError
	if _, err := user.LookupGroup(account); err == nil {
		out.Group = "present"
	} else if errors.As(err, &unknownGroup) {
		out.Group = "absent"
	}
	cmd := exec.CommandContext(ctx, "/usr/bin/systemctl", "show", "--property=LoadState,ActiveState,SubState,MainPID", "--", unit)
	cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
	raw, err := cmd.Output()
	out.Service = nativeUnitAbsence(raw, err)
	return out
}
func nativeExclusiveVM() bool {
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("STARTER_NATIVE_SERVICE_JOB") != "starter-edge-native/v1" || os.Geteuid() == 0 || runtime.GOOS != "linux" || (runtime.GOARCH != "amd64" && runtime.GOARCH != "arm64") || os.Getenv("RUNNER_ARCH") != map[string]string{"amd64": "X64", "arm64": "ARM64"}[runtime.GOARCH] {
		return false
	}
	pid, e := os.ReadFile("/proc/1/comm")
	if e != nil || strings.TrimSpace(string(pid)) != "systemd" {
		return false
	}
	b, e := os.ReadFile("/etc/os-release")
	if e != nil {
		return false
	}
	values := map[string]string{}
	for _, line := range strings.Split(string(b), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if ok {
			values[key] = strings.Trim(value, "\"")
		}
	}
	return values["ID"] == "ubuntu" && values["VERSION_ID"] == "24.04"
}

// One exclusively created, private report fd; never a general Root operation.
func nativePlatformRecorder(path string) (func(nativePlatformReport) error, func() error, error) {
	if filepath.Base(path) != "native-platform.json" {
		return nil, nil, errors.New("invalid native platform report")
	}
	parent, e := os.Lstat(filepath.Dir(path))
	if e != nil || !parent.IsDir() || parent.Mode()&os.ModeSymlink != 0 || parent.Mode().Perm() != 0700 || parent.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		return nil, nil, errors.New("invalid native platform report directory")
	}
	f, e := os.OpenFile(path, os.O_RDWR|os.O_CREATE|os.O_EXCL|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return nil, nil, errors.New("native platform report unavailable")
	}
	initial, e := f.Stat()
	if e != nil {
		f.Close()
		return nil, nil, errors.New("native platform report stat unavailable")
	}
	save := func(report nativePlatformReport) error {
		b, err := json.Marshal(report)
		current, statErr := os.Lstat(path)
		if err != nil || len(b) > 8192 || statErr != nil || !os.SameFile(initial, current) || !current.Mode().IsRegular() || current.Mode().Perm() != 0600 || current.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
			return errors.New("native platform report changed")
		}
		if f.Truncate(0) != nil {
			return errors.New("native platform report write failed")
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return errors.New("native platform report write failed")
		}
		payload := append(b, '\n')
		n, err := f.Write(payload)
		if err != nil || n != len(payload) || f.Sync() != nil {
			return errors.New("native platform report write failed")
		}
		return nil
	}
	return save, f.Close, nil
}
