package runtime

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"sync"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identityadmin"
	"github.com/XUJiahua/starter/server/internal/starter/routecontract"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel"
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"github.com/gin-gonic/gin"
)

// errTunnelStopped is returned once the process is shutting down; the switch
// never starts a new module after Drain.
var errTunnelStopped = errors.New("tunnel switch stopped")

// tunnelInstance is the current enabled module and its request entry points.
type tunnelInstance struct {
	module *tunnel.Module
	host   http.Handler
	routes map[string]gin.HandlerFunc
}

// tunnelSwitch owns the optional online-toggled tunnel. While disabled it holds
// no module, so no worker, broker, lease or agent connection exists. Enabling
// builds a fresh module; disabling drains and closes it. A module is single-use.
type tunnelSwitch struct {
	owner        *gatewayOwner
	build        func(int64, bool) (*tunnel.Module, error)
	console      http.Handler
	noAgentBuild bool
	consoleHost  string
	consoleURL   string
	checker      tunneldomain.Checker

	change  sync.Mutex // serializes enable/disable decisions end to end
	mu      sync.RWMutex
	current *tunnelInstance
	stopped bool
}

func newTunnelSwitch(build func(int64, bool) (*tunnel.Module, error), console *url.URL) *tunnelSwitch {
	return &tunnelSwitch{build: build, consoleHost: console.Host, consoleURL: console.String()}
}

func (s *tunnelSwitch) instance() *tunnelInstance {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.current
}

// Module returns the enabled module or nil.
func (s *tunnelSwitch) Module() *tunnel.Module {
	if i := s.instance(); i != nil {
		return i.module
	}
	return nil
}

func (s *tunnelSwitch) Enabled() bool { return s.instance() != nil }

// prepare builds a module and its handlers without publishing it.
func (s *tunnelSwitch) prepare(version int64, managementOnly bool) (*tunnelInstance, error) {
	m, err := s.build(version, managementOnly)
	if err != nil {
		return nil, err
	}
	host, err := m.Handler(s.console)
	if err != nil {
		closeModule(m)
		return nil, err
	}
	routes := map[string]gin.HandlerFunc{}
	for _, r := range m.ManagementRoutes() {
		routes[r.Method+" "+r.Path] = r.Handler
	}
	return &tunnelInstance{module: m, host: host, routes: routes}, nil
}

func (s *tunnelSwitch) publish(i *tunnelInstance) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.stopped {
		return errTunnelStopped
	}
	i.module.Start()
	if err := s.owner.announce(true); err != nil {
		return err
	}
	s.current = i
	return nil
}

// withdraw unpublishes the current module and returns it for closing.
func (s *tunnelSwitch) withdraw() *tunnelInstance {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.current
	s.current = nil
	if i != nil {
		_ = s.owner.announce(false)
	}
	return i
}

func closeModule(m *tunnel.Module) error {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return m.Close(ctx)
}

// Apply runs one decision: commit persists it. Enabling prepares the module
// before commit so a failed build never records "enabled"; disabling withdraws
// only after commit and then drops every agent and gateway connection.
func (s *tunnelSwitch) Apply(in identityadmin.ModuleStateInput, commit func() error) error {
	s.change.Lock()
	defer s.change.Unlock()
	// The request may have passed authentication before Drain, then queued
	// behind another switch. Reject it before preparing or persisting anything.
	s.mu.RLock()
	stopped := s.stopped
	s.mu.RUnlock()
	if stopped {
		return errTunnelStopped
	}
	if s.owner != nil {
		select {
		case <-s.owner.lost:
			return errGatewayOwner
		default:
		}
	}
	if in.Enabled {
		if s.Enabled() {
			return commit()
		}
		i, err := s.prepare(in.Version, in.ManagementOnly)
		if err != nil {
			return err
		}
		if err = commit(); err != nil {
			closeModule(i.module)
			return err
		}
		if err = s.publish(i); err != nil {
			closeModule(i.module)
			return err
		}
		return nil
	}
	if err := commit(); err != nil {
		return err
	}
	if i := s.withdraw(); i != nil {
		return closeModule(i.module)
	}
	return nil
}

// Restore applies the persisted state at startup without a new audit event.
func (s *tunnelSwitch) Restore(state identityadmin.ModuleState) error {
	return s.Apply(identityadmin.ModuleStateInput{Enabled: true, Version: state.Version, ManagementOnly: state.ManagementOnly}, func() error { return nil })
}

// Handler routes machine and application-host traffic to the current module.
// While disabled, application hosts and machine endpoints answer 404 and the
// console is served directly.
func (s *tunnelSwitch) Handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if i := s.instance(); i != nil {
			i.host.ServeHTTP(w, r)
			return
		}
		if s.checker.Respond(w, r) {
			return
		}
		if r.Host != s.consoleHost {
			http.NotFound(w, r)
			return
		}
		s.console.ServeHTTP(w, r)
	})
}

// Routes returns management route shapes whose handlers dispatch to the current
// module, answering 404 while the tunnel is disabled.
func (s *tunnelSwitch) Routes() []routecontract.Route {
	shapes := tunnel.RouteShapes()
	out := make([]routecontract.Route, 0, len(shapes))
	for _, shape := range shapes {
		key := shape.Method + " " + shape.Path
		out = append(out, routecontract.Route{Method: shape.Method, Path: shape.Path, Handler: func(c *gin.Context) {
			i := s.instance()
			if i == nil {
				c.AbortWithStatusJSON(http.StatusNotFound, gin.H{"code": 404, "msg": "module disabled"})
				return
			}
			handler, ok := i.routes[key]
			if !ok {
				c.AbortWithStatus(http.StatusNotFound)
				return
			}
			handler(c)
		}})
	}
	return out
}

// RevokeSource forwards logout revocation to the current module; with no
// module there is no gateway session to revoke.
func (s *tunnelSwitch) RevokeSource(kind, reference string) error {
	if m := s.Module(); m != nil {
		return m.RevokeSource(kind, reference)
	}
	return nil
}

func (s *tunnelSwitch) Drain() {
	s.mu.Lock()
	s.stopped = true
	i := s.current
	s.mu.Unlock()
	if i != nil {
		i.module.Drain()
	}
}

func (s *tunnelSwitch) Close(ctx context.Context) error {
	s.Drain()
	if i := s.withdraw(); i != nil {
		return i.module.Close(ctx)
	}
	return nil
}

// runtimeModules adapts the switch to platform module governance. Without an
// online-toggle deployment no module is available.
type runtimeModules struct{ toggle *tunnelSwitch }

func (m runtimeModules) Available(id string) bool { return id == "tunnel" && m.toggle != nil }
func (m runtimeModules) Tunnel() (string, *tunneldomain.Checker, bool) {
	if m.toggle == nil {
		return "", nil, false
	}
	return m.toggle.consoleURL, &m.toggle.checker, m.toggle.Enabled()
}
func (m runtimeModules) NoAgentBuild() bool { return m.toggle != nil && m.toggle.noAgentBuild }
func (m runtimeModules) Apply(id string, in identityadmin.ModuleStateInput, commit func() error) error {
	if !m.Available(id) {
		return access.Because("module_unavailable", access.ErrConflict)
	}
	err := m.toggle.Apply(in, commit)
	if err != nil && in.Enabled && !isGovernanceError(err) {
		return access.Because("module_start_failed", err)
	}
	return err
}

func isGovernanceError(err error) bool {
	return errors.Is(err, access.ErrForbidden) || errors.Is(err, access.ErrInvalid) || errors.Is(err, access.ErrConflict) || errors.Is(err, access.ErrNotFound)
}
