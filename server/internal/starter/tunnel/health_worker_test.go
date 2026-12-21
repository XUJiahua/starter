package tunnel

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func TestHealthWorkerClaimIsDueBoundedAndDoesNotInventRunFromGrant(t *testing.T) {
	f, app, p := configuredHealth(t)
	grant, err := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
	if err != nil {
		t.Fatal(err)
	}
	state, err := f.s.HealthSchedule(f.alice, "alpha", app.ID)
	if err != nil || state.State != "active" || state.LastRunAt != nil || state.LastSampleAt != nil || state.LastHistoryStored != nil || state.LastRunState != "never" {
		t.Fatal("active grant invented execution or health", err)
	}
	start, err := f.s.captureScheduledHealth(context.Background(), grant.Reference)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	claimed, err := f.s.claimHealthRun(context.Background(), start, now)
	if err != nil || claimed {
		t.Fatal("new grant caught up an invented missed period", err)
	}
	if err = f.db.Model(&healthDelegation{}).Where("id=?", grant.Reference).Update("created_at", now.Add(-2*healthInterval)).Error; err != nil {
		t.Fatal(err)
	}
	var successes atomic.Int32
	var wg sync.WaitGroup
	for n := 0; n < 2; n++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ok, e := f.s.claimHealthRun(context.Background(), start, now)
			if e != nil {
				t.Error(e)
			}
			if ok {
				successes.Add(1)
			}
		}()
	}
	wg.Wait()
	if successes.Load() != 1 {
		t.Fatal("concurrent claim repeated one scheduled attempt")
	}
	state, err = f.s.HealthSchedule(f.alice, "alpha", app.ID)
	if err != nil || state.LastRunAt == nil || state.LastRunState != "unknown" || state.LastSampleAt != nil || state.LastHistoryStored != nil || state.Version != grant.Version || state.ProfileVersion != grant.ProfileVersion {
		t.Fatal("claim changed authority or pretended completion", err)
	}
	if ok, e := f.s.claimHealthRun(context.Background(), start, now.Add(time.Minute)); e != nil || ok {
		t.Fatal("claim replayed before five-minute minimum", e)
	}
}

func TestHealthWorkerAdvancesPastDeniedAndWriteRejectedCandidates(t *testing.T) {
	f := setupService(t)
	f.s.options.AllowedHosts = append(f.s.options.AllowedHosts, "third.example")
	var grants []HealthSchedule
	for _, host := range []string{"edge.example", "other.example", "third.example"} {
		site := createSite(t, f, f.alice, "alpha")
		createAgent(t, f, f.alice, site)
		app := createApp(t, f, f.alice, site, host)
		p, e := f.s.ConfigureHealth(f.alice, "alpha", app.ID, HealthProfileInput{Enabled: true, ApplicationVersion: app.Version})
		if e != nil {
			t.Fatal(e)
		}
		g, e := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
		if e != nil {
			t.Fatal(e)
		}
		grants = append(grants, g)
	}
	now := time.Now().UTC()
	if e := f.db.Model(&healthDelegation{}).Where("1=1").Update("created_at", now.Add(-healthInterval-time.Minute)).Error; e != nil {
		t.Fatal(e)
	}
	if e := f.db.Model(&healthDelegation{}).Where("id=?", grants[0].Reference).Update("authority_version", strings.Repeat("0", 64)).Error; e != nil {
		t.Fatal(e)
	}
	const hook = "health-claim-write-denied"
	if e := f.db.Callback().Update().After("gorm:update").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == (healthDelegation{}).TableName() {
			for _, v := range tx.Statement.Vars {
				if v == grants[1].Reference {
					tx.AddError(errors.New("synthetic write rejection"))
					break
				}
			}
		}
	}); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { f.db.Callback().Update().Remove(hook) })
	actor, _ := identity.FromContext(f.alice)
	m, e := NewModule(context.Background(), f.db, ModuleOptions{Build: testConnectionHello().Info, ConsoleURL: "https://console.example", ApplicationHosts: []string{"edge.example", "other.example", "third.example"}, Capture: func(context.Context, *http.Request) (SessionReference, error) { return fixtureReference(), nil }, Verify: func(context.Context, SessionReference) (identity.Principal, error) { return actor, nil }})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if e := m.Close(ctx); e != nil {
			t.Error(e)
		}
	})
	cursor := healthCursor{}
	m.healthStep(context.Background(), &cursor, now)
	var denied, rejected, eligible healthDelegation
	for id, out := range map[string]*healthDelegation{grants[0].Reference: &denied, grants[1].Reference: &rejected, grants[2].Reference: &eligible} {
		if e = f.db.Where("id=?", id).Take(out).Error; e != nil {
			t.Fatal(e)
		}
	}
	if denied.State != "suspended" || rejected.LastRunAt != nil || eligible.LastRunAt == nil || eligible.LastRunState != "deferred" || eligible.LastRunCode != "agent_offline" || eligible.LastSampleAt != nil {
		t.Fatal("denial/write error blocked cursor or deferred became health failure")
	}
	var samples int64
	if e = f.db.Model(&HealthSample{}).Count(&samples).Error; e != nil || samples != 0 {
		t.Fatal("deferred job wrote failure sample", e)
	}
	if len(cursor.pending) > 100 {
		t.Fatal("candidate buffer exceeded fixed bound")
	}
}

func TestHealthWorkerIndependentTTLWithoutAnyScheduledSample(t *testing.T) {
	f, app, _ := configuredHealth(t)
	now := time.Now().UTC()
	seedHealthRows(t, f, app, healthCleanupBatch+1, now.Add(-healthRetention))
	m := &Module{service: f.s}
	cursor := healthCursor{}
	m.healthStep(context.Background(), &cursor, now)
	var count int64
	if e := f.db.Model(&HealthSample{}).Count(&count).Error; e != nil || count != 1 {
		t.Fatal("idle TTL did not remove exactly one bounded batch", count, e)
	}
	m.healthStep(context.Background(), &cursor, cursor.nextTTL)
	if e := f.db.Model(&HealthSample{}).Count(&count).Error; e != nil || count != 0 {
		t.Fatal("independent next TTL tick made no progress", count, e)
	}
}

func TestHealthWorkerActualWSSRecordsRunSeparatelyFromStorageWithoutHumanSession(t *testing.T) {
	for _, storageFault := range []bool{false, true} {
		t.Run(map[bool]string{false: "stored503", true: "storage-failed204"}[storageFault], func(t *testing.T) {
			var calls atomic.Int32
			status := 503
			if storageFault {
				status = 204
			}
			a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/ready" {
					calls.Add(1)
					if r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" {
						t.Error("worker invented human identity")
					}
					w.WriteHeader(status)
					return
				}
				w.WriteHeader(200)
			})
			p := runtimeHealthProfile(t, a)
			if _, e := identity.FromContext(a.m.root); e == nil {
				t.Fatal("worker root unexpectedly has a human Principal")
			}
			g, e := a.f.s.SetHealthSchedule(a.f.alice, "alpha", a.app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: a.app.Version})
			if e != nil {
				t.Fatal(e)
			}
			const hook = "worker-sample-storage-failure"
			if storageFault {
				if e = a.f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
					if tx.Statement.Table == (HealthSample{}).TableName() {
						tx.AddError(errors.New("synthetic sample write rejection"))
					}
				}); e != nil {
					t.Fatal(e)
				}
				t.Cleanup(func() { a.f.db.Callback().Create().Remove(hook) })
			}
			if e = a.f.db.Model(&healthDelegation{}).Where("id=?", g.Reference).Update("created_at", time.Now().UTC().Add(-2*healthInterval)).Error; e != nil {
				t.Fatal(e)
			}
			var run healthDelegation
			runtimeEventually(t, time.Now().Add(5*time.Second), func() bool {
				return a.f.db.Where("id=?", g.Reference).Take(&run).Error == nil && run.LastRunState == "complete"
			})
			wantCode := "health_failed"
			if storageFault {
				wantCode = "health_passed"
			}
			if calls.Load() != 1 || run.LastSampleAt == nil || run.LastHistoryStored == nil || *run.LastHistoryStored == storageFault || run.LastRunCode != wantCode || run.State != "active" {
				t.Fatal("actual execution, health and history persistence were conflated")
			}
			result, e := a.m.runScheduledHealth(context.Background(), healthCandidate{ID: g.Reference, Version: g.Version}, time.Now().UTC())
			if e != nil || result.Code != "not_due" || calls.Load() != 1 {
				t.Fatal("worker replayed before the minimum interval", e)
			}
			rows, e := a.f.s.HealthHistory(a.f.alice, "alpha", a.app.ID, time.Hour, 100, 0)
			if e != nil {
				t.Fatal(e)
			}
			if storageFault {
				if len(rows) != 0 {
					t.Fatal("failed storage was claimed persisted")
				}
			} else if len(rows) != 1 || !rows[0].Reachable || rows[0].Healthy == nil || *rows[0].Healthy || rows[0].ProfileVersion != g.ProfileVersion {
				t.Fatal("scheduled WSS503 observation is incorrect")
			}
		})
	}
}

func TestHealthWorkerActualWSSStopsAndJoinsOneInflightWithoutFakeSession(t *testing.T) {
	entered, cancelled := make(chan struct{}), make(chan struct{})
	release := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	var active, max, calls atomic.Int32
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" {
			n := active.Add(1)
			calls.Add(1)
			for {
				old := max.Load()
				if old >= n || max.CompareAndSwap(old, n) {
					break
				}
			}
			close(entered)
			cancelledContext := false
			defer func() {
				active.Add(-1)
				if cancelledContext {
					close(cancelled)
				}
			}()
			select {
			case <-r.Context().Done():
				cancelledContext = true
				return
			case <-release:
			}
		}
		w.WriteHeader(204)
	})
	p := runtimeHealthProfile(t, a)
	g, e := a.f.s.SetHealthSchedule(a.f.alice, "alpha", a.app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: a.app.Version})
	if e != nil {
		t.Fatal(e)
	}
	if e = a.f.db.Model(&healthDelegation{}).Where("id=?", g.Reference).Update("created_at", time.Now().UTC().Add(-2*healthInterval)).Error; e != nil {
		t.Fatal(e)
	}
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("real autonomous worker did not run the owned due delegation")
	}
	// A hung endpoint must not extend the lifetime of other pages.
	checkSharedExpiry(t, a.m)
	if active.Load() != 1 {
		t.Fatal("health request was no longer held at expiry")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if e = a.m.Close(ctx); e != nil {
		t.Fatal("worker did not cancel and join", e)
	}
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("target context not cancelled by stop")
	}
	if max.Load() != 1 || active.Load() != 0 || calls.Load() != 1 {
		t.Fatal("worker fanned out or retained network operation")
	}
	var count int64
	if e = a.f.db.Model(&HealthSample{}).Count(&count).Error; e != nil || count != 0 {
		t.Fatal("stopped unknown response stored as health", e)
	}
}

func TestHealthWorkerActualWSSRejectsLateDelegationABAAndConnectionNonce(t *testing.T) {
	for _, change := range []string{"delegation-aba", "connection-nonce"} {
		t.Run(change, func(t *testing.T) {
			entered, release := make(chan struct{}), make(chan struct{})
			var once sync.Once
			defer once.Do(func() { close(release) })
			a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/ready" {
					close(entered)
					select {
					case <-release:
					case <-r.Context().Done():
						return
					}
				}
				w.WriteHeader(204)
			})
			p := runtimeHealthProfile(t, a)
			g, e := a.f.s.SetHealthSchedule(a.f.alice, "alpha", a.app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: a.app.Version})
			if e != nil {
				t.Fatal(e)
			}
			type outcome struct {
				result HealthCheckResult
				err    error
			}
			done := make(chan outcome, 1)
			// Only the due clock is controlled. The target, original WSS, deadline and
			// final delegation/connection commit paths are actual Module code. The
			// future claim prevents the autonomous scanner duplicating this held run.
			go func() {
				r, e := a.m.runScheduledHealth(context.Background(), healthCandidate{ID: g.Reference, Version: g.Version}, time.Now().UTC().Add(2*healthInterval))
				done <- outcome{r, e}
			}()
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("scheduled target was not reached")
			}
			if change == "delegation-aba" {
				key := "tunnel.applications.health.schedule"
				for _, restore := range []bool{false, true} {
					if e := identitystore.Locked(context.Background(), a.f.db, func(tx *gorm.DB) error {
						if restore {
							if e := tx.Create(&identitystore.Permission{RoleID: a.f.roles["alpha"], RoleKind: "tenant", PermissionKey: key, DataRange: "own"}).Error; e != nil {
								return e
							}
						} else {
							if e := tx.Where("role_id=? AND permission_key=?", a.f.roles["alpha"], key).Delete(&identitystore.Permission{}).Error; e != nil {
								return e
							}
						}
						return tx.Table("starter_roles").Where("id=?", a.f.roles["alpha"]).Update("version", gorm.Expr("version+1")).Error
					}); e != nil {
						t.Fatal(e)
					}
				}
			} else {
				old, ok := a.m.devices.snapshot(a.agent.ID)
				if !ok {
					t.Fatal("missing actual connection")
				}
				a.cancel()
				select {
				case <-a.done:
				case <-time.After(5 * time.Second):
					t.Fatal("old Agent failed to join")
				}
				a.start(t)
				next, ok := a.m.devices.snapshot(a.agent.ID)
				if !ok || old.Binding.Nonce == next.Binding.Nonce {
					t.Fatal("real connection nonce was not replaced")
				}
			}
			once.Do(func() { close(release) })
			select {
			case got := <-done:
				if got.err == nil || got.result.Healthy != nil || got.result.HistoryStored {
					t.Fatal("late scheduled result published health")
				}
				if change == "delegation-aba" && !errors.Is(got.err, access.ErrForbidden) && !errors.Is(got.err, ErrConflict) {
					t.Fatal("unexpected authorization rejection", got.err)
				}
				if change == "connection-nonce" && !errors.Is(got.err, ErrAdmissionChanged) {
					t.Fatal("unexpected connection rejection", got.err)
				}
			case <-time.After(admissionWindow):
				t.Fatal("scheduled fence did not finish within original budget")
			}
			var count int64
			if e = a.f.db.Model(&HealthSample{}).Count(&count).Error; e != nil || count != 0 {
				t.Fatal("late scheduled result wrote history", e)
			}
		})
	}
}

func TestHealthWorkerCandidatePageIsBoundedAndStable(t *testing.T) {
	f, app, p := configuredHealth(t)
	g, e := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
	if e != nil {
		t.Fatal(e)
	}
	var grant healthDelegation
	if e = f.db.Where("id=?", g.Reference).Take(&grant).Error; e != nil {
		t.Fatal(e)
	}
	if e = f.db.Where("application_id=?", app.ID).Take(&p).Error; e != nil {
		t.Fatal(e)
	}
	// Synthetic owned SQLite rows test actual bounded SQL, not HTTP permission
	// or execution. Every reference retains the same qualified parent ancestry.
	for n := 0; n < 100; n++ {
		a := app
		a.ID = uuid.NewString()
		a.PublicHostname = a.ID + ".example"
		a.PublicHost = a.PublicHostname
		if e = f.db.Create(&a).Error; e != nil {
			t.Fatal(e)
		}
		profile := p
		profile.ApplicationID = a.ID
		if e = f.db.Create(&profile).Error; e != nil {
			t.Fatal(e)
		}
		ref := grant
		ref.ID = uuid.NewString()
		ref.ApplicationID = a.ID
		if e = f.db.Create(&ref).Error; e != nil {
			t.Fatal(e)
		}
	}
	first, e := f.s.healthCandidates(context.Background(), "")
	if e != nil || len(first) != 100 {
		t.Fatal("candidate page exceeded/missed fixed bound", len(first), e)
	}
	for n := 1; n < len(first); n++ {
		if first[n-1].ID >= first[n].ID {
			t.Fatal("cursor order unstable")
		}
	}
	last, e := f.s.healthCandidates(context.Background(), first[len(first)-1].ID)
	if e != nil || len(last) != 1 || last[0].ID <= first[len(first)-1].ID {
		t.Fatal("cursor lost later candidate", e)
	}
	end, e := f.s.healthCandidates(context.Background(), last[0].ID)
	if e != nil || len(end) != 0 {
		t.Fatal("cursor did not reach bounded end", e)
	}
}

func TestHealthWorkerDeferredRunRetainsPreviousSampleAsTimestampedHistory(t *testing.T) {
	f, app, p := configuredHealth(t)
	g, e := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
	if e != nil {
		t.Fatal(e)
	}
	observed := time.Now().UTC().Add(-time.Hour).Truncate(time.Millisecond)
	if e = f.db.Model(&healthDelegation{}).Where("id=?", g.Reference).Updates(map[string]any{"created_at": observed, "last_sample_at": observed, "last_history_stored": true}).Error; e != nil {
		t.Fatal(e)
	}
	start, e := f.s.captureScheduledHealth(context.Background(), g.Reference)
	if e != nil {
		t.Fatal(e)
	}
	if ok, e := f.s.claimHealthRun(context.Background(), start, time.Now().UTC()); e != nil || !ok {
		t.Fatal(e)
	}
	if e = f.s.finishHealthRun(context.Background(), start, HealthCheckResult{State: "deferred", HealthSample: HealthSample{Code: "agent_offline"}}, nil); e != nil {
		t.Fatal(e)
	}
	result, e := f.s.HealthSchedule(f.alice, "alpha", app.ID)
	if e != nil || result.LastRunState != "deferred" || result.LastSampleAt == nil || !result.LastSampleAt.Equal(observed) || result.LastHistoryStored == nil || !*result.LastHistoryStored {
		t.Fatal("deferred execution erased actual prior sample history", e)
	}
}

func TestHealthScheduleMutationReportsGrantNotActualExecution(t *testing.T) {
	f, app, p := configuredHealth(t)
	result, e := f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: true, ProfileVersion: p.Version, ApplicationVersion: app.Version})
	if e != nil || result.LastRunState != "never" || result.LastRunAt != nil || result.LastSampleAt != nil || result.LastHistoryStored != nil || result.NextEligibleAt == nil {
		t.Fatal("schedule POST implied a run or omitted the explicit initial state", e)
	}
	result, e = f.s.SetHealthSchedule(f.alice, "alpha", app.ID, HealthScheduleInput{Enabled: false, ProfileVersion: result.ProfileVersion, ApplicationVersion: app.Version})
	if e != nil || result.State != "revoked" || result.LastRunState != "never" || result.NextEligibleAt != nil {
		t.Fatal("disable invented a future execution", e)
	}
}
