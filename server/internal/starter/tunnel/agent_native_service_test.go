//go:build linux && (amd64 || arm64)

package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edgeservice"
)

// This test NEVER opts a local/shared host into privileged service operations.
// The dedicated job must provide the exact reviewed release and receipt path;
// ordinary local/full Go checks skip it and cannot count that as AC22 evidence.
func TestNativeUbuntuSystemdAgentLifecycle(t *testing.T) {
	release := os.Getenv("STARTER_NATIVE_SERVICE_ARTIFACT")
	if release == "" {
		t.Skip("requires dedicated task-owned GitHub-hosted Ubuntu24.04 native service job")
	}
	if os.Getenv("GITHUB_ACTIONS") != "true" || os.Getenv("RUNNER_ENVIRONMENT") != "github-hosted" || os.Getenv("STARTER_NATIVE_SERVICE_JOB") != "starter-edge-native/v1" || os.Geteuid() == 0 {
		t.Fatal("exclusive native runner precondition not met")
	}
	receipt := os.Getenv("STARTER_NATIVE_SERVICE_REPORT")
	if !filepath.IsAbs(release) || filepath.Clean(release) != release || !filepath.IsAbs(receipt) || filepath.Clean(receipt) != receipt {
		t.Fatal("native job paths must be explicit")
	}
	if _, err := os.Lstat(receipt); !os.IsNotExist(err) {
		t.Fatal("new native receipt required")
	}

	type report struct {
		Format         string                    `json:"format"`
		Status         string                    `json:"status"`
		AllocationID   string                    `json:"allocationId"`
		ManagerID      string                    `json:"managerId"`
		SourceHash     string                    `json:"sourceHash"`
		BuildID        string                    `json:"buildId"`
		AgentID        string                    `json:"agentId"`
		Slots          []string                  `json:"slots"`
		NativeUID      int                       `json:"nativeUid"`
		MainPIDs       []int                     `json:"mainPids"`
		Stages         []string                  `json:"stages"`
		Cleanup        string                    `json:"cleanup"`
		InstallFailure *nativeInstallObservation `json:"installFailure,omitempty"`
	}

	evidence := report{Format: "starter-edge-native/v1", Status: "failed", AllocationID: os.Getenv("STARTER_NATIVE_SERVICE_ALLOCATION"), ManagerID: os.Getenv("STARTER_NATIVE_SERVICE_MANAGER"), Cleanup: "not-created"}
	// Source identity is supplied only by the already manifest-checked CI caller.
	info := agentmeta.Info{Revision: os.Getenv("STARTER_NATIVE_SERVICE_REVISION"), SourceHash: os.Getenv("STARTER_NATIVE_SERVICE_SOURCE_HASH"), BuildID: os.Getenv("STARTER_NATIVE_SERVICE_BUILD_ID"), GOOS: "linux", GOARCH: runtime.GOARCH, Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
	bundle, err := agentartifact.Load(release, info)
	if err != nil {
		t.Fatal("native release static inspection failed")
	}
	if !agentmeta.CanonicalUUID(evidence.AllocationID) || !agentmeta.CanonicalUUID(evidence.ManagerID) {
		t.Fatal("native allocation owner required")
	}
	evidence.SourceHash = info.SourceHash
	evidence.BuildID = info.BuildID
	binary := filepath.Join(release, "starteredge")
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	var actualReads atomic.Int64
	a := newAgentRuntimeBuild(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			actualReads.Add(1)
		}
		w.Write([]byte("native-approved-target"))
	}, info, false)
	id := a.agent.ID
	evidence.AgentID = id
	account := "se-" + strings.ReplaceAll(id, "-", "")[:24]
	unit := "starteredge-" + id + ".service"
	base := "/opt/starteredge/" + id
	state := "/var/lib/starteredge/" + id
	// An intent/owner receipt precedes root mutations. Only these UUID references
	// may be cleaned; no unknown root directory, UID, unit or existing slot is used.
	save := func() {
		b, _ := json.Marshal(evidence)
		if os.WriteFile(receipt, b, 0600) != nil {
			t.Error("native receipt write failed")
		}
	}
	evidence.Stages = append(evidence.Stages, "intent")
	save()
	for _, path := range []string{base, state, "/etc/systemd/system/" + unit, "/etc/systemd/system/multi-user.target.wants/" + unit, "/run/starteredge-" + id + ".lock"} {
		if _, e := os.Lstat(path); !os.IsNotExist(e) {
			t.Fatal("native UUID namespace already exists")
		}
	}
	if _, e := user.Lookup(account); e == nil {
		t.Fatal("native dedicated account already exists")
	}
	opCtx := ctx
	var slots []string
	var version int64
	var lastInstall *nativeInstallObservation
	var inputCode []byte
	invoke := func(verb string, args ...string) (edgeservice.Result, error) {
		command := exec.CommandContext(opCtx, "sudo", append([]string{"-n", "--", binary, verb, "-instance", id}, args...)...)
		if verb == "service-register" {
			command.Stdin = bytes.NewReader(inputCode)
		}
		b, commandErr := command.Output()
		result, valid, e := readNativeServiceInvocation(b, id, commandErr)
		if verb == "service-install" {
			observation := observeNativeInstall(result, valid, commandErr)
			lastInstall = &observation
		}
		if !valid {
			return result, e
		}
		if result.SlotID != "" && !containsNativeSlot(slots, result.SlotID) {
			if !agentmeta.CanonicalUUID(result.SlotID) {
				return result, edgeservice.ErrService
			}
			slots = append(slots, result.SlotID)
			evidence.Slots = append([]string(nil), slots...)
		}
		return result, e
	}
	root := func(name string, args ...string) error {
		return exec.CommandContext(opCtx, "sudo", append([]string{"-n", "--", name}, args...)...).Run()
	}
	// CI fixture only: production installer roots and guards remain unchanged.
	platformPath := filepath.Join(filepath.Dir(receipt), "native-platform.json")
	savePlatform, closePlatform, platformErr := nativePlatformRecorder(platformPath)
	if platformErr != nil {
		t.Fatal("private native platform report unavailable")
	}
	t.Cleanup(func() {
		if closePlatform() != nil {
			t.Error("native platform report close failed")
		}
	})
	platform := nativePlatformReport{Format: "starter-native-platform/v1", Status: "intent", ManagerID: evidence.ManagerID, AllocationID: evidence.AllocationID, SourceHash: info.SourceHash, BuildID: info.BuildID, AgentID: id, RestoreState: "not-run", Code: "intent", NativeCleanup: evidence.Cleanup, ExclusiveRunner: nativeExclusiveVM()}
	platformSave := func() bool {
		if savePlatform(platform) != nil {
			t.Error("native platform report write failed")
			return false
		}
		return true
	}
	if !platform.ExclusiveRunner {
		platform.Status, platform.Code, platform.PreparationCode = "failed", "exclusive_runner_required", "exclusive_runner_required"
		platformSave()
		t.Fatal("exclusive native platform required")
	}
	platform.Before = nativeFixedPlatformFacts()
	platform.NamespaceBefore = nativeFixedNamespaces(ctx, id)
	optAction, platformCode := nativeOptPreparation(true, platform.Before, platform.NamespaceBefore)
	if optAction == nativeOptReject {
		platform.Status, platform.Code, platform.PreparationCode = "failed", platformCode, platformCode
		platformSave()
		t.Fatal("native platform preparation rejected")
	}
	if !platformSave() {
		t.Fatal("native platform intent not persisted")
	}
	// Registered before native resource cleanup: LIFO restores only after it.
	t.Cleanup(func() {
		restoreCtx, stopRestore := context.WithTimeout(context.Background(), 5*time.Second)
		defer stopRestore()
		opCtx = restoreCtx
		platform.Status = "failed"
		platform.NativeCleanup = evidence.Cleanup
		if !nativeExclusiveVM() {
			platform.RestoreState, platform.RestoreCode = "blocked", "restore_exclusive_runner_required"
			nativePlatformFinish(&platform)
			platformSave()
			t.Error("native platform restore not confirmed")
			return
		}
		platform.After = nativeFixedPlatformFacts()
		platform.NamespaceAfter = nativeFixedNamespaces(restoreCtx, id)
		action, state, code := nativeOptRestoration(platform.Before, platform.After, platform.PreparationConfirmed, platform.NamespaceAfter)
		platform.RestoreState, platform.RestoreCode = state, code
		if action == nativeOptRestore {
			// Only the known original0777 value, never a captured arbitrary mode/path.
			if root("/usr/bin/chmod", "0777", "/opt") != nil {
				platform.RestoreState, platform.RestoreCode = "failed", "restore_command_unconfirmed"
			}
			platform.After = nativeFixedPlatformFacts()
			platform.NamespaceAfter = nativeFixedNamespaces(restoreCtx, id)
			if platform.RestoreCode == "" && (!nativeOriginalIdentity(platform.Before, platform.After) || !platform.NamespaceAfter.absent()) {
				platform.RestoreState, platform.RestoreCode = "failed", "restore_verification_failed"
			}
		}
		nativePlatformFinish(&platform)
		if !platformSave() || platform.Status != "passed" {
			t.Error("native platform preparation or restoration not confirmed")
		}
	})
	if optAction == nativeOptPrepare {
		platform.ChangeIntent = true
		platform.Code = "change-intent"
		if !platformSave() {
			t.Fatal("native platform change intent not persisted")
		}
		if root("/usr/bin/chmod", "0755", "/opt") != nil {
			platform.PreparationCode = "mode_change_unconfirmed"
			platformSave()
			t.Fatal("native platform mode change unconfirmed")
		}
	}
	platform.Prepared = nativeFixedPlatformFacts()
	platform.NamespacePrepared = nativeFixedNamespaces(ctx, id)
	if !nativePreparedIdentity(platform.Before, platform.Prepared) || !platform.NamespacePrepared.absent() {
		platform.PreparationCode = "prepared_state_unconfirmed"
		platformSave()
		t.Fatal("native platform prepared identity not confirmed")
	}
	platform.PreparationConfirmed = true
	platform.Changed = optAction == nativeOptPrepare
	platform.Code, platform.PreparationCode = "prepared", "prepared"
	if !platformSave() {
		t.Fatal("native platform prepared proof not persisted")
	}
	// Cleanup never runs arbitrary paths or RemoveAll. A failure is reported as
	// failure and retained; ephemeral-runner destruction is not a fake clean pass.
	t.Cleanup(func() {
		cleanupCtx, stopCleanup := context.WithTimeout(context.Background(), 20*time.Second)
		defer stopCleanup()
		opCtx = cleanupCtx
		evidence.Cleanup = "failed"
		stopped := true
		if version > 0 {
			_, e := invoke("service-uninstall", "-version", strconv.FormatInt(version, 10))
			stopped = e == nil
		}
		if stopped {
			stoppedState := nativeFixedNamespaces(cleanupCtx, id)
			stopped = stoppedState.Unit == "absent" && stoppedState.Wants == "absent" && stoppedState.Service == "absent"
		}
		if stopped {
			for _, slot := range slots {
				if _, e := invoke("service-clean-preparation", "-slot", slot); e != nil {
					stopped = false
				}
			}
		}
		if stopped {
			stopped = nativeCleanupExact(cleanupCtx, id, platform.NamespaceBefore)
		}

		if stopped {
			evidence.Cleanup = "success"
		} else {
			evidence.Status = "failed"
			t.Error("native exact cleanup incomplete")
		}
		save()
	})
	config := a.cfg
	nativeLoopbackTrust(t, id)
	config.CredentialFile = state + "/credential.json"
	config.Rules[0].CIDR = "192.0.2.0/24"
	prepared := filepath.Join(t.TempDir(), "prepared.json")
	writeConfig := func() {
		b, _ := json.Marshal(config)
		if os.WriteFile(prepared, b, 0600) != nil {
			t.Fatal("native configuration preparation failed")
		}
	}
	writeConfig()
	installed, e := invoke("service-install", "-version", "0", "-config", prepared, "-binary-sha256", bundle.Descriptor().SHA256, "-approve-local-acl")
	if installed.Version > 0 {
		version = installed.Version
	}
	if e != nil || installed.Code != "prepared_not_started" || installed.Running || version != 1 {
		evidence.InstallFailure = lastInstall
		t.Fatal("native installation not prepared")
	}
	evidence.Stages = append(evidence.Stages, "verified_binary_prepared_inactive")
	save()
	material, e := a.f.s.RotateAgent(a.f.alice, "alpha", id, a.agent.Version)
	if e != nil {
		t.Fatal("native material issuance failed")
	}
	inputCode = registrationCode(t, material)
	if r, e := invoke("service-register", "-control-origin", a.cfg.ControlURL, "-code-stdin"); e != nil || r.Code != "registered_credential_stored" || r.Generation != material.Generation || r.Registration != "stored" {
		t.Fatal("native low UID registration failed")
	}
	clear(inputCode)
	running, e := invoke("service-start", "-version", "1")
	if e != nil || !running.Running || running.MainPID < 1 {
		t.Fatal("native service did not run")
	}
	processUID, e := os.ReadFile("/proc/" + strconv.Itoa(running.MainPID) + "/status")
	u, lookupErr := user.Lookup(account)
	if e != nil || lookupErr != nil || !strings.Contains(string(processUID), "Uid:\t"+u.Uid+"\t"+u.Uid+"\t"+u.Uid+"\t"+u.Uid) || !strings.Contains(string(processUID), "Gid:\t"+u.Gid+"\t"+u.Gid+"\t"+u.Gid+"\t"+u.Gid) || !strings.Contains(string(processUID), "NoNewPrivs:\t1") || !strings.Contains(string(processUID), "CapEff:\t0000000000000000") {
		t.Fatal("native process not dedicated low privilege")
	}
	getStatus := func() (AgentStatus, error) {
		agent, e := a.f.s.GetAgent(a.f.alice, "alpha", id)
		if e != nil {
			return AgentStatus{}, e
		}
		return a.m.agentStatus(a.f.alice, agent)
	}
	evidence.NativeUID, _ = strconv.Atoi(u.Uid)

	ready := func(admitted bool) {
		runtimeEventually(t, time.Now().Add(10*time.Second), func() bool {
			s, e := getStatus()
			return e == nil && s.Online && (!admitted || s.State == "admitted")
		})
	}
	ready(false)
	status, e := getStatus()
	if e != nil {
		t.Fatal("native status unavailable")
	}
	failed, e := a.m.verifyAgent(a.f.alice, "alpha", id, VerifyInput{status.AgentVersion, status.ApprovalVersion})
	// The remote local dial is asynchronous: its rejection surfaces during HTTP
	// Write or Read, without a confirmed remote TCP-dial classification.
	remoteHTTPFailure := failed.Stage == "target_http" && (failed.Code == "target_unreachable" || failed.Code == "target_http_unavailable")
	if e != nil || failed.State != "pending" || !remoteHTTPFailure || actualReads.Load() != 0 {
		t.Fatal("real native ACL denial not observed")
	}
	diagnostic := exec.CommandContext(ctx, "sudo", "-n", "--", binary, "diagnose", "-config", filepath.Join(base, installed.SlotID, "edge.json"), "-target", a.app.TargetURL)
	observed, e := diagnostic.Output()
	var local edge.Diagnosis
	if e == nil || len(observed) > 8192 || httpinput.Decode(observed, &local) != nil || local.Stage != "acl" || local.Reachable {
		t.Fatal("native finite local ACL diagnosis missing")
	}
	evidence.Stages = append(evidence.Stages, "actual_low_uid_wss_pending", "acl_denial_then_local_diagnosis")
	save()
	if _, e = invoke("service-stop", "-version", "1"); e != nil {
		t.Fatal("native stop failed")
	}
	config.Rules[0].CIDR = "127.0.0.1/32"
	writeConfig()
	fixed, e := invoke("service-install", "-version", "1", "-config", prepared, "-binary-sha256", bundle.Descriptor().SHA256, "-approve-local-acl")
	if fixed.Version > 1 {
		version = fixed.Version
	}
	if e != nil || fixed.Version != 2 {
		evidence.InstallFailure = lastInstall
		t.Fatal("native explicit local configuration correction failed")
	}
	fixedRunning, e := invoke("service-start", "-version", "2")
	if e != nil || !fixedRunning.Running || fixedRunning.MainPID < 1 {
		t.Fatal("native corrected service start failed")
	}
	evidence.MainPIDs = append(evidence.MainPIDs, fixedRunning.MainPID)
	ready(false)
	status, e = getStatus()
	if e != nil {
		t.Fatal("native corrected status unavailable")
	}
	verified, e := a.m.verifyAgent(a.f.alice, "alpha", id, VerifyInput{status.AgentVersion, status.ApprovalVersion})
	if e != nil || verified.State != "admitted" {
		t.Fatal("native fixed configuration not admitted")
	}
	a.agent, e = a.f.s.GetAgent(a.f.alice, "alpha", id)
	if e != nil {
		t.Fatal("native registered agent unavailable")
	}
	generation := a.agent.Generation
	assertBusiness := func() {
		cookie := a.gatewayCookie(t)
		request, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+a.app.PublicHost+"/", nil)
		request.AddCookie(cookie)
		response, e := a.client.Do(request)
		if e != nil {
			t.Fatal("native gateway request failed")
		}
		bytes, e := io.ReadAll(io.LimitReader(response.Body, 4096))
		response.Body.Close()
		if e != nil || response.StatusCode != 200 || string(bytes) != "native-approved-target" {
			t.Fatal("native actual gateway access failed")
		}
	}
	assertBusiness()
	before, _ := a.m.devices.snapshot(id)
	restarted, e := invoke("service-restart", "-version", "2")
	if e != nil || !restarted.Running || restarted.MainPID == fixedRunning.MainPID {
		t.Fatal("native service restart did not change process")
	}
	evidence.MainPIDs = append(evidence.MainPIDs, restarted.MainPID)
	ready(true)
	after, ok := a.m.devices.snapshot(id)
	current, e := a.f.s.GetAgent(a.f.alice, "alpha", id)
	if !ok || e != nil || before.Binding.Nonce == after.Binding.Nonce || current.Generation != generation || current.Version != a.agent.Version {
		t.Fatal("native restart reused nonce or consumed credentials")
	}
	assertBusiness()
	evidence.Stages = append(evidence.Stages, "explicit_config_fix_preserved_registration", "verified_actual_gateway_access", "systemd_restart_fresh_nonce_same_credential_automatic_recovery")
	evidence.Status = "passed"
	save()
}

func containsNativeSlot(slots []string, slot string) bool {
	for _, v := range slots {
		if v == slot {
			return true
		}
	}
	return false
}

// The native releases (including the restricted systemd process) use the OS
// roots. Add only the public, per-test loopback certificate on the exclusive
// disposable runner, without rebuilding a bundle or changing the product.
func nativeLoopbackTrust(t *testing.T, id string) {
	t.Helper()
	if !nativeExclusiveVM() || !agentmeta.CanonicalUUID(id) {
		t.Fatal("exclusive TLS fixture required")
	}
	_, pem, _ := controlCertificate(t)
	path := "/etc/ssl/certs/starteredge-" + id + ".pem"
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Fatal("TLS fixture namespace occupied")
	}
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()
	cmd := exec.CommandContext(ctx, "/usr/bin/sudo", "-n", "--", "/usr/bin/dd", "of="+path, "conv=excl", "status=none")
	cmd.Stdin = bytes.NewReader(pem)
	if cmd.Run() != nil {
		t.Fatal("exclusive TLS fixture preparation failed")
	}
	before, err := os.Lstat(path)
	owned := func() bool {
		now, e := os.Lstat(path)
		if e != nil || err != nil || !os.SameFile(before, now) || !now.Mode().IsRegular() || now.Mode().Perm()&0022 != 0 || now.Sys().(*syscall.Stat_t).Uid != 0 || now.Sys().(*syscall.Stat_t).Nlink != 1 {
			return false
		}
		data, e := os.ReadFile(path)
		return e == nil && bytes.Equal(data, pem)
	}
	t.Cleanup(func() {
		ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		if !nativeExclusiveVM() || !owned() || exec.CommandContext(ctx, "/usr/bin/sudo", "-n", "--", "/usr/bin/rm", "--", path).Run() != nil {
			t.Error("exclusive TLS fixture cleanup failed")
			return
		}
		if _, e := os.Lstat(path); !os.IsNotExist(e) {
			t.Error("TLS fixture removal unconfirmed")
		}
	})
	if !owned() || before.Mode().Perm() != 0644 {
		t.Fatal("exclusive TLS fixture identity failed")
	}
}
