package tunnel

import (
	"context"
	"errors"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XUJiahua/starter/server/internal/starter/identity"
)

type hostileDiagnosticError struct{}

func (hostileDiagnosticError) Error() string               { return "never-report-one-time-secret" }
func (hostileDiagnosticError) SQLState() string            { return "never-report-one-time-secret" }
func (hostileDiagnosticError) GatewayFailureClass() string { return "never-report-one-time-secret" }

func TestAuthorizationDiagnosticRejectsUnboundedPeerErrorText(t *testing.T) {
	var event ModuleEvent
	m := &Module{options: ModuleOptions{Observe: func(e ModuleEvent) { event = e }}}
	w := httptest.NewRecorder()
	w.Header().Set("X-Starter-Tunnel-Request-ID", "owned-correlation")
	err := authorizationError(context.Background(), "control_session", AuthorizationTimings{}, hostileDiagnosticError{})
	m.gatewayReject(w, err, "initial_authorization")
	if w.Code != 503 || w.Header().Get("X-Starter-Tunnel-Stage") != "initial_authorization.control_session" || event.RequestID != "owned-correlation" || event.ContextState != "active" {
		t.Fatal("bounded diagnostic identity lost")
	}
	if strings.Contains(w.Body.String()+event.Reason+w.Header().Get("X-Starter-Tunnel-Error"), "never-report") {
		t.Fatal("untrusted error detail leaked")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	e := authorizationError(ctx, "reference", AuthorizationTimings{}, context.Canceled).(*authorizationFailure)
	if e.contextState != "cancelled" || !errors.Is(e, context.Canceled) {
		t.Fatal("context category or original cancellation lost")
	}
}

func TestAuthorizationDiagnosticSubstageUsesActualGatewayDatabase(t *testing.T) {
	for _, phase := range []string{"reference", "control_session", "decision"} {
		t.Run(phase, func(t *testing.T) {
			f := setupService(t)
			site := createSite(t, f, f.alice, "alpha")
			app := createApp(t, f, f.alice, site, "edge.example")
			launch, err := f.s.Launch(f.alice, "alpha", app.ID, app.Version, fixtureReference())
			if err != nil {
				t.Fatal(err)
			}
			token, err := f.s.ConsumeEntry(f.alice, launchToken(t, launch), "edge.example")
			if err != nil {
				t.Fatal(err)
			}
			calls := 0
			m := &Module{service: f.s, options: ModuleOptions{Verify: func(context.Context, SessionReference) (identity.Principal, error) {
				calls++
				if phase == "control_session" {
					return identity.Principal{}, hostileDiagnosticError{}
				}
				f.removePermission(t, "tunnel.applications.connect")
				return identity.FromContext(f.alice)
			}}}
			host := "edge.example"
			if phase == "reference" {
				host = "other.example"
			}
			_, _, err = m.authenticateGateway(context.Background(), token, host)
			var failure *authorizationFailure
			if !errors.As(err, &failure) || failure.phase != phase || (phase == "reference" && calls != 0) || (phase != "reference" && calls != 1) {
				t.Fatal("failure substage did not follow real DB/reference/identity boundary")
			}
		})
	}
}
