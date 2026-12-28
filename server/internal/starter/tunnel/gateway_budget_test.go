package tunnel

import (
	"context"
	"errors"
	"net/http"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identity"
)

// The actual gateway invokes two live checks around its watcher registration.
// Each individually fits the lease's two seconds, while their sum exceeds the
// legacy admission budget. The target uses real enrollment, ACL and WSS sockets.
func TestGatewayAdmissionBudgetActualWSS(t *testing.T) {
	for _, tc := range []struct {
		name        string
		ms          int
		denyFence   bool
		want        int
		slowInitial bool
	}{
		{"legacy-default", 0, false, 503, false},
		{"explicit-default", 2000, false, 503, false},
		{"operator-five-seconds", 5000, false, 200, false},
		{"operator-budget-does-not-authorize-fence", 5000, true, 401, false},
		{"operator-budget-retains-two-second-initial-check", 5000, false, 503, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var armed atomic.Bool
			var checks, forwarded atomic.Int32
			a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) {
				if armed.Load() {
					forwarded.Add(1)
				}
				w.WriteHeader(200)
			}, testConnectionHello().Info, true, nil, func(o *ModuleOptions) {
				o.GatewayAdmissionMilliseconds = tc.ms
				verify := o.Verify
				o.Verify = func(ctx context.Context, ref SessionReference) (identity.Principal, error) {
					if armed.Load() {
						n := checks.Add(1)
						delay := 1100 * time.Millisecond
						if tc.slowInitial && n == 1 {
							delay = 2500 * time.Millisecond
						}
						timer := time.NewTimer(delay)
						defer timer.Stop()
						select {
						case <-ctx.Done():
							return identity.Principal{}, ctx.Err()
						case <-timer.C:
						}
						if tc.denyFence && n == 2 {
							return identity.Principal{}, ErrGatewayAuthentication
						}
					}
					return verify(ctx, ref)
				}
			})
			a.start(t)
			approved, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
			if err != nil || approved.State != "admitted" {
				t.Fatal("actual approval failed", err)
			}
			cookie := a.gatewayCookie(t)
			a.client.Timeout = 8 * time.Second // observe the new <=5s server envelope
			armed.Store(true)
			if got := a.get(t, cookie); got != tc.want {
				t.Fatalf("gateway response=%d want=%d", got, tc.want)
			}
			// The proxy can flush a bodyless 200 before the handler returns
			// its credit. Join HTTP handlers without draining the module or
			// closing the hijacked WSS connection.
			ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
			defer cancel()
			if err := a.control.Config.Shutdown(ctx); err != nil {
				t.Fatal("gateway handler did not finish", err)
			}
			wantChecks := int32(2)
			if tc.slowInitial {
				wantChecks = 1
			}
			if checks.Load() != wantChecks {
				t.Fatalf("expected both live checks, got %d", checks.Load())
			}
			want := int32(0)
			if tc.want == 200 {
				want = 1
			}
			if forwarded.Load() != want {
				t.Fatal("request reached target without the complete live fence")
			}
			if streams, pending := len(a.m.streams), len(a.m.pending); streams != 0 || pending != 0 {
				t.Fatalf("gateway admission credit retained: streams=%d pending=%d", streams, pending)
			}
		})
	}
}

func TestGatewayAdmissionBudgetDrainJoinsHeldFence(t *testing.T) {
	var armed atomic.Bool
	var checks, active, forwarded atomic.Int32
	fenced := make(chan struct{})
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		if armed.Load() {
			forwarded.Add(1)
		}
		w.WriteHeader(200)
	}, testConnectionHello().Info, true, nil, func(o *ModuleOptions) {
		o.GatewayAdmissionMilliseconds = 5000
		verify := o.Verify
		o.Verify = func(ctx context.Context, ref SessionReference) (identity.Principal, error) {
			if !armed.Load() {
				return verify(ctx, ref)
			}
			active.Add(1)
			defer active.Add(-1)
			if checks.Add(1) == 2 {
				close(fenced)
				<-ctx.Done()
				return identity.Principal{}, ctx.Err()
			}
			return verify(ctx, ref)
		}
	})
	a.start(t)
	approved, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if err != nil || approved.State != "admitted" {
		t.Fatal("actual approval failed", err)
	}
	cookie := a.gatewayCookie(t)
	a.client.Timeout = 8 * time.Second
	armed.Store(true)
	request, _ := http.NewRequest("GET", "https://"+a.app.PublicHost+"/", nil)
	request.AddCookie(cookie)
	done := make(chan bool, 1)
	go func() {
		response, err := a.client.Do(request)
		rejected := err != nil
		if response != nil {
			rejected = response.StatusCode >= 400
			response.Body.Close()
		}
		done <- rejected
	}()
	select {
	case <-fenced:
	case <-time.After(3 * time.Second):
		t.Fatal("real gateway fence not reached")
	}
	stop, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := a.m.Close(stop); err != nil {
		t.Fatal("configured gateway did not drain", err)
	}
	select {
	case rejected := <-done:
		if !rejected {
			t.Fatal("drained request forwarded")
		}
	case <-time.After(time.Second):
		t.Fatal("owned frontend did not join")
	}
	if active.Load() != 0 || forwarded.Load() != 0 || len(a.m.streams) != 0 || len(a.m.pending) != 0 {
		t.Fatal("drain retained operation or credit")
	}
}

func TestGatewayAdmissionBudgetRenewalOverlapsFenceFailClosed(t *testing.T) {
	var armed atomic.Bool
	var checks, active, forwarded atomic.Int32
	fence := make(chan struct{})
	renewed := make(chan struct{})
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) {
		if armed.Load() {
			forwarded.Add(1)
		}
		w.WriteHeader(200)
	}, testConnectionHello().Info, true, nil, func(o *ModuleOptions) {
		o.GatewayAdmissionMilliseconds = 5000
		verify := o.Verify
		o.Verify = func(ctx context.Context, ref SessionReference) (identity.Principal, error) {
			if !armed.Load() {
				return verify(ctx, ref)
			}
			active.Add(1)
			defer active.Add(-1)
			switch checks.Add(1) {
			case 1:
				return verify(ctx, ref)
			case 2:
				close(fence)
				<-ctx.Done()
				return identity.Principal{}, ctx.Err()
			case 3:
				close(renewed)
				return identity.Principal{}, ErrGatewayAuthentication
			default:
				return identity.Principal{}, ErrGatewayAuthentication
			}
		}
	})
	a.start(t)
	approved, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if err != nil || approved.State != "admitted" {
		t.Fatal("actual approval failed", err)
	}
	cookie := a.gatewayCookie(t)
	a.client.Timeout = 8 * time.Second
	armed.Store(true)
	if got := a.get(t, cookie); got < 400 {
		t.Fatal("failed renewal allowed forwarding")
	}
	select {
	case <-fence:
	default:
		t.Fatal("fence not reached")
	}
	select {
	case <-renewed:
	default:
		t.Fatal("renewal did not overlap the held fence")
	}
	if active.Load() != 0 || forwarded.Load() != 0 || len(a.m.streams) != 0 || len(a.m.pending) != 0 {
		t.Fatal("failed renewal retained work or forwarded")
	}
}

func TestGatewayAdmissionBudgetOptionsClosed(t *testing.T) {
	base := ModuleOptions{ConsoleURL: "https://control.example", CatalogHosts: []string{"app.example"}, Capture: func(context.Context, *http.Request) (SessionReference, error) { return SessionReference{}, nil }, Verify: func(context.Context, SessionReference) (identity.Principal, error) { return identity.Principal{}, nil }}
	for _, ms := range []int{-1, 1, 1999, 5001, 1000000} {
		o := base
		o.GatewayAdmissionMilliseconds = ms
		if !errors.Is(ValidateModuleOptions(o), ErrInvalid) {
			t.Fatalf("invalid deployment budget accepted: %d", ms)
		}
	}
	for _, ms := range []int{0, 2000, 2500, 5000} {
		o := base
		o.GatewayAdmissionMilliseconds = ms
		if err := ValidateModuleOptions(o); err != nil {
			t.Fatal("valid deployment budget rejected", ms, err)
		}
	}
}
