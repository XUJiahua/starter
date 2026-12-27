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
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edgeservice"
	"github.com/google/uuid"
)

type nativeUpgradeReport struct {
	Format              string                   `json:"format"`
	Status              string                   `json:"status"`
	ManagerID           string                   `json:"managerId"`
	AllocationID        string                   `json:"allocationId"`
	SourceHash          string                   `json:"sourceHash"`
	BuildID             string                   `json:"buildId"`
	PreviousBuildID     string                   `json:"previousBuildId"`
	PreviousBinarySHA   string                   `json:"previousBinarySHA256"`
	CurrentBinarySHA    string                   `json:"currentBinarySHA256"`
	AgentID             string                   `json:"agentId"`
	Slots               []string                 `json:"slots"`
	MainPIDs            []int                    `json:"mainPids"`
	NonceHashes         []string                 `json:"nonceHashes"`
	NativeUID           uint32                   `json:"nativeUid"`
	SlotCounts          []int                    `json:"slotCounts"`
	SecurityPreserved   bool                     `json:"securityPreserved"`
	CredentialPreserved bool                     `json:"credentialPreserved"`
	CatalogRevision     int64                    `json:"catalogRevision"`
	CatalogDigest       string                   `json:"catalogDigest"`
	Stages              []string                 `json:"stages"`
	NamespaceBefore     nativeUpgradeNamespace   `json:"namespaceBefore"`
	NamespacePrepared   nativeUpgradeNamespace   `json:"namespacePrepared"`
	NamespaceAfter      nativeUpgradeNamespace   `json:"namespaceAfter"`
	Cleanup             string                   `json:"cleanup"`
	Maintenance         *nativeMaintenanceReport `json:"maintenance"`

	FailureRecovery *nativeFailureRecoveryReport `json:"failureRecovery"`
}

func TestNativeUbuntuSystemdBinaryUpgradeRollback(t *testing.T) {
	releaseA := os.Getenv("STARTER_NATIVE_UPGRADE_ARTIFACT_A")
	if releaseA == "" {
		t.Skip("requires dedicated reviewed native dual release job")
	}
	if !nativeExclusiveVM() {
		t.Fatal("exclusive native upgrade precondition unavailable")
	}
	releaseB := os.Getenv("STARTER_NATIVE_SERVICE_ARTIFACT")
	receipt := os.Getenv("STARTER_NATIVE_SERVICE_REPORT")
	for _, p := range []string{releaseA, releaseB, receipt} {
		if !filepath.IsAbs(p) || filepath.Clean(p) != p {
			t.Fatal("explicit native upgrade paths required")
		}
	}
	infoB := agentmeta.Info{Revision: os.Getenv("STARTER_NATIVE_SERVICE_REVISION"), SourceHash: os.Getenv("STARTER_NATIVE_SERVICE_SOURCE_HASH"), BuildID: os.Getenv("STARTER_NATIVE_SERVICE_BUILD_ID"), GOOS: "linux", GOARCH: runtime.GOARCH, Protocol: agentmeta.Protocol, Capability: agentmeta.Capability}
	infoA := infoB
	infoA.BuildID = os.Getenv("STARTER_NATIVE_UPGRADE_BUILD_A")
	// LoadCatalog performs exactly the original full Load per bundle and owns
	// the two immutable snapshots; do not keep another pair of binary copies.
	catalog, e := agentartifact.LoadCatalog(agentartifact.CatalogInput{Format: "starter-edge-catalog-input/v1", Current: agentartifact.Reference{Directory: releaseB, Info: infoB, SHA256: os.Getenv("STARTER_NATIVE_UPGRADE_SHA_B")}, Previous: &agentartifact.Reference{Directory: releaseA, Info: infoA, SHA256: os.Getenv("STARTER_NATIVE_UPGRADE_SHA_A")}})
	if e != nil {
		t.Fatal("complete trusted dual catalogue required")
	}
	descriptors := catalog.Descriptors()
	if len(descriptors) != 2 {
		t.Fatal("two complete builds required")
	}
	bDesc, aDesc := descriptors[0], descriptors[1]
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()
	opCtx := ctx
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			w.WriteHeader(405)
			return
		}
		w.Write([]byte("native-upgrade-approved-target"))
	}, infoB, false, catalog)
	id := a.agent.ID
	evidence := nativeUpgradeReport{Format: "starter-edge-native-upgrade/v1", Status: "failed", ManagerID: os.Getenv("STARTER_NATIVE_SERVICE_MANAGER"), AllocationID: os.Getenv("STARTER_NATIVE_SERVICE_ALLOCATION"), SourceHash: infoB.SourceHash, BuildID: infoB.BuildID, PreviousBuildID: infoA.BuildID, PreviousBinarySHA: aDesc.SHA256, CurrentBinarySHA: bDesc.SHA256, AgentID: id, CatalogRevision: a.m.service.catalog.revision, CatalogDigest: catalog.Digest(), Cleanup: "not-created", NamespacePrepared: nativeUpgradeNamespace{"unknown", "unknown", "unknown", "unknown", "unknown", "unknown"}}
	if !agentmeta.CanonicalUUID(evidence.ManagerID) || !agentmeta.CanonicalUUID(evidence.AllocationID) {
		t.Fatal("native allocation owner unavailable")
	}
	// Exclusive receipt is opened once, and every subsequent write retains inode.
	parent, err := os.Lstat(filepath.Dir(receipt))
	if err != nil || !parent.IsDir() || parent.Mode().Perm() != 0700 || parent.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) {
		t.Fatal("private native report directory required")
	}
	fd, err := os.OpenFile(receipt, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if err != nil {
		t.Fatal("new native upgrade receipt required")
	}
	initial, err := fd.Stat()
	if err != nil || initial.Sys().(*syscall.Stat_t).Nlink != 1 {
		fd.Close()
		t.Fatal("native upgrade receipt identity unavailable")
	}
	save := func() {
		raw, err := json.Marshal(evidence)
		now, se := os.Lstat(receipt)
		if err != nil || se != nil || !os.SameFile(initial, now) || now.Mode() != 0600 || now.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) || now.Sys().(*syscall.Stat_t).Nlink != 1 || len(raw) > 8192 || fd.Truncate(0) != nil {
			t.Error("native upgrade receipt unavailable")
			return
		}
		if _, err = fd.Seek(0, io.SeekStart); err != nil {
			t.Error("native upgrade receipt seek failed")
			return
		}
		if n, err := fd.Write(raw); err != nil || n != len(raw) || fd.Sync() != nil {
			t.Error("native upgrade receipt write failed")
		}
	}
	t.Cleanup(func() {
		save()
		if fd.Close() != nil {
			t.Error("native upgrade receipt close failed")
		}
	})
	evidence.NamespaceBefore = nativeUpgradeNamespaces(id)
	if evidence.NamespaceBefore != nativeUpgradeAbsent() {
		t.Fatal("native upgrade security namespace not absent")
	}
	evidence.Stages = append(evidence.Stages, "intent")
	save()
	var version, journalVersion int64
	var operation string
	known := map[string]nativeUpgradeExpectedSlot{}
	binaryA, binaryB := filepath.Join(releaseA, "starteredge"), filepath.Join(releaseB, "starteredge")
	var inputCode []byte
	invoke := func(binary, verb string, args ...string) (edgeservice.Result, error) {
		cmd := exec.CommandContext(opCtx, "/usr/bin/sudo", append([]string{"-n", "--", binary, verb, "-instance", id}, args...)...)
		cmd.Env = []string{"PATH=/usr/sbin:/usr/bin:/sbin:/bin", "LC_ALL=C"}
		var raw []byte
		var commandErr error
		if verb == "service-register" && !slices.Contains(args, "-code-stdin") {
			// The first install uses the operator's sudo command and a real
			// controlling terminal. Maintenance below covers the private pipe.
			line := append(inputCode, '\n')
			defer clear(line)
			raw, commandErr = testutil.RunRegistrationTerminal(t, cmd, id, a.cfg.ControlURL, line)
		} else {
			if verb == "service-register" {
				cmd.Stdin = bytes.NewReader(inputCode)
			}
			raw, commandErr = cmd.Output()
		}
		r, valid, err := readNativeServiceInvocation(raw, id, commandErr)
		if !valid {
			return edgeservice.Result{}, edgeservice.ErrService
		}
		return r, err
	}
	stage := func(s string) { evidence.Stages = append(evidence.Stages, s); save() }
	// Platform policy, mode identity and final restore oracle are exactly the
	// existing native helpers. Extra /etc absence is a separate mandatory AND.
	platformPath := filepath.Join(filepath.Dir(receipt), "native-platform.json")
	savePlatform, closePlatform, e := nativePlatformRecorder(platformPath)
	if e != nil {
		t.Fatal("native platform receipt unavailable")
	}
	t.Cleanup(func() {
		if closePlatform() != nil {
			t.Error("native platform close failed")
		}
	})
	platform := nativePlatformReport{Format: "starter-native-platform/v1", Status: "intent", ManagerID: evidence.ManagerID, AllocationID: evidence.AllocationID, SourceHash: infoB.SourceHash, BuildID: infoB.BuildID, AgentID: id, ExclusiveRunner: nativeExclusiveVM(), RestoreState: "not-run", Code: "intent", NativeCleanup: evidence.Cleanup}
	platformSave := func() {
		if savePlatform(platform) != nil {
			t.Error("native platform report write failed")
		}
	}
	platform.Before = nativeFixedPlatformFacts()
	platform.NamespaceBefore = nativeFixedNamespaces(ctx, id)
	action, code := nativeOptPreparation(platform.ExclusiveRunner, platform.Before, platform.NamespaceBefore)
	if action == nativeOptReject {
		platform.Status, platform.Code, platform.PreparationCode = "failed", code, code
		platformSave()
		t.Fatal("native platform preparation rejected")
	}
	platformSave()
	t.Cleanup(func() {
		restoreCtx, stop := context.WithTimeout(context.Background(), 5*time.Second)
		defer stop()
		opCtx = restoreCtx
		platform.Status = "failed"
		platform.NativeCleanup = evidence.Cleanup
		platform.After = nativeFixedPlatformFacts()
		platform.NamespaceAfter = nativeFixedNamespaces(restoreCtx, id)
		if !nativeExclusiveVM() || nativeUpgradeNamespaces(id) != nativeUpgradeAbsent() {
			platform.RestoreState, platform.RestoreCode = "blocked", "upgrade_namespace_restore_blocked"
		} else {
			restore, state, code := nativeOptRestoration(platform.Before, platform.After, platform.PreparationConfirmed, platform.NamespaceAfter)
			platform.RestoreState, platform.RestoreCode = state, code
			if restore == nativeOptRestore {
				if _, err := nativeCleanupCommand(restoreCtx, "/usr/bin/chmod", "0777", "/opt"); err != nil {
					platform.RestoreState, platform.RestoreCode = "failed", "restore_command_unconfirmed"
				}
				platform.After = nativeFixedPlatformFacts()
				platform.NamespaceAfter = nativeFixedNamespaces(restoreCtx, id)
				if platform.RestoreCode == "" && (!nativeOriginalIdentity(platform.Before, platform.After) || !platform.NamespaceAfter.absent() || nativeUpgradeNamespaces(id) != nativeUpgradeAbsent()) {
					platform.RestoreState, platform.RestoreCode = "failed", "restore_verification_failed"
				}
			}
		}
		nativePlatformFinish(&platform)
		platformSave()
		if platform.Status != "passed" {
			t.Error("native platform restoration not confirmed")
		}
	})
	if action == nativeOptPrepare {
		platform.ChangeIntent = true
		platformSave()
		if _, err := nativeCleanupCommand(ctx, "/usr/bin/chmod", "0755", "/opt"); err != nil {
			t.Fatal("native platform prepare unconfirmed")
		}
	}
	platform.Prepared = nativeFixedPlatformFacts()
	platform.NamespacePrepared = nativeFixedNamespaces(ctx, id)
	if !nativePreparedIdentity(platform.Before, platform.Prepared) || !platform.NamespacePrepared.absent() || nativeUpgradeNamespaces(id) != nativeUpgradeAbsent() {
		t.Fatal("native prepared identity rejected")
	}
	platform.Changed = action == nativeOptPrepare
	platform.PreparationConfirmed = true
	platform.Code, platform.PreparationCode = "prepared", "prepared"
	platformSave()
	t.Cleanup(func() {
		cleanupCtx, stop := context.WithTimeout(context.Background(), 20*time.Second)
		defer stop()
		opCtx = cleanupCtx
		evidence.Cleanup = "failed"
		// Known staged/cancelling/legacy-cleaning states may use only their explicit
		// local abort/remaining-proof recovery. Unknown/mixed state is retained.
		if version > 0 && nativeUpgradeNamespaces(id) != nativeUpgradeAbsent() {
			r, err := invoke(binaryB, "service-upgrade-status")
			if err == nil && (r.NextAction == "explicit_switch_or_cancel_stage" || r.NextAction == "explicit_resume_or_abort_switch" || r.NextAction == "explicit_stage_resume_or_cancel") {
				r, err = invoke(binaryB, "service-cancel-stage", "-version", strconv.FormatInt(r.Version, 10), "-journal-version", strconv.FormatInt(r.JournalVersion, 10), "-operation", r.OperationID)
			}
			if err == nil && (r.NextAction == "explicit_finish_candidate_cleanup" || r.NextAction == "explicit_finish_legacy_cleanup" || r.NextAction == "explicit_begin_previous_cleanup" || r.NextAction == "explicit_finish_previous_cleanup" || r.NextAction == "explicit_confirm_previous_detached" || r.NextAction == "explicit_detach_previous") {
				r, err = invoke(binaryB, "service-upgrade-recover", "-version", strconv.FormatInt(r.Version, 10), "-journal-version", strconv.FormatInt(r.JournalVersion, 10), "-operation", r.OperationID)
			}
			// A completed record publication may need metadata confirmation first;
			// only then may the separately durable cleanup phase be requested.
			// Two fixed requests, not a retry loop or replay of service actions.
			if err == nil && (r.NextAction == "explicit_begin_previous_cleanup" || r.NextAction == "explicit_finish_previous_cleanup") {
				r, err = invoke(binaryB, "service-upgrade-recover", "-version", strconv.FormatInt(r.Version, 10), "-journal-version", strconv.FormatInt(r.JournalVersion, 10), "-operation", r.OperationID)
			}
			if err == nil {
				version, journalVersion, operation = r.Version, r.JournalVersion, r.OperationID
			}
		}
		var tree nativeUpgradeTree
		v2 := nativeUpgradeNamespaces(id) != nativeUpgradeAbsent()
		owned := !v2
		if v2 {
			var ok bool
			tree, _, ok = nativeUpgradeCapture(cleanupCtx, id, version, journalVersion, operation, known)
			owned = ok
			if !owned {
				stage("cleanup_layout_unconfirmed")
			}
		}
		if owned && version > 0 {
			_, err := invoke(binaryB, "service-uninstall", "-version", strconv.FormatInt(version, 10))
			owned = err == nil
			if !owned {
				stage("cleanup_uninstall_unconfirmed")
			}
		}
		if owned && v2 {
			owned = nativeUpgradeCleanupTree(cleanupCtx, id, tree)
			if !owned {
				stage("cleanup_tree_unconfirmed")
			}
		}
		if owned && !v2 {
			for slot, s := range known {
				if s.Legacy {
					_, err := invoke(binaryA, "service-clean-preparation", "-slot", slot)
					if err != nil {
						owned = false
					}
				}
			}
		}
		if owned {
			owned = nativeCleanupExact(cleanupCtx, id, platform.NamespaceBefore)
		}
		evidence.NamespaceAfter = nativeUpgradeNamespaces(id)
		if owned && evidence.NamespaceAfter == nativeUpgradeAbsent() {
			evidence.Cleanup = "success"
		} else {
			evidence.Status = "failed"
			t.Error("native upgrade exact cleanup not confirmed")
		}
		save()
	})
	cfg := a.cfg
	nativeLoopbackTrust(t, id)
	cfg.CredentialFile = "/var/lib/starteredge/" + id + "/credential.json"
	prepared := filepath.Join(t.TempDir(), "edge.json")
	raw, _ := json.Marshal(cfg)
	if os.WriteFile(prepared, raw, 0600) != nil {
		t.Fatal("native local preparation failed")
	}
	r, e := invoke(binaryA, "service-install", "-version", "0", "-config", prepared, "-binary-sha256", aDesc.SHA256, "-approve-local-acl")
	if r.Version > 0 {
		version = r.Version
	}
	if agentmeta.CanonicalUUID(r.SlotID) {
		known[r.SlotID] = nativeUpgradeExpectedSlot{Descriptor: aDesc, Legacy: true}
	}
	if e != nil || version != 1 || r.Code != "prepared_not_started" {
		t.Fatal("native v1A install failed")
	}
	legacySlot := r.SlotID
	evidence.Slots = append(evidence.Slots, legacySlot)
	material, e := a.f.s.RotateAgent(a.f.alice, "alpha", id, a.agent.Version)
	if e != nil {
		t.Fatal("native material unavailable")
	}
	inputCode = registrationCode(t, material)
	if r, e := invoke(binaryA, "service-register", "-control-origin", a.cfg.ControlURL); e != nil || r.Code != "registered_credential_stored" || r.Generation != material.Generation || r.Registration != "stored" {
		t.Fatal("native low UID registration failed")
	}
	clear(inputCode)
	credentialPath := "/var/lib/starteredge/" + id + "/credential.json"
	credentialHash, ok := nativeUpgradeHash(ctx, credentialPath)
	if !ok {
		t.Fatal("native credential identity unavailable")
	}
	a.agent, e = a.f.s.GetAgent(a.f.alice, "alpha", id)
	if e != nil {
		t.Fatal("native generation unavailable")
	}
	generation := a.agent.Generation
	captureConnection := func(r edgeservice.Result, build agentmeta.Info) {
		if !r.Running || r.MainPID < 1 {
			t.Fatal("native process not running")
		}
		runtimeEventually(t, time.Now().Add(10*time.Second), func() bool {
			c, ok := a.m.devices.snapshot(id)
			return ok && c.Binding.Hello.Info == build && a.m.broker.HasSession(c.Binding.brokerKey()) && !containsNativeSlot(evidence.NonceHashes, nativeUpgradeFileDigest([]byte(c.Binding.Nonce)))
		})
		c, ok := a.m.devices.snapshot(id)
		if !ok {
			t.Fatal("native WSS binding unavailable")
		}
		evidence.MainPIDs = append(evidence.MainPIDs, r.MainPID)
		evidence.NonceHashes = append(evidence.NonceHashes, nativeUpgradeFileDigest([]byte(c.Binding.Nonce)))
		account, err := user.Lookup("se-" + strings.ReplaceAll(id, "-", "")[:24])
		uid, valid := nativeCleanupUID(accountUID(account))
		if err != nil || !valid {
			t.Fatal("native service account missing")
		}
		evidence.NativeUID = uid
		proc, err := os.ReadFile("/proc/" + strconv.Itoa(r.MainPID) + "/status")
		if err != nil || !strings.Contains(string(proc), "Uid:\t"+account.Uid+"\t"+account.Uid+"\t"+account.Uid+"\t"+account.Uid) || !strings.Contains(string(proc), "Gid:\t"+account.Gid+"\t"+account.Gid+"\t"+account.Gid+"\t"+account.Gid) || !strings.Contains(string(proc), "NoNewPrivs:\t1") || !strings.Contains(string(proc), "CapEff:\t0000000000000000") {
			t.Fatal("native process privileges changed")
		}
	}
	countSlots := func() {
		names, ok := nativeCleanupList(ctx, "/opt/starteredge/"+id)
		if !ok {
			t.Fatal("native slot inventory unavailable")
		}
		slots := strings.Fields(names)
		if len(slots) > 2 {
			t.Fatal("native slot bound exceeded")
		}
		evidence.SlotCounts = append(evidence.SlotCounts, len(slots))
	}
	r, e = invoke(binaryA, "service-start", "-version", "1")
	if e != nil {
		t.Fatal("native v1A start failed")
	}
	captureConnection(r, infoA)
	firstStarted := time.Now()
	initialStatus, statusErr := a.m.agentStatus(a.f.alice, a.agent)
	if statusErr != nil || !initialStatus.Online || initialStatus.State != "pending" {
		t.Fatal("running v1A incorrectly implies control admission")
	}
	countSlots()
	if _, e = invoke(binaryA, "service-stop", "-version", "1"); e != nil {
		t.Fatal("native v1A stop failed")
	}
	stage("v1_a_running_then_stopped")
	adoptOp := uuid.NewString()
	r, e = invoke(binaryB, "service-adopt-layout", "-version", "1", "-operation", adoptOp, "-binary-sha256", aDesc.SHA256, "-approve-local-acl")
	// Preserve explicit candidate IDs even on a partial operation. Unknown partial
	// content is retained; no UUID inferred by scanning a system directory.
	for _, slot := range r.PreparedSlots {
		if agentmeta.CanonicalUUID(slot) {
			known[slot] = nativeUpgradeExpectedSlot{Descriptor: aDesc, Operation: adoptOp}
		}
	}
	if r.Version > 0 {
		version = r.Version
	}
	journalVersion, operation = r.JournalVersion, r.OperationID
	if e != nil || version != 2 || r.Running || !agentmeta.CanonicalUUID(r.SlotID) {
		t.Fatal("native samebinary adoption failed")
	}
	a2 := r.SlotID
	known[a2] = nativeUpgradeExpectedSlot{Descriptor: aDesc, Operation: adoptOp}
	evidence.Slots = append(evidence.Slots, a2)
	countSlots()
	stage("same_binary_a2_adopted")
	configHash, ok := nativeUpgradeHash(ctx, "/etc/starteredge/"+id+"/edge.json")
	if !ok {
		t.Fatal("native stable config hash missing")
	}
	// Original semantic digest excludes only paths. Adoption cannot restore a
	// different ACL, control URL or credential reference by changing paths.
	_, d, valid := nativeUpgradeCapture(ctx, id, version, journalVersion, operation, known)
	semantic, e := edge.SecurityDigest(cfg)
	if !valid || e != nil || d.SecurityDigest != semantic {
		t.Fatal("native adoption changed safety set")
	}
	evidence.NamespacePrepared = nativeUpgradeNamespace{"verified-owned", "verified-owned", "verified-owned", "verified-owned", "verified-owned", "verified-owned"}
	save()
	readAccess := func() {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, "https://"+a.app.PublicHost+"/", nil)
		req.AddCookie(a.gatewayCookie(t))
		response, err := a.client.Do(req)
		if err != nil {
			t.Fatal("native actual transport unavailable")
		}
		body, err := io.ReadAll(io.LimitReader(response.Body, 4096))
		response.Body.Close()
		if err != nil || response.StatusCode != 200 || string(body) != "native-upgrade-approved-target" {
			t.Fatal("native actual access failed")
		}
	}
	verifyAccess := func() {
		agent, err := a.f.s.GetAgent(a.f.alice, "alpha", id)
		if err != nil || agent.Generation != generation {
			t.Fatal("native credential generation changed")
		}
		status, err := a.m.agentStatus(a.f.alice, agent)
		if err != nil || !status.Online || status.State != "pending" {
			t.Fatal("new actual build connection inherited another admission proof")
		}
		verified, err := a.m.verifyAgent(a.f.alice, "alpha", id, VerifyInput{status.AgentVersion, status.ApprovalVersion})
		if err != nil || verified.State != "admitted" {
			t.Fatal("native current build not admitted")
		}
		readAccess()
	}
	r, e = invoke(binaryB, "service-start", "-version", "2")
	if e != nil {
		t.Fatal("native fresh A2 start failed")
	}
	captureConnection(r, infoA)
	verifyAccess()
	stage("fresh_a2_started")
	bundleDir := t.TempDir()
	for _, name := range []string{"starteredge", "starteredge-artifact.json"} {
		bytes, err := os.ReadFile(filepath.Join(releaseB, name))
		if err != nil {
			t.Fatal("native bundle projection unavailable")
		}
		mode := os.FileMode(0600)
		if name == "starteredge" {
			mode = 0700
		}
		if os.WriteFile(filepath.Join(bundleDir, name), bytes, mode) != nil {
			t.Fatal("native bundle projection failed")
		}
	}
	trust := []string{"-catalog-revision", strconv.FormatInt(evidence.CatalogRevision, 10), "-catalog-digest", catalog.Digest()}
	preserved := func() bool {
		currentConfig, okc := nativeUpgradeHash(ctx, "/etc/starteredge/"+id+"/edge.json")
		currentCredential, okk := nativeUpgradeHash(ctx, credentialPath)
		return okc && okk && currentConfig == configHash && currentCredential == credentialHash
	}

	// A complete copy of the real B bundle with one corrupt binary byte is a
	// negative input, never another valid Build. Check the original full loader,
	// then the actual stage command reaches that same loader after fresh trust.
	badDir := t.TempDir()
	for _, name := range []string{"starteredge", "starteredge-artifact.json"} {
		content, err := os.ReadFile(filepath.Join(bundleDir, name))
		if err != nil {
			t.Fatal("native bad bundle input unavailable")
		}
		mode := os.FileMode(0600)
		if name == "starteredge" {
			if len(content) == 0 {
				t.Fatal("native candidate empty")
			}
			content[len(content)-1] ^= 1
			mode = 0700
		}
		if os.WriteFile(filepath.Join(badDir, name), content, mode) != nil {
			t.Fatal("native bad bundle copy failed")
		}
	}
	if _, err := agentartifact.Load(badDir, infoB); err == nil {
		t.Fatal("corrupt complete bundle was accepted")
	}
	badArgs := append([]string{"-version", "2", "-journal-version", strconv.FormatInt(journalVersion, 10), "-operation", uuid.NewString(), "-bundle-dir", badDir, "-build-id", infoB.BuildID, "-binary-sha256", bDesc.SHA256}, trust...)
	bad, badErr := invoke(binaryB, "service-stage", badArgs...)
	if badErr == nil || bad.Stage != "stage_bundle" || bad.Version != 2 || bad.JournalVersion != journalVersion || len(bad.PreparedSlots) != 0 {
		t.Fatal("bad bundle did not fail at full loader before staging")
	}
	unchanged, statusErr := invoke(binaryB, "service-upgrade-status")
	conn, online := a.m.devices.snapshot(id)
	names, listed := nativeCleanupList(ctx, "/opt/starteredge/"+id)
	if statusErr != nil || !unchanged.Running || unchanged.MainPID != evidence.MainPIDs[1] || unchanged.Version != 2 || unchanged.JournalVersion != journalVersion || unchanged.SlotID != a2 || !online || nativeUpgradeFileDigest([]byte(conn.Binding.Nonce)) != evidence.NonceHashes[1] || !a.m.broker.HasSession(conn.Binding.brokerKey()) || !listed || strings.TrimSpace(names) != a2 || !preserved() {
		t.Fatal("bad bundle changed current service")
	}
	readAccess()
	evidence.FailureRecovery = &nativeFailureRecoveryReport{Format: "starter-edge-native-failure-recovery/v1", Mode: "controlled-stopped-candidate", BadBundleStage: bad.Stage, BadBundleRejected: true, BadBundleCurrentPID: unchanged.MainPID, BadBundleCurrentNonce: evidence.NonceHashes[1], BadBundleCurrentUnchanged: true}
	save()
	stageOp := uuid.NewString()
	args := append([]string{"-version", "2", "-journal-version", strconv.FormatInt(journalVersion, 10), "-operation", stageOp, "-bundle-dir", bundleDir, "-build-id", infoB.BuildID, "-binary-sha256", bDesc.SHA256}, trust...)
	r, e = invoke(binaryB, "service-stage", args...)
	for _, slot := range r.PreparedSlots {
		if agentmeta.CanonicalUUID(slot) && slot != a2 {
			known[slot] = nativeUpgradeExpectedSlot{Descriptor: bDesc, Operation: stageOp}
		}
	}
	journalVersion, operation = r.JournalVersion, r.OperationID
	if e != nil || len(r.PreparedSlots) != 1 {
		t.Fatal("native B stage failed")
	}
	bSlot := r.PreparedSlots[0]
	known[bSlot] = nativeUpgradeExpectedSlot{Descriptor: bDesc, Operation: stageOp}
	evidence.Slots = append(evidence.Slots, bSlot)
	countSlots()
	stillA, err := invoke(binaryB, "service-upgrade-status")
	connectionA, onlineA := a.m.devices.snapshot(id)
	if err != nil || !stillA.Running || stillA.MainPID != evidence.MainPIDs[1] || !onlineA || nativeUpgradeFileDigest([]byte(connectionA.Binding.Nonce)) != evidence.NonceHashes[1] {
		t.Fatal("staging interrupted the running A2 connection")
	}
	stage("b_staged")
	args = append([]string{"-version", "2", "-journal-version", strconv.FormatInt(journalVersion, 10), "-operation", stageOp}, trust...)
	r, e = invoke(binaryB, "service-switch", args...)
	if r.Version > 0 {
		version = r.Version
	}
	journalVersion, operation = r.JournalVersion, r.OperationID
	if e != nil || version != 3 || r.SlotID != bSlot {
		t.Fatal("native B switch failed")
	}

	captureConnection(r, infoB)
	if !preserved() {
		t.Fatal("native B switch changed security or credential")
	}
	verifyAccess()
	stage("b_switched_verified_access")
	// Explicit controlled unavailability, not a naturally occurring crash.
	// The production CLI already supports known inactive rollback; no executor
	// changes, fake process state or recovery of old security material.
	candidateConnection, connected := a.m.devices.snapshot(id)
	if !connected || candidateConnection.Binding.Hello.Info != infoB || nativeUpgradeFileDigest([]byte(candidateConnection.Binding.Nonce)) != evidence.NonceHashes[2] || !a.m.broker.HasSession(candidateConnection.Binding.brokerKey()) {
		t.Fatal("candidate connection changed before explicit stop")
	}
	stopped, stopErr := invoke(binaryB, "service-stop", "-version", "3")
	if stopErr != nil || stopped.Running || stopped.MainPID != 0 || stopped.Version != 3 || stopped.JournalVersion != journalVersion || stopped.SlotID != bSlot {
		t.Fatal("candidate explicit stop unconfirmed")
	}
	runtimeEventually(t, time.Now().Add(10*time.Second), func() bool {
		state, err := a.m.agentStatus(a.f.alice, a.agent)
		return err == nil && !state.Online && state.State != "admitted"
	})
	if !preserved() {
		t.Fatal("stopping candidate changed safety set")
	}
	evidence.FailureRecovery.StoppedBuildID = infoB.BuildID
	evidence.FailureRecovery.StoppedPID = evidence.MainPIDs[2]
	evidence.FailureRecovery.StoppedNonce = evidence.NonceHashes[2]
	evidence.FailureRecovery.CandidateInactive = true
	save()
	rollbackOp := uuid.NewString()
	args = append([]string{"-version", "3", "-journal-version", strconv.FormatInt(journalVersion, 10), "-operation", rollbackOp}, trust...)
	r, e = invoke(binaryB, "service-rollback", args...)
	if r.Version > 0 {
		version = r.Version
	}
	journalVersion, operation = r.JournalVersion, r.OperationID
	if e != nil || version != 4 || r.SlotID != a2 {
		t.Fatal("native A2 rollback failed")
	}
	captureConnection(r, infoA)
	verifyAccess()
	countSlots()
	currentConfig, okc := nativeUpgradeHash(ctx, "/etc/starteredge/"+id+"/edge.json")
	currentCredential, okk := nativeUpgradeHash(ctx, credentialPath)
	evidence.SecurityPreserved = okc && currentConfig == configHash
	evidence.CredentialPreserved = okk && currentCredential == credentialHash
	if !evidence.SecurityPreserved || !evidence.CredentialPreserved {
		t.Fatal("native upgrade rolled back security or credential")
	}
	if len(evidence.MainPIDs) != 4 || len(evidence.NonceHashes) != 4 {
		t.Fatal("native process lifecycle incomplete")
	}
	for i := range evidence.MainPIDs {
		for j := 0; j < i; j++ {
			if evidence.MainPIDs[i] == evidence.MainPIDs[j] || evidence.NonceHashes[i] == evidence.NonceHashes[j] {
				t.Fatal("native process or nonce reused")
			}
		}
	}
	evidence.FailureRecovery.RecoveredBuildID = infoA.BuildID
	evidence.FailureRecovery.RecoveredPID = evidence.MainPIDs[3]
	evidence.FailureRecovery.RecoveredNonce = evidence.NonceHashes[3]
	evidence.FailureRecovery.AccessVerified = true
	evidence.FailureRecovery.SecurityPreserved = evidence.SecurityPreserved
	evidence.FailureRecovery.CredentialPreserved = evidence.CredentialPreserved
	stage("a2_rollback_verified_access")
	// The original seven-stage/four-connection oracle above is complete before
	// maintenance begins. This section never rotates, re-admits or restarts A2.
	maintenance := &nativeMaintenanceReport{Format: "starter-edge-native-maintenance/v1", CurrentBuildID: infoA.BuildID, CurrentSlot: a2, RetiredSlot: bSlot, NormalProcessGuard: "not-run", ExtraProcessRejection: "not-exercised"}
	evidence.Maintenance = maintenance
	baselineConnection, hasConnection := a.m.devices.snapshot(id)
	if !hasConnection || baselineConnection.Binding.Hello.Info != infoA || nativeUpgradeFileDigest([]byte(baselineConnection.Binding.Nonce)) != evidence.NonceHashes[3] {
		t.Fatal("maintenance baseline binding unavailable")
	}
	baseRaw, err := nativeUpgradeRead(ctx, id, "deployment", "")
	pinned, baselineValid := nativeMaintenanceDeployment(baseRaw, d, 4, bSlot)
	if err != nil || !baselineValid {
		t.Fatal("maintenance baseline deployment unavailable")
	}
	observeMaintenance := func(label, previous, other string, wantVersion int64, retiredAbsent, candidateAbsent bool) {
		current, err := invoke(binaryB, "service-upgrade-status")
		if err != nil || !current.Running || current.SlotID != a2 || current.Version != wantVersion || current.MainPID != evidence.MainPIDs[3] || current.JournalVersion != journalVersion || current.OperationID != operation {
			t.Fatal("maintenance interrupted local current identity")
		}
		raw, err := nativeUpgradeRead(ctx, id, "deployment", "")
		d, valid := nativeMaintenanceDeployment(raw, pinned, wantVersion, previous)
		if err != nil || !valid {
			t.Fatal("maintenance changed deployment current or safety fields")
		}
		names, listed := nativeCleanupList(ctx, "/opt/starteredge/"+id)
		count, closed := nativeMaintenanceSlotCount(names, a2, other)
		if !listed || !closed {
			t.Fatal("maintenance slot inventory changed or exceeded")
		}
		binding, present := a.m.devices.snapshot(id)
		if !present || binding != baselineConnection || !a.m.broker.HasSession(binding.Binding.brokerKey()) {
			t.Fatal("maintenance changed WSS binding or proof")
		}
		agent, err := a.f.s.GetAgent(a.f.alice, "alpha", id)
		if err != nil || agent.Generation != generation {
			t.Fatal("maintenance changed credential generation")
		}
		status, err := a.m.agentStatus(a.f.alice, agent)
		if err != nil || !status.Online || status.State != "admitted" {
			t.Fatal("maintenance lost current admission")
		}
		currentConfig, okc := nativeUpgradeHash(ctx, "/etc/starteredge/"+id+"/edge.json")
		currentCredential, okk := nativeUpgradeHash(ctx, credentialPath)
		if !okc || !okk || currentConfig != configHash || currentCredential != credentialHash {
			t.Fatal("maintenance changed security or credential")
		}
		if retiredAbsent && nativeCleanupLstat("/opt/starteredge/"+id+"/"+bSlot).Presence != "absent" {
			t.Fatal("retired previous absence unconfirmed")
		}
		if candidateAbsent && (!agentmeta.CanonicalUUID(maintenance.CandidateSlot) || nativeCleanupLstat("/opt/starteredge/"+id+"/"+maintenance.CandidateSlot).Presence != "absent") {
			t.Fatal("cancelled candidate absence unconfirmed")
		}
		readAccess()
		observation := nativeMaintenanceObservation{Stage: label, Version: d.Version, JournalVersion: current.JournalVersion, CurrentSlot: d.CurrentSlot, PreviousSlot: d.PreviousSlot, MainPID: current.MainPID, NonceHash: nativeUpgradeFileDigest([]byte(binding.Binding.Nonce)), SlotCount: count, AgentVersion: status.AgentVersion, ApprovalVersion: status.ApprovalVersion, Generation: agent.Generation, AccessVerified: true, SecurityPreserved: true, CredentialPreserved: true, RetiredAbsenceVerified: retiredAbsent, CandidateAbsenceVerified: candidateAbsent}
		baseline := observation
		if len(maintenance.Observations) > 0 {
			baseline = maintenance.Observations[0]
		}
		if !nativeMaintenanceRetainsCurrent(baseline, observation) {
			t.Fatal("maintenance retained-current assertion failed")
		}
		maintenance.Observations = append(maintenance.Observations, observation)
		save()
	}
	observeMaintenance("rollback-baseline", bSlot, bSlot, 4, false, false)
	maintenance.DiscardOperation = uuid.NewString()
	args, e = nativeDiscardPreviousArgs(version, journalVersion, maintenance.DiscardOperation, bSlot, bDesc.SHA256)
	if e != nil {
		t.Fatal("maintenance discard request invalid")
	}
	r, e = invoke(binaryB, "service-discard-previous", args...)
	if r.Version > 0 {
		version = r.Version
	}
	journalVersion, operation = r.JournalVersion, r.OperationID
	if e != nil || version != 5 || r.Code != "previous_discarded" || r.SlotID != a2 || operation != maintenance.DiscardOperation {
		t.Fatal("native previous discard failed")
	}
	// Only a successful real executor path proves its fixed pgrep normal guard.
	// An extra low-UID process was not created; its rejection remains unexercised.
	maintenance.NormalProcessGuard = "passed"
	observeMaintenance("previous-discarded", "", "", 5, true, false)
	maintenance.StageOperation = uuid.NewString()
	args = append([]string{"-version", "5", "-journal-version", strconv.FormatInt(journalVersion, 10), "-operation", maintenance.StageOperation, "-bundle-dir", bundleDir, "-build-id", infoB.BuildID, "-binary-sha256", bDesc.SHA256}, trust...)
	r, e = invoke(binaryB, "service-stage", args...)
	for _, slot := range r.PreparedSlots {
		if agentmeta.CanonicalUUID(slot) && slot != a2 && slot != bSlot {
			known[slot] = nativeUpgradeExpectedSlot{Descriptor: bDesc, Operation: maintenance.StageOperation}
		}
	}
	journalVersion, operation = r.JournalVersion, r.OperationID
	if e != nil || r.Version != 5 || r.SlotID != a2 || operation != maintenance.StageOperation || len(r.PreparedSlots) != 1 || r.PreparedSlots[0] == a2 || r.PreparedSlots[0] == bSlot {
		t.Fatal("native subsequent B candidate stage failed")
	}
	maintenance.CandidateSlot = r.PreparedSlots[0]
	observeMaintenance("candidate-staged", "", maintenance.CandidateSlot, 5, true, false)
	r, e = invoke(binaryB, "service-cancel-stage", "-version", "5", "-journal-version", strconv.FormatInt(journalVersion, 10), "-operation", maintenance.StageOperation)
	if r.Version > 0 {
		version = r.Version
	}
	journalVersion, operation = r.JournalVersion, r.OperationID
	if e != nil || version != 5 || r.Code != "upgrade_cancelled" || r.SlotID != a2 || operation != maintenance.StageOperation {
		t.Fatal("native subsequent candidate cancellation failed")
	}
	observeMaintenance("candidate-cancelled", "", "", 5, true, true)

	// The retained A2 installation must also be usable after the upgrade
	// workflow ends. Rotate once in place, then revoke and recover a lost file.
	for _, lost := range []bool{false, true} {
		inputCode = nil
		if blocked, err := invoke(binaryB, "service-register", "-control-origin", a.cfg.ControlURL, "-code-stdin"); err == nil || blocked.Code != "registration_not_started" {
			t.Fatal("active v2 service allowed registration input")
		}
		if stopped, err := invoke(binaryB, "service-stop", "-version", "5"); err != nil || stopped.Running {
			t.Fatal("v2 stop before registration failed")
		}
		state, err := invoke(binaryB, "service-status")
		if err != nil || state.Version != 5 || state.SlotID != a2 || state.Running || state.Registration != "stored" || state.Generation != generation {
			t.Fatal("v2 stopped registration state unavailable")
		}
		agent, err := a.f.s.GetAgent(a.f.alice, "alpha", id)
		if err != nil || agent.Generation != generation {
			t.Fatal("registration generation changed before rotation")
		}
		if lost {
			stage("v2_recovery_stopped")
			if a.f.s.RevokeAgent(a.f.alice, "alpha", id, agent.Version) != nil {
				t.Fatal("v2 revoke failed")
			}
			agent, err = a.f.s.GetAgent(a.f.alice, "alpha", id)
			if err != nil || agent.Generation <= generation {
				t.Fatal("v2 revocation not observed")
			}
			stage("v2_credential_revoked")
			removeNativeTestCredential(t, ctx, id, credentialHash, evidence.NativeUID)
			stage("v2_loss_injected")
			state, err = invoke(binaryB, "service-status")
			if err != nil || state.Running || state.Registration != "missing" || state.Generation != 0 {
				t.Fatal("lost v2 credential not reported")
			}
			stage("v2_loss_observed")
		}
		next, err := a.f.s.RotateAgent(a.f.alice, "alpha", id, agent.Version)
		if err != nil || next.Generation <= agent.Generation {
			t.Fatal("v2 registration issuance failed")
		}
		if lost {
			stage("v2_recovery_issued")
		}
		inputCode = registrationCode(t, next)
		stored, err := invoke(binaryB, "service-register", "-control-origin", a.cfg.ControlURL, "-code-stdin")
		clear(inputCode)
		if err != nil || stored.Version != 5 || stored.SlotID != a2 || stored.JournalVersion != journalVersion || stored.OperationID != operation || stored.Registration != "stored" || stored.Generation != next.Generation {
			t.Fatal("v2 service registration failed or altered deployment")
		}
		fresh, valid := nativeUpgradeHash(ctx, credentialPath)
		if !valid || fresh == credentialHash {
			t.Fatal("v2 credential not replaced")
		}
		credentialHash, generation = fresh, next.Generation
		if lost {
			stage("v2_recovery_stored")
			// The exclusive Ubuntu 24.04 VM limits this unit to five starts
			// in ten seconds. V1, A2, B, rollback and rotation already used
			// all five. Pace the sixth *before* its single systemctl start,
			// without resetting manager state or retrying a failed action.
			if remaining := time.Until(firstStarted.Add(10 * time.Second)); remaining > 0 {
				select {
				case <-ctx.Done():
					t.Fatal("native start interval exceeded the case budget")
				case <-time.After(remaining):
				}
			}
		}
		started, err := invoke(binaryB, "service-start", "-version", "5")
		if err != nil || !started.Running || started.MainPID < 1 {
			// Classify a service manager refusal without collecting journal text.
			raw, readErr := exec.CommandContext(ctx, "/usr/bin/systemctl", "show", "--property=Result", "--value", "--", "starteredge-"+id+".service").Output()
			switch {
			case readErr == nil && string(raw) == "start-limit-hit\n":
				stage("v2_start_limit_hit")
			case started.Code == "upgrade_catalog_unavailable":
				stage("v2_start_catalog_unavailable")
			default:
				stage("v2_start_unconfirmed")
			}
			t.Fatal("v2 start after registration failed")
		}
		if lost {
			stage("v2_recovery_started")
		}
		runtimeEventually(t, time.Now().Add(10*time.Second), func() bool {
			c, ok := a.m.devices.snapshot(id)
			return ok && c.Binding.Identity.Generation == generation && c.Binding.Hello.Info == infoA && a.m.broker.HasSession(c.Binding.brokerKey())
		})
		verifyAccess()
		if !lost {
			stage("v2_rotation_verified_access")
		} else {
			stage("v2_credential_recovery_verified_access")
		}
	}

	evidence.Status = "passed"
	save()
}
func accountUID(u *user.User) string {
	if u == nil {
		return ""
	}
	return u.Uid
}

// Exercise loss only on the exclusive test VM and only after checking the
// exact file written in this run, its account, and the closed private tree.
func removeNativeTestCredential(t *testing.T, ctx context.Context, id, expected string, uid uint32) {
	t.Helper()
	if !nativeExclusiveVM() || !agentmeta.CanonicalUUID(id) || uid == 0 {
		t.Fatal("native loss fixture unowned")
	}
	account, err := user.Lookup("se-" + strings.ReplaceAll(id, "-", "")[:24])
	if err != nil || account.Uid != strconv.FormatUint(uint64(uid), 10) {
		t.Fatal("native loss account changed")
	}
	gid, valid := nativeCleanupUID(account.Gid)
	dir := "/var/lib/starteredge/" + id
	file := dir + "/credential.json"
	parent := nativeCleanupStat(ctx, dir)
	leaf := nativeCleanupStat(ctx, file)
	if !valid || !nativeCleanupDirectory(parent, uid, gid) || !nativeCleanupFile(leaf, uid, gid, 4096) {
		t.Fatal("native loss fixture owner changed")
	}
	digest, ok := nativeUpgradeHash(ctx, file)
	entries, read := nativeCleanupList(ctx, dir)
	if !ok || digest != expected || !read || entries != "credential.json\n" || !nativeCleanupSame(parent, nativeCleanupStat(ctx, dir)) || !nativeCleanupSame(leaf, nativeCleanupStat(ctx, file)) {
		t.Fatal("native loss fixture changed")
	}
	if _, err := nativeCleanupCommand(ctx, "/usr/bin/rm", "--", file); err != nil {
		t.Fatal("native loss fixture failed")
	}
}
