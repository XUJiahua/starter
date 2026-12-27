//go:build linux && (amd64 || arm64)

package tunnel

import (
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
	"gorm.io/gorm"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
)

func TestModuleCatalogBothActualWSSBuildsUseTheirOwnApprovalAndFreshNonce(t *testing.T) {
	catalog, current, previous := wireCatalogFixture(t)
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, current.Info, true, catalog)
	p, err := a.f.s.ConfigureHealth(a.f.alice, "alpha", a.app.ID, HealthProfileInput{Enabled: true, Method: "HEAD", Path: "/ready", ApplicationVersion: a.app.Version})
	if err != nil {
		t.Fatal(err)
	}
	bad := current.Info
	bad.SourceHash = strings.Repeat("e", 64)
	rejectWireMetadata(t, a, bad)
	for n, build := range []agentartifact.Reference{current, previous} {
		a.build = build.Info
		a.start(t)
		result, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, int64(n)})
		if err != nil || result.State != "admitted" {
			t.Fatal("catalogued actual Agent failed admission", err)
		}
		snapshot, err := a.m.approvedConnection(context.Background(), a.app)
		if err != nil || snapshot.Binding.Hello.Info != build.Info {
			t.Fatal("approval selected another build", err)
		}
		forged := snapshot
		forged.Binding.Hello.SourceHash = strings.Repeat("e", 64)
		var site Site
		if err = a.f.db.Where("id=?", a.site.ID).Take(&site).Error; err != nil {
			t.Fatal(err)
		}
		if err = a.f.s.lockHealthApproval(a.f.db, forged, site); !errors.Is(err, ErrAdmissionChanged) {
			t.Fatal("health final selector accepted unapproved actualInfo", err)
		}
		var row agentApproval
		if err = a.f.db.Where("agent_id=?", a.agent.ID).Take(&row).Error; err != nil || row.BuildID != build.Info.BuildID || row.SourceHash != build.Info.SourceHash || row.CatalogRevision != 1 {
			t.Fatal("persisted actual build/catalog mismatch", err)
		}
		started := time.Now()
		diagnosis, err := a.m.diagnoseApplication(a.f.alice, "alpha", a.app.ID)
		if err != nil || !diagnosis.Online || !diagnosis.Reachable {
			t.Fatalf("catalogued Agent diagnostics rejected n=%d online=%t reachable=%t code=%s stage=%s httpStatus=%d elapsedMs=%d errPresent=%t", n, diagnosis.Online, diagnosis.Reachable, diagnosis.Code, diagnosis.Stage, diagnosis.HTTPStatus, time.Since(started).Milliseconds(), err != nil)
		}
		probe, err := a.m.probe(a.f.alice, a.app)
		if err != nil || !probe.Online || !probe.Reachable {
			t.Fatal("catalogued probe failed", err)
		}
		health, err := a.m.checkApplicationHealth(a.f.alice, "alpha", a.app.ID, HealthCheckInput{p.Version, a.app.RoutingRevision})
		if err != nil || !health.Online || health.Healthy == nil || !*health.Healthy || !health.HistoryStored {
			t.Fatal("catalogued actual health failed", err)
		}
		cookie := a.gatewayCookie(t)
		if a.get(t, cookie) != 200 {
			t.Fatal("catalogued business request rejected")
		}
		if n == 1 {
			grant, e := a.f.s.SetHealthSchedule(a.f.alice, "alpha", a.app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: a.app.Version})
			if e != nil {
				t.Fatal(e)
			}
			// Owned test clock input makes the first run eligible; production retains
			// its five-minute interval, one scheduler and real WSS/ACL request.
			if e = a.f.db.Model(&healthDelegation{}).Where("id=?", grant.Reference).Update("created_at", time.Now().UTC().Add(-2*healthInterval)).Error; e != nil {
				t.Fatal(e)
			}
			var observed healthDelegation
			runtimeEventually(t, time.Now().Add(5*time.Second), func() bool {
				return a.f.db.Where("id=?", grant.Reference).Take(&observed).Error == nil && observed.LastRunState == "complete"
			})
			if observed.LastHistoryStored == nil || !*observed.LastHistoryStored || observed.LastRunCode != "health_passed" {
				t.Fatal("previous actual Agent failed delegated health")
			}
			if _, e = a.f.s.SetHealthSchedule(a.f.alice, "alpha", a.app.ID, HealthScheduleInput{Enabled: false, ProfileVersion: grant.ProfileVersion, ApplicationVersion: a.app.Version}); e != nil {
				t.Fatal(e)
			}
		}
		a.m.devices.Revoke(a.agent.ID, a.agent.Generation)
		runtimeEventually(t, time.Now().Add(5*time.Second), func() bool {
			now, e := a.m.approvedConnection(context.Background(), a.app)
			return e == nil && now.Binding.Nonce != snapshot.Binding.Nonce && now.Binding.Hello.Info == build.Info
		})
		a.cancel()
		select {
		case <-a.done:
		case <-time.After(5 * time.Second):
			t.Fatal("owned Agent did not join")
		}
		a.cancel = nil
		runtimeEventually(t, time.Now().Add(time.Second), func() bool { _, ok := a.m.devices.snapshot(a.agent.ID); return !ok })
	}
}

func wireCatalogFixture(t *testing.T) (*agentartifact.Catalog, agentartifact.Reference, agentartifact.Reference) {
	t.Helper()
	current := catalogReference(t, ownedDownloadBundle(t))
	previousInfo := current.Info
	previousInfo.BuildID = "22222222-2222-4222-8222-222222222222"
	previousInfo.SourceHash = strings.Repeat("c", 64)
	previous := catalogReference(t, ownedDownloadBundleInfo(t, previousInfo))
	catalog, err := agentartifact.LoadCatalog(agentartifact.CatalogInput{Format: "starter-edge-catalog-input/v1", Current: current, Previous: &previous})
	if err != nil {
		t.Fatal(err)
	}

	return catalog, current, previous
}
func rejectWireMetadata(t *testing.T, a *agentRuntimeFixture, bad agentmeta.Info) {
	t.Helper()
	raw, e := os.ReadFile(a.cfg.CredentialFile)
	if e != nil {
		t.Fatal(e)
	}
	var credential edge.Credential
	if json.Unmarshal(raw, &credential) != nil {
		t.Fatal("fixture credential invalid")
	}
	h := testConnectionHello()
	h.Info = bad
	value, e := h.HeaderValue()
	if e != nil {
		t.Fatal(e)
	}
	dialer := websocket.Dialer{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: a.roots}, HandshakeTimeout: time.Second}
	conn, response, err := dialer.Dial("wss"+strings.TrimPrefix(a.cfg.ControlURL, "https")+"/api/starter/tunnel/agent/connect", http.Header{"Authorization": []string{"Bearer " + credential.Secret}, remotedialer.ProtocolHeader: []string{remotedialer.ProtocolVersion}, agentmeta.HelloHeader: []string{value}})
	if conn != nil {
		conn.Close()
	}
	if response != nil {
		response.Body.Close()
	}
	if err == nil || response == nil || response.StatusCode != 426 || response.Header.Get(agentmeta.AckHeader) != "" {
		t.Fatal("unapproved actual metadata connected or received ACK")
	}
}

func TestModuleDefaultCatalogRejectsPreviousAndForgedActualMetadata(t *testing.T) {
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	previous := a.build
	previous.BuildID = "22222222-2222-4222-8222-222222222222"
	rejectWireMetadata(t, a, previous)
	forged := a.build
	forged.SourceHash = strings.Repeat("f", 64)
	rejectWireMetadata(t, a, forged)
}

func TestModuleCatalogAuditRollbackAndPostCommitWithdrawalRejectLatePublication(t *testing.T) {
	catalog, current, previous := wireCatalogFixture(t)
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, current.Info, true, catalog)
	a.start(t)
	rejected := errors.New("owned audit fault")
	a.f.db.Callback().Create().Before("gorm:create").Register("test:catalog_verify_audit_fault", func(tx *gorm.DB) {
		if tx.Statement.Table == "starter_audit_events" {
			tx.AddError(rejected)
		}
	})
	if _, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0}); !errors.Is(err, rejected) {
		t.Fatal("original audit error lost", err)
	}
	a.f.db.Callback().Create().Remove("test:catalog_verify_audit_fault")
	var count int64
	a.f.db.Model(&agentApproval{}).Count(&count)
	if count != 0 {
		t.Fatal("audit rollback left approval")
	}
	binding, ok := a.m.devices.snapshot(a.agent.ID)
	if !ok || binding.Proof != (connectionProof{}) {
		t.Fatal("audit failure published proof")
	}
	start, err := a.f.s.captureApproval(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if err != nil {
		t.Fatal(err)
	}
	network, cancel := context.WithTimeout(context.Background(), admissionWindow)
	code, _, _ := a.m.checkFixedTarget(network, binding.Binding, a.app)
	cancel()
	if code != "target_reachable" {
		t.Fatal("actual network precondition failed")
	}
	approved, err := a.f.s.commitApproval(a.f.alice, start, binding.Binding.Hello, func() bool { now, ok := a.m.devices.snapshot(a.agent.ID); return ok && now == binding })
	if err != nil {
		t.Fatal(err)
	}
	single, err := agentartifact.LoadCatalog(agentartifact.CatalogInput{Format: "starter-edge-catalog-input/v1", Current: current})
	if err != nil {
		t.Fatal(err)
	}
	// Deliberately adversarial stopped-contract violation on ONLY this owned SQLite:
	// real offline transaction after audit commit, before the exact production CAS seam.
	plan, err := PlanAgentCatalog(context.Background(), a.f.db, single)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyAgentCatalog(context.Background(), a.f.db, single, plan.SHA256, true); err != nil {
		t.Fatal(err)
	}
	if a.m.publishApproval(context.Background(), binding, approved) {
		t.Fatal("postcommit catalog withdrawal published old proof")
	}
	if _, err = a.m.approvedConnection(context.Background(), a.app); !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("old Module retained admission", err)
	}
	if _, err = a.f.s.captureRecovery(context.Background(), binding.Binding); !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("old catalogue recovered", err)
	}
	if _, err = a.m.diagnoseApplication(a.f.alice, "alpha", a.app.ID); !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("old catalogue diagnosed as current", err)
	}
	plan, err = PlanAgentCatalog(context.Background(), a.f.db, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyAgentCatalog(context.Background(), a.f.db, catalog, plan.SHA256, true); err != nil {
		t.Fatal(err)
	}
	if a.m.publishApproval(context.Background(), binding, approved) || a.m.Ready(context.Background()) == nil {
		t.Fatal("readded catalogue revived old Module/proof")
	}
	opts := ModuleOptions{Build: current.Info, AgentCatalog: catalog, ConsoleURL: a.cfg.ControlURL, CatalogHosts: []string{a.app.PublicHost}, Capture: a.m.options.Capture, Verify: a.m.options.Verify}
	fresh, err := NewModule(context.Background(), a.f.db, opts)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if fresh.Close(ctx) != nil {
			t.Error("fresh Module not joined")
		}
	}()
	if _, err = fresh.service.approvedConfig(context.Background(), binding.Binding.Identity, binding.Binding.Hello); !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("readded Build revived persistent proof", err)
	}
	changed := opts
	changed.Build = previous.Info
	if _, err = NewModule(context.Background(), a.f.db, changed); !errors.Is(err, ErrInvalid) {
		t.Fatal("wrong control current accepted", err)
	}
	changed = opts
	changed.AgentBundle = catalog.Current()
	if _, err = NewModule(context.Background(), a.f.db, changed); !errors.Is(err, ErrInvalid) {
		t.Fatal("extra third snapshot option accepted", err)
	}
	changed = opts
	changed.AgentCatalog = single
	if _, err = NewModule(context.Background(), a.f.db, changed); !errors.Is(err, ErrCatalogRuntimeUnavailable) {
		t.Fatal("DB catalogue mismatch accepted", err)
	}
}

func TestModuleCatalogDownloadUsesCurrentImmutableSnapshotAndRejectsDBChange(t *testing.T) {
	catalog, current, _ := wireCatalogFixture(t)
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, current.Info, true, catalog)
	principal, _ := identity.FromContext(a.f.alice)
	server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r = r.WithContext(identity.WithPrincipal(r.Context(), principal))
		if err := a.m.serveAgentArtifact(w, r, "alpha", a.agent.ID); err != nil {
			w.WriteHeader(403)
		}
	}))
	server.Config.ConnContext = ConnectionContext
	server.Start()
	defer server.Close()
	client := &http.Client{Timeout: 3 * time.Second}
	defer client.CloseIdleConnections()
	response, err := client.Get(server.URL)
	if err != nil {
		t.Fatal("owned download failed")
	}
	h := sha256.New()
	n, err := io.Copy(h, response.Body)
	response.Body.Close()
	if err != nil || n != catalog.Current().Descriptor().Size || hex.EncodeToString(h.Sum(nil)) != current.SHA256 || response.Header.Get("X-Starter-Artifact-SHA256") != current.SHA256 {
		t.Fatal("catalog current download mismatched")
	}
	plan, err := PlanAgentCatalog(context.Background(), a.f.db, catalog)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = ApplyAgentCatalog(context.Background(), a.f.db, catalog, plan.SHA256, true); err != nil {
		t.Fatal(err)
	}
	response, err = client.Get(server.URL)
	if err != nil {
		t.Fatal("owned refusal unavailable")
	}
	response.Body.Close()
	if response.StatusCode != 403 || response.Header.Get("X-Starter-Artifact-SHA256") != "" {
		t.Fatal("stale catalogue download succeeded")
	}
}

// The renewal loop may have already detached the old connection when a
// diagnostic arrives. Exercise both offline paths without a timing race.
func TestModuleCatalogOfflineDiagnosticsRejectWithdrawal(t *testing.T) {
	catalog, current, _ := wireCatalogFixture(t)
	single, err := agentartifact.LoadCatalog(agentartifact.CatalogInput{Format: "starter-edge-catalog-input/v1", Current: current})
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []string{"unregistered", "disconnected"} {
		t.Run(state, func(t *testing.T) {
			a := newAgentRuntimeCatalog(t, func(http.ResponseWriter, *http.Request) {
				t.Error("offline check reached target")
			}, current.Info, state == "disconnected", catalog)
			ctx := a.f.alice
			app, err := a.f.s.ApplicationAccess(ctx, "alpha", a.app.ID, "probe")
			if err != nil {
				t.Fatal(err)
			}
			if d, err := a.m.diagnoseApplication(ctx, "alpha", app.ID); err != nil || d.Online || d.Code != "agent_offline" {
				t.Fatal("unexpected diagnostic before withdrawal", err)
			}
			if p, err := a.m.probe(ctx, app); err != nil || p.Online || p.Code != "agent_offline" {
				t.Fatal("unexpected probe before withdrawal", err)
			}
			plan, err := PlanAgentCatalog(context.Background(), a.f.db, single)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = ApplyAgentCatalog(context.Background(), a.f.db, single, plan.SHA256, true); err != nil {
				t.Fatal(err)
			}
			if _, err = a.m.diagnoseApplication(a.f.bob, "alpha", app.ID); !errors.Is(err, ErrNotFound) {
				t.Error("catalogue state leaked to foreign owner", err)
			}
			if _, err = a.m.diagnoseApplication(ctx, "alpha", app.ID); !errors.Is(err, ErrAdmissionChanged) {
				t.Error("offline diagnostic missed withdrawn catalogue", err)
			}
			if _, err = a.m.probe(ctx, app); !errors.Is(err, ErrAdmissionChanged) {
				t.Error("offline probe missed withdrawn catalogue", err)
			}
		})
	}
}
