package tunnel

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"
)

// Diagnostic-only bounded loop: purpose, command, max cycles and stop
// conditions are recorded in PR #68 before this probe is run. It exercises the
// real verifyAgent -> diagnoseApplication seam on an owned fixture and reports
// only finite classification fields if the original symptom occurs.

func probeErrClass(err error) string {
	if err == nil {
		return "nil"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	return fmt.Sprintf("%T", err)
}

func catalogProbeState(a *agentRuntimeFixture) string {
	agent, agentErr := a.m.currentAgent(a.f.alice, a.app)
	if agentErr != nil {
		return fmt.Sprintf("currentAgentErr=%s", probeErrClass(agentErr))
	}
	binding, present := a.m.devices.snapshot(agent.AgentID)
	if !present {
		return fmt.Sprintf("currentAgentErr=nil snapshot=false identity=false accepts=false session=false proofEmpty=true catalog=%s", probeErrClass(a.m.service.checkCatalog(a.f.alice, a.m.service.db)))
	}
	identity := binding.Binding.Identity == agent
	accepts := a.m.acceptsBinding(binding.Binding)
	session := a.m.broker.HasSession(binding.Binding.brokerKey())
	return fmt.Sprintf("currentAgentErr=nil snapshot=true identity=%t accepts=%t session=%t proofEmpty=%t catalog=%s", identity, accepts, session, binding.Proof == (connectionProof{}), probeErrClass(a.m.service.checkCatalog(a.f.alice, a.m.service.db)))
}

func TestCatalogDiagnosisCycleProbe(t *testing.T) {
	const maxCycles = 200
	catalog, current, previous := wireCatalogFixture(t)
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, current.Info, true, catalog)
	if _, err := a.f.s.ConfigureHealth(a.f.alice, "alpha", a.app.ID, HealthProfileInput{Enabled: true, Method: "HEAD", Path: "/ready", ApplicationVersion: a.app.Version}); err != nil {
		t.Fatal("probe fixture health profile failed")
	}
	bad := current.Info
	bad.SourceHash = strings.Repeat("e", 64)
	rejectWireMetadata(t, a, bad)
	approvalVersion := int64(0)
	for cycle := 0; cycle < maxCycles; cycle++ {
		buildLabel, build := "current", current.Info
		if cycle%2 == 1 {
			buildLabel, build = "previous", previous.Info
		}
		a.build = build
		started := time.Now()
		a.start(t)
		startDuration := time.Since(started)
		verifiedAt := time.Now()
		result, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, approvalVersion})
		verifyDuration := time.Since(verifiedAt)
		if err != nil || result.State != "admitted" {
			t.Fatalf("catalog-diagnosis stage=verify cycle=%d build=%s errClass=%s state=%s code=%s resultStage=%s startMS=%d verifyMS=%d stateAtCycle=[%s]", cycle, buildLabel, probeErrClass(err), result.State, result.Code, result.Stage, startDuration.Milliseconds(), verifyDuration.Milliseconds(), catalogProbeState(a))
		}
		approvalVersion = result.ApprovalVersion
		diagStarted := time.Now()
		diagnosis, diagErr := a.m.diagnoseApplication(a.f.alice, "alpha", a.app.ID)
		diagDuration := time.Since(diagStarted)
		if diagErr != nil || !diagnosis.Online || !diagnosis.Reachable {
			t.Fatalf("catalog-diagnosis stage=diagnose cycle=%d build=%s errClass=%s online=%t reachable=%t code=%s resultStage=%s http=%d diagMS=%d startMS=%d verifyMS=%d stateAtCycle=[%s]", cycle, buildLabel, probeErrClass(diagErr), diagnosis.Online, diagnosis.Reachable, diagnosis.Code, diagnosis.Stage, diagnosis.HTTPStatus, diagDuration.Milliseconds(), startDuration.Milliseconds(), verifyDuration.Milliseconds(), catalogProbeState(a))
		}
		old, hadOld := a.m.devices.snapshot(a.agent.ID)
		oldKey := ""
		if hadOld {
			oldKey = old.Binding.brokerKey()
		}
		a.cancel()
		select {
		case <-a.done:
		case <-time.After(5 * time.Second):
			t.Fatalf("catalog-diagnosis stage=cleanup cycle=%d detail=agent-not-joined", cycle)
		}
		a.cancel = nil
		runtimeEventually(t, time.Now().Add(5*time.Second), func() bool {
			_, ok := a.m.devices.snapshot(a.agent.ID)
			return !ok
		})
		if oldKey != "" {
			runtimeEventually(t, time.Now().Add(5*time.Second), func() bool {
				return !a.m.broker.HasSession(oldKey)
			})
		}
	}
}

func TestCatalogDiagnosisExactCycleProbe(t *testing.T) {
	const maxCycles = 100
	catalog, current, previous := wireCatalogFixture(t)
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, current.Info, true, catalog)
	if _, err := a.f.s.ConfigureHealth(a.f.alice, "alpha", a.app.ID, HealthProfileInput{Enabled: true, Method: "HEAD", Path: "/ready", ApplicationVersion: a.app.Version}); err != nil {
		t.Fatal("probe fixture health profile failed")
	}
	bad := current.Info
	bad.SourceHash = strings.Repeat("e", 64)
	rejectWireMetadata(t, a, bad)
	approvalVersion := int64(0)
	for cycle := 0; cycle < maxCycles; cycle++ {
		buildLabel, build := "current", current.Info
		if cycle%2 == 1 {
			buildLabel, build = "previous", previous.Info
		}
		a.build = build
		started := time.Now()
		a.start(t)
		startDuration := time.Since(started)
		verifiedAt := time.Now()
		result, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, approvalVersion})
		verifyDuration := time.Since(verifiedAt)
		if err != nil || result.State != "admitted" {
			t.Fatalf("catalog-diagnosis-exact stage=verify cycle=%d build=%s errClass=%s state=%s code=%s resultStage=%s startMS=%d verifyMS=%d stateAtCycle=[%s]", cycle, buildLabel, probeErrClass(err), result.State, result.Code, result.Stage, startDuration.Milliseconds(), verifyDuration.Milliseconds(), catalogProbeState(a))
		}
		approvalVersion = result.ApprovalVersion
		middleAt := time.Now()
		snapshot, snapErr := a.m.approvedConnection(context.Background(), a.app)
		if snapErr != nil || snapshot.Binding.Hello.Info != build {
			t.Fatalf("catalog-diagnosis-exact stage=approvedConnection cycle=%d build=%s errClass=%s bindBuildMatch=%t stateAtCycle=[%s]", cycle, buildLabel, probeErrClass(snapErr), snapshot.Binding.Hello.Info == build, catalogProbeState(a))
		}
		forged := snapshot
		forged.Binding.Hello.SourceHash = strings.Repeat("e", 64)
		var site Site
		if err = a.f.db.Where("id=?", a.site.ID).Take(&site).Error; err != nil {
			t.Fatalf("catalog-diagnosis-exact stage=siteRead cycle=%d errClass=%s stateAtCycle=[%s]", cycle, probeErrClass(err), catalogProbeState(a))
		}
		if err = a.f.s.lockHealthApproval(a.f.db, forged, site); !errors.Is(err, ErrAdmissionChanged) {
			t.Fatalf("catalog-diagnosis-exact stage=forgedApprovalFence cycle=%d errClass=%s matched=%t stateAtCycle=[%s]", cycle, probeErrClass(err), errors.Is(err, ErrAdmissionChanged), catalogProbeState(a))
		}
		var row agentApproval
		if err = a.f.db.Where("agent_id=?", a.agent.ID).Take(&row).Error; err != nil || row.BuildID != build.BuildID || row.SourceHash != build.SourceHash || row.CatalogRevision != 1 {
			t.Fatalf("catalog-diagnosis-exact stage=approvalRead cycle=%d errClass=%s buildMatch=%t sourceMatch=%t catalog1=%t stateAtCycle=[%s]", cycle, probeErrClass(err), row.BuildID == build.BuildID, row.SourceHash == build.SourceHash, row.CatalogRevision == 1, catalogProbeState(a))
		}
		middleDuration := time.Since(middleAt)
		diagStarted := time.Now()
		diagnosis, diagErr := a.m.diagnoseApplication(a.f.alice, "alpha", a.app.ID)
		diagDuration := time.Since(diagStarted)
		if diagErr != nil || !diagnosis.Online || !diagnosis.Reachable {
			t.Fatalf("catalog-diagnosis-exact stage=diagnose cycle=%d build=%s errClass=%s online=%t reachable=%t code=%s resultStage=%s http=%d middleMS=%d diagMS=%d startMS=%d verifyMS=%d stateAtCycle=[%s]", cycle, buildLabel, probeErrClass(diagErr), diagnosis.Online, diagnosis.Reachable, diagnosis.Code, diagnosis.Stage, diagnosis.HTTPStatus, middleDuration.Milliseconds(), diagDuration.Milliseconds(), startDuration.Milliseconds(), verifyDuration.Milliseconds(), catalogProbeState(a))
		}
		old, hadOld := a.m.devices.snapshot(a.agent.ID)
		oldKey := ""
		if hadOld {
			oldKey = old.Binding.brokerKey()
		}
		a.cancel()
		select {
		case <-a.done:
		case <-time.After(5 * time.Second):
			t.Fatalf("catalog-diagnosis-exact stage=cleanup cycle=%d detail=agent-not-joined", cycle)
		}
		a.cancel = nil
		runtimeEventually(t, time.Now().Add(5*time.Second), func() bool {
			_, ok := a.m.devices.snapshot(a.agent.ID)
			return !ok
		})
		if oldKey != "" {
			runtimeEventually(t, time.Now().Add(5*time.Second), func() bool {
				return !a.m.broker.HasSession(oldKey)
			})
		}
	}
}
