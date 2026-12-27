package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"gorm.io/gorm"
)

func TestModuleHealthActualWSSClassifiesHTTPSeparatelyFromReachability(t *testing.T) {
	for _, status := range []int{204, 503, 401} {
		t.Run(strconv.Itoa(status), func(t *testing.T) {
			var calls atomic.Int32
			method := http.MethodHead
			if status == 503 {
				method = http.MethodGet
			}
			a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path == "/ready" {
					calls.Add(1)
					if r.Method != method || r.URL.RawQuery != "" || r.Header.Get("Authorization") != "" || r.Header.Get("Cookie") != "" || r.Header.Get("X-Token") != "" {
						t.Error("health request changed finite method/path or forwarded identity")
					}
					w.WriteHeader(status)
					return
				}
				w.WriteHeader(200)
			})
			p, err := a.f.s.ConfigureHealth(a.f.alice, "alpha", a.app.ID, HealthProfileInput{Enabled: true, Method: method, Path: "/ready", ApplicationVersion: a.app.Version})
			if err != nil {
				t.Fatal(err)
			}
			a.start(t)
			approved, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
			if err != nil || approved.State != "admitted" {
				t.Fatal("real reachability approval prerequisite failed", err)
			}
			result, err := a.m.checkApplicationHealth(a.f.alice, "alpha", a.app.ID, HealthCheckInput{p.Version, a.app.RoutingRevision})
			if err != nil || result.State != "complete" || !result.Online || !result.Reachable || result.Healthy == nil || *result.Healthy != (status == 204) || result.HTTPStatus != status || !result.HistoryStored || calls.Load() != 1 {
				t.Fatalf("actual WSS health capability missing: state=%s status=%d healthy=%v stored=%t calls=%d error=%v", result.State, result.HTTPStatus, result.Healthy, result.HistoryStored, calls.Load(), err)
			}
			rows, err := a.f.s.HealthHistory(a.f.alice, "alpha", a.app.ID, time.Hour, 20, 0)
			if err != nil || len(rows) != 1 || rows[0].Healthy == nil || *rows[0].Healthy != (status == 204) || rows[0].HTTPStatus != status {
				t.Fatal("actual observation was not preserved in history", err)
			}
		})
	}
}

func runtimeHealthProfile(t *testing.T, a *agentRuntimeFixture) HealthProfile {
	t.Helper()
	p, err := a.f.s.ConfigureHealth(a.f.alice, "alpha", a.app.ID, HealthProfileInput{Enabled: true, Method: "GET", Path: "/ready", ApplicationVersion: a.app.Version})
	if err != nil {
		t.Fatal(err)
	}
	a.start(t)
	approved, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if err != nil || approved.State != "admitted" {
		t.Fatal("real WSS admission prerequisite failed", err)
	}
	return p
}

func TestModuleHealthActualWSSLateResponsesCannotCrossSafetyOrAuthorityChange(t *testing.T) {
	for _, change := range []string{"profile", "nonce", "generation", "withdrawal", "role-aba"} {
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
			type outcome struct {
				result HealthCheckResult
				err    error
			}
			done := make(chan outcome, 1)
			go func() {
				r, e := a.m.checkApplicationHealth(a.f.alice, "alpha", a.app.ID, HealthCheckInput{p.Version, a.app.RoutingRevision})
				done <- outcome{r, e}
			}()
			select {
			case <-entered:
			case <-time.After(time.Second):
				t.Fatal("original health target did not receive the bounded real request")
			}
			want := ErrAdmissionChanged
			var applyDelayed func()
			t.Cleanup(func() {
				if applyDelayed != nil {
					applyDelayed()
				}
			})
			switch change {
			case "profile":
				_, err := a.f.s.ConfigureHealth(a.f.alice, "alpha", a.app.ID, HealthProfileInput{Enabled: true, Path: "/other", Version: p.Version, ApplicationVersion: a.app.Version})
				if err != nil {
					t.Fatal(err)
				}
				want = ErrConflict
			case "nonce":
				old, ok := a.m.devices.snapshot(a.agent.ID)
				if !ok {
					t.Fatal("owned connection missing")
				}
				// Replace the actual client using the original startup helper,
				// rather than racing its intentional reconnect backoff against
				// an invented one-second readiness promise. No credential rotate.
				a.cancel()
				select {
				case <-a.done:
				case <-time.After(5 * time.Second):
					t.Fatal("owned old Agent did not join")
				}
				a.start(t)
				if now, ok := a.m.devices.snapshot(a.agent.ID); !ok || now.Binding.Nonce == old.Binding.Nonce {
					t.Fatal("new real WSS reused old nonce")
				}
			case "generation":
				if _, err := a.f.s.RotateAgent(a.f.alice, "alpha", a.agent.ID, a.agent.Version); err != nil {
					t.Fatal(err)
				}
			case "withdrawal":
				original := a.f.s.options.OnChange
				var delayed Change
				before, _ := a.m.devices.snapshot(a.agent.ID)
				a.f.s.options.OnChange = func(change Change) { delayed = change }
				err := a.m.unapproveAgent(a.f.alice, "alpha", a.agent.ID, 1)
				a.f.s.options.OnChange = original
				if err != nil {
					t.Fatal(err)
				}
				if current, ok := a.m.devices.snapshot(a.agent.ID); !ok || current != before {
					t.Fatal("withdrawal test did not hold post-commit memory invalidation")
				}
				applyDelayed = func() { original(delayed) }
			case "role-aba":
				key := "tunnel.applications.health.check"
				if err := identitystore.Locked(context.Background(), a.f.db, func(tx *gorm.DB) error {
					if e := tx.Where("role_id=? AND permission_key=?", a.f.roles["alpha"], key).Delete(&identitystore.Permission{}).Error; e != nil {
						return e
					}
					return tx.Table("starter_roles").Where("id=?", a.f.roles["alpha"]).Update("version", gorm.Expr("version+1")).Error
				}); err != nil {
					t.Fatal(err)
				}
				if err := identitystore.Locked(context.Background(), a.f.db, func(tx *gorm.DB) error {
					if e := tx.Create(&identitystore.Permission{RoleID: a.f.roles["alpha"], RoleKind: "tenant", PermissionKey: key, DataRange: "own"}).Error; e != nil {
						return e
					}
					return tx.Table("starter_roles").Where("id=?", a.f.roles["alpha"]).Update("version", gorm.Expr("version+1")).Error
				}); err != nil {
					t.Fatal(err)
				}
				want = ErrConflict
			}
			once.Do(func() { close(release) })
			select {
			case outcome := <-done:
				if !errors.Is(outcome.err, want) || outcome.result.Healthy != nil || outcome.result.HistoryStored {
					t.Fatalf("late %s result escaped original fence: %v", change, outcome.err)
				}
			case <-time.After(admissionWindow):
				t.Fatal("original bounded health operation did not finish")
			}
			var count int64
			if err := a.f.db.Model(&HealthSample{}).Count(&count).Error; err != nil || count != 0 {
				t.Fatal("late response wrote history", count, err)
			}
			if applyDelayed != nil {
				applyDelayed()
				applyDelayed = nil
			}
		})
	}
}

func TestModuleHealthAgentReadFailureIsUnknownNotOffline(t *testing.T) {
	var calls atomic.Int32
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" {
			calls.Add(1)
		}
		w.WriteHeader(204)
	})
	p := runtimeHealthProfile(t, a)
	const hook = "health-agent-read-unavailable"
	if err := a.f.db.Callback().Query().Before("gorm:query").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == "starter_tunnel_agents" {
			tx.AddError(errors.New("synthetic identity store read failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.f.db.Callback().Query().Remove(hook) })
	result, err := a.m.checkApplicationHealth(a.f.alice, "alpha", a.app.ID, HealthCheckInput{p.Version, a.app.RoutingRevision})
	if !errors.Is(err, identitystore.ErrUnavailable) || result.Code != "" || result.Healthy != nil || result.HistoryStored || calls.Load() != 0 {
		t.Fatal("DB uncertainty became an offline/healthy observation", err)
	}
}

func TestModuleHealthActualWSSStorageFailurePreservesActualObservation(t *testing.T) {
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) })
	p := runtimeHealthProfile(t, a)
	const hook = "actual-health-insert-fault"
	if err := a.f.db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == (HealthSample{}).TableName() {
			tx.AddError(errors.New("synthetic storage unavailable"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.f.db.Callback().Create().Remove(hook) })
	result, err := a.m.checkApplicationHealth(a.f.alice, "alpha", a.app.ID, HealthCheckInput{p.Version, a.app.RoutingRevision})
	if err != nil || !result.Reachable || result.Healthy == nil || !*result.Healthy || result.HTTPStatus != 204 || result.HistoryStored || result.HistoryCode != "unavailable" {
		t.Fatal("storage failure changed actual network observation", err)
	}
	var count int64
	if err = a.f.db.Model(&HealthSample{}).Count(&count).Error; err != nil || count != 0 {
		t.Fatal("failed history write survived", err)
	}
}

func TestModuleHealthActualWSSUsesVerifiedTargetTLSAndNeverFollowsRedirect(t *testing.T) {
	var ready, redirected atomic.Int32
	upstream := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" {
			ready.Add(1)
			w.Header().Set("Location", "/must-not-follow")
			w.WriteHeader(302)
			return
		}
		if r.URL.Path == "/must-not-follow" {
			redirected.Add(1)
		}
		w.WriteHeader(200)
	}))
	defer upstream.Close()
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	_, port, _ := net.SplitHostPort(upstream.Listener.Addr().String())
	n, _ := strconv.Atoi(port)
	a.cfg.Rules[0].Ports = append(a.cfg.Rules[0].Ports, n)
	roots := x509.NewCertPool()
	roots.AddCert(upstream.Certificate())
	testUpstreamRoots = roots
	t.Cleanup(func() { testUpstreamRoots = nil })
	var err error
	a.app, err = a.f.s.UpdateApplication(a.f.alice, "alpha", a.app.ID, ApplicationInput{Title: a.app.Title, Enabled: true, PublicHost: a.app.PublicHost, TargetURL: upstream.URL}, a.app.Version)
	if err != nil {
		t.Fatal(err)
	}
	p := runtimeHealthProfile(t, a)
	result, err := a.m.checkApplicationHealth(a.f.alice, "alpha", a.app.ID, HealthCheckInput{p.Version, a.app.RoutingRevision})
	if err != nil || result.HTTPStatus != 302 || result.Healthy == nil || !*result.Healthy || ready.Load() != 1 || redirected.Load() != 0 {
		t.Fatal("TLS health redirected or rejected trusted target", err)
	}
}

func TestModuleHealthActualWSSRejectsChangedUntrustedTargetCertificate(t *testing.T) {
	certificate, _, roots := moduleCertificate(t)
	replacement, _, _ := moduleCertificate(t)
	var selected atomic.Pointer[tls.Certificate]
	selected.Store(&certificate)
	var replacementServed atomic.Bool
	var ready atomic.Int32
	upstream := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" {
			ready.Add(1)
		}
		w.WriteHeader(204)
	}))
	// IP literals correctly omit SNI. GetCertificate may not be called in
	// that case when Certificates is nonempty; select at the real handshake
	// boundary without changing the production CA/name checks.
	upstream.TLS = &tls.Config{MinVersion: tls.VersionTLS12, GetConfigForClient: func(*tls.ClientHelloInfo) (*tls.Config, error) {
		current := selected.Load()
		if current == &replacement {
			replacementServed.Store(true)
		}
		return &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{*current}}, nil
	}}
	upstream.StartTLS()
	defer upstream.Close()
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	_, port, _ := net.SplitHostPort(upstream.Listener.Addr().String())
	n, _ := strconv.Atoi(port)
	a.cfg.Rules[0].Ports = append(a.cfg.Rules[0].Ports, n)
	testUpstreamRoots = roots
	t.Cleanup(func() { testUpstreamRoots = nil })
	var err error
	a.app, err = a.f.s.UpdateApplication(a.f.alice, "alpha", a.app.ID, ApplicationInput{Title: a.app.Title, Enabled: true, PublicHost: a.app.PublicHost, TargetURL: upstream.URL}, a.app.Version)
	if err != nil {
		t.Fatal(err)
	}
	p := runtimeHealthProfile(t, a)
	selected.Store(&replacement)
	result, err := a.m.checkApplicationHealth(a.f.alice, "alpha", a.app.ID, HealthCheckInput{p.Version, a.app.RoutingRevision})
	if err != nil || !replacementServed.Load() || !result.Online || result.Reachable || result.Healthy != nil || result.HTTPStatus != 0 || result.Code != "target_tls_rejected" || result.Stage != "target_tls" || !result.HistoryStored || ready.Load() != 0 {
		t.Fatal("health bypassed actual target CA/SNI validation or called offline", err)
	}
}

func TestModuleHealthActualACLRestartStaysPendingAndCannotRunBusinessHealth(t *testing.T) {
	var ready atomic.Int32
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/ready" {
			ready.Add(1)
		}
		w.WriteHeader(204)
	})
	p := runtimeHealthProfile(t, a)
	a.cancel()
	select {
	case <-a.done:
	case <-time.After(5 * time.Second):
		t.Fatal("owned old Agent did not join")
	}
	a.cfg.Rules[0].CIDR = "192.0.2.0/24"
	a.start(t)
	result, err := a.m.checkApplicationHealth(a.f.alice, "alpha", a.app.ID, HealthCheckInput{p.Version, a.app.RoutingRevision})
	if err != nil || result.State != "deferred" || result.Code != "admission_required" || !result.Online || result.Healthy != nil || result.HistoryStored || ready.Load() != 0 {
		t.Fatal("pending ACL reconfiguration bypassed health admission", err)
	}
	binding, ok := a.m.devices.snapshot(a.agent.ID)
	if !ok {
		t.Fatal("new management connection missing")
	}
	ctx, cancel := context.WithTimeout(context.Background(), admissionWindow)
	defer cancel()
	code, stage, status := a.m.checkHealthTarget(ctx, binding.Binding, a.app, p)
	if code != "target_http_unavailable" || stage != "target_http" || status != 0 || ready.Load() != 0 {
		t.Fatal("private bounded WSS transport bypassed local ACL")
	}
}
