//go:build linux && (amd64 || arm64)

package edgeservice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"math"
	"os"
	"strconv"
	"strings"
	"syscall"
)

type systemdFacts struct {
	PID               int
	Active, Sub, Exec string
	ReloadPending     bool
}
type boundedServiceOutput struct{ bytes.Buffer }

func (b *boundedServiceOutput) Write(p []byte) (int, error) {
	if len(p) > 8192-b.Len() {
		return 0, io.ErrShortBuffer
	}
	return b.Buffer.Write(p)
}
func readSystemd(ctx context.Context, id string) (systemdFacts, error) {
	cmd := localCommand(ctx, "/usr/bin/systemctl", "show", "--no-pager", "--property=LoadState,ActiveState,SubState,MainPID,User,Group,ExecStart,FragmentPath,NeedDaemonReload,DropInPaths", "--", unitName(id))
	var b boundedServiceOutput
	cmd.Stdout = &b
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return systemdFacts{}, journalFailed("systemd_read_failed", err)
	}
	facts, err := parseSystemdFacts(b.Bytes(), id)
	if err != nil {
		return systemdFacts{}, journalFailed("systemd_show_rejected", err)
	}
	return facts, nil
}
func parseSystemdFacts(raw []byte, id string) (systemdFacts, error) {
	var s systemdFacts
	if len(raw) == 0 || len(raw) > 8192 {
		return s, ErrService
	}
	m := map[string]string{}
	allowed := map[string]bool{"LoadState": true, "ActiveState": true, "SubState": true, "MainPID": true, "User": true, "Group": true, "ExecStart": true, "FragmentPath": true, "NeedDaemonReload": true, "DropInPaths": true}
	for _, line := range strings.Split(strings.TrimSuffix(string(raw), "\n"), "\n") {
		key, value, ok := strings.Cut(line, "=")
		if !ok || !allowed[key] {
			return s, ErrService
		}
		if _, dup := m[key]; dup {
			return s, ErrService
		}
		m[key] = value
	}
	if len(m) != len(allowed) || m["LoadState"] != "loaded" || m["FragmentPath"] != unitFile(id) || m["User"] != userName(id) || m["Group"] != userName(id) || m["DropInPaths"] != "" {
		return s, ErrService
	}
	pid, err := strconv.Atoi(m["MainPID"])
	if err != nil || pid < 0 || int64(pid) > math.MaxInt32 {
		return s, ErrService
	}
	if m["NeedDaemonReload"] != "yes" && m["NeedDaemonReload"] != "no" {
		return s, ErrService
	}
	s = systemdFacts{PID: pid, Active: m["ActiveState"], Sub: m["SubState"], Exec: m["ExecStart"], ReloadPending: m["NeedDaemonReload"] == "yes"}
	if !s.inactive() && !(s.Active == "active" && s.Sub == "running" && s.PID > 0) {
		return systemdFacts{}, ErrService
	}
	return s, nil
}
func (s systemdFacts) inactive() bool {
	return s.PID == 0 && (s.Active == "inactive" && s.Sub == "dead" || s.Active == "failed" && s.Sub == "failed")
}
func (s systemdFacts) execMatches(id, slot string, v2 bool) bool {
	binary := slotDir(id, slot) + "/starteredge"
	config := slotDir(id, slot) + "/edge.json"
	if v2 {
		config = securityDir(id) + "/edge.json"
	}
	// Ubuntu systemd's single ExecCommand projection. The volatile timestamps/
	// last-exit fields are bounded observations, never execution arguments.
	if !strings.HasPrefix(s.Exec, "{ ") || !strings.HasSuffix(s.Exec, " }") {
		return false
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimPrefix(s.Exec, "{ "), " }"), " ; ")
	allowed := map[string]bool{"path": true, "argv[]": true, "ignore_errors": true, "start_time": true, "stop_time": true, "pid": true, "code": true, "status": true}
	values := map[string]string{}
	for _, p := range parts {
		k, v, ok := strings.Cut(p, "=")
		if !ok || !allowed[k] || strings.ContainsAny(v, "{}\r\n") {
			return false
		}
		if _, dup := values[k]; dup {
			return false
		}
		values[k] = v
	}
	return len(values) == len(allowed) && values["path"] == binary && values["argv[]"] == binary+" run -config "+config && values["ignore_errors"] == "no"
}
func procBirthBytes(raw []byte, pid int) (string, error) {
	if len(raw) < 1 || len(raw) > 4096 {
		return "", ErrService
	}
	n := strings.LastIndex(string(raw), ") ")
	if n < 0 {
		return "", ErrService
	}
	left := strings.IndexByte(string(raw), '(')
	if left < 1 {
		return "", ErrService
	}
	p, err := strconv.Atoi(strings.TrimSpace(string(raw[:left])))
	if err != nil || p != pid {
		return "", ErrService
	}
	fields := strings.Fields(string(raw[n+2:]))
	if len(fields) < 20 || len(fields) > 64 {
		return "", ErrService
	}
	start, err := strconv.ParseUint(fields[19], 10, 64)
	if err != nil || start == 0 {
		return "", ErrService
	}
	b, _ := json.Marshal(struct {
		PID   int
		Start uint64
	}{pid, start})
	return sum(b), nil
}
func processBirth(pid int) (string, error) {
	if pid < 1 || int64(pid) > math.MaxInt32 {
		return "", ErrService
	}
	f, err := os.OpenFile("/proc/"+strconv.Itoa(pid)+"/stat", os.O_RDONLY|syscall.O_NOFOLLOW, 0)
	if err != nil {
		return "", err
	}
	defer f.Close()
	raw, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return "", err
	}
	return procBirthBytes(raw, pid)
}
func processGone(pid int, birth string) bool {
	if pid == 0 {
		return birth == ""
	}
	current, err := processBirth(pid)
	return errors.Is(err, os.ErrNotExist) || err == nil && current != birth
}
func inspectRunning(s systemdFacts, id, slot string, uid, gid uint32) (string, error) {
	if s.PID < 1 || s.inactive() {
		return "", ErrService
	}
	proc := "/proc/" + strconv.Itoa(s.PID)
	link, err := os.Readlink(proc + "/exe")
	if err != nil {
		return "", journalFailed("process_exe_link_unconfirmed", err)
	}
	if link != slotDir(id, slot)+"/starteredge" {
		return "", journalFailed("process_exe_changed", nil)
	}
	dir, err := os.Stat(proc)
	if err != nil {
		return "", ErrService
	}
	identity, ok := journalIdentity(dir)
	if !ok || identity.uid != uid || identity.gid != gid {
		return "", journalFailed("process_owner_changed", nil)
	}
	exe, err := os.Stat(proc + "/exe")
	if err != nil {
		return "", ErrService
	}
	file, err := os.Lstat(slotDir(id, slot) + "/starteredge")
	if err != nil || !file.Mode().IsRegular() || !os.SameFile(exe, file) {
		return "", ErrService
	}
	return processBirth(s.PID)
}
