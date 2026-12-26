package tunnel

import (
	"context"
	"crypto/x509"
	"encoding/json"
	"errors"
	"github.com/XUJiahua/starter/server/internal/starter/tunneldomain"
	"io"
	"maps"
	"net"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/httpinput"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/requestmeta"
	"github.com/XUJiahua/starter/server/internal/starter/routecontract"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/transportevent"
	"github.com/google/uuid"
	"github.com/rancher/remotedialer"
	"gorm.io/gorm"
)

type ModuleEvent struct {
	At                               time.Time
	Kind, Reason, AgentID, RequestID string
	Generation                       int64
	Connection                       uint64
	ContextState                     string
	ProxyErrorClass                  string
	RequestContextState              string
	RootContextState                 string
	LeaseState, LeaseReason          string
	TransportOperation               string
	SessionContextState              string
	StreamContextState               string
	ConnectionErrorClass             string
	UpstreamDialState                string
	UpstreamFirstReadErrorClass      string
	UpstreamFirstWriteErrorClass     string
	UpstreamFirstIOOperation         string
	UpstreamLocalCloseState          string
	Authorization                    AuthorizationTimings
	ProviderStatus                   int
	ProviderProtocolCode             uint32
	ProviderProtocol                 string
	ProviderReused, ProviderIdle     bool
	ProviderConnections              int32
}

// testUpstreamRoots is nil in production: HTTPS targets are verified against
// the operating system trust store. Starter has no CA file setting; only tests set it.
var testUpstreamRoots *x509.CertPool

type ModuleOptions struct {
	Suffix                       string
	ManagementOnly               bool
	GatewayAdmissionMilliseconds int
	SharedEntryDigests           map[string]string
	SharedExampleHash            string
	Build                        agentmeta.Info
	AgentBundle                  *agentartifact.Bundle
	AgentCatalog                 *agentartifact.Catalog
	Observe                      func(ModuleEvent)
	ConsoleURL                   string
	CatalogHosts                 []string
	Capture                      func(context.Context, *http.Request) (SessionReference, error)
	Verify                       func(context.Context, SessionReference) (identity.Principal, error)
}
type activeRequest struct {
	application, site, agent string
	version, generation      int64
	safetyRevision           int64
	approvalVersion          int64
	cancel                   context.CancelFunc
}
type activeDevice struct {
	identity AgentIdentity
	cancel   context.CancelFunc
}

type Module struct {
	sharedProfiles  map[string]SharedProfile
	pages           pageStore
	service         *Service
	broker          *remotedialer.Server
	devices         *Connections
	options         ModuleOptions
	root            context.Context
	cancel          context.CancelFunc
	mu              sync.Mutex
	draining        bool
	workerStarted   bool
	next            uint64
	requests        map[uint64]activeRequest
	deviceRequests  map[uint64]activeDevice
	deviceGate      chan struct{}
	perSite         map[string]int
	capacityChanged chan struct{}
	streams         chan struct{}
	pending         chan struct{}
	enrollment      chan struct{} // Shared short machine requests: registration and catalog GET.
	verification    chan struct{}
	downloads       chan struct{}
	wg              sync.WaitGroup
	closeErr        error
	closeOnce       sync.Once
	closed          chan struct{}
}
type connectionKey struct{}
type brokerBindingKey struct{}

// ConnectionContext must be installed by the owning HTTP server before serving.
// Only that server can attach an owned socket; request headers cannot select one.
func ConnectionContext(ctx context.Context, conn net.Conn) context.Context {
	return context.WithValue(ctx, connectionKey{}, conn)
}
func ValidateTopology(console string, hosts []string) error {
	if len(hosts) == 0 || len(hosts) > tunneldomain.MaxCatalogHosts {
		return ErrInvalid
	}
	for _, host := range hosts {
		if _, e := ValidateTarget("https://"+host, "http://approved.invalid", console, hosts); e != nil {
			return e
		}
	}
	return nil
}
func ValidateModuleOptions(options ModuleOptions) error {
	if ms := options.GatewayAdmissionMilliseconds; ms != 0 && (ms < 2000 || ms > 5000) {
		return ErrInvalid
	}
	if options.Capture == nil || options.Verify == nil {
		return ErrInvalid
	}
	if options.AgentCatalog != nil && (options.AgentBundle != nil || options.AgentCatalog.Current() == nil || options.AgentCatalog.Current().Descriptor().Info != options.Build) {
		return ErrInvalid
	}
	if options.AgentBundle != nil && (!options.Build.Valid() || options.AgentBundle.Descriptor().Info != options.Build) {
		return ErrInvalid
	}
	for host, pin := range options.SharedEntryDigests {
		if !slices.Contains(options.CatalogHosts, host) || len(pin) != 64 {
			return ErrInvalid
		}
	}
	if options.Suffix != "" {
		u, err := originURL(options.ConsoleURL)
		if err != nil || (u.Scheme != "https" && (!options.ManagementOnly || u.Hostname() != "localhost" && !net.ParseIP(u.Hostname()).IsLoopback())) || len(options.CatalogHosts) > 0 || tunneldomain.Validate(options.Suffix, options.ConsoleURL) != nil {
			return ErrInvalid
		}
		return nil
	}
	if options.ManagementOnly {
		return ErrInvalid
	}
	return ValidateTopology(options.ConsoleURL, options.CatalogHosts)
}

func NewModule(ctx context.Context, db *gorm.DB, options ModuleOptions) (*Module, error) {
	m, err := PrepareModule(ctx, db, options)
	if err == nil {
		m.Start()
	}
	return m, err
}

// PrepareModule validates the candidate without starting background work.
// The online switch may still abort the audit transaction at this point.
func PrepareModule(ctx context.Context, db *gorm.DB, options ModuleOptions) (*Module, error) {
	if e := ValidateModuleOptions(options); e != nil {
		return nil, e
	}
	if e := CheckSchema(ctx, db); e != nil {
		return nil, e
	}
	catalog, e := loadRuntimeAgentCatalog(ctx, db, options)
	if e != nil {
		return nil, e
	}
	if options.AgentCatalog != nil {
		options.AgentBundle = options.AgentCatalog.Current()
	}
	options.SharedEntryDigests = maps.Clone(options.SharedEntryDigests)
	options.CatalogHosts = append([]string(nil), options.CatalogHosts...)
	root, cancel := context.WithCancel(context.Background())
	m := &Module{options: options, devices: NewConnections(), root: root, cancel: cancel, requests: map[uint64]activeRequest{}, deviceRequests: map[uint64]activeDevice{}, deviceGate: make(chan struct{}, 2), perSite: map[string]int{}, streams: make(chan struct{}, 16), pending: make(chan struct{}, pendingRequestLimit), enrollment: make(chan struct{}, 4), verification: make(chan struct{}, 1), downloads: make(chan struct{}, 2), closed: make(chan struct{})}
	m.service = NewService(db, ServiceOptions{Suffix: options.Suffix, ManagementOnly: options.ManagementOnly, SharedEntryDigests: options.SharedEntryDigests, ConsoleURL: options.ConsoleURL, AllowedHosts: options.CatalogHosts, OnChange: m.changed})
	m.service.catalog = catalog
	m.sharedProfiles = map[string]SharedProfile{}
	if err := m.service.checkSharedEntries(ctx, m.sharedProfiles); err != nil {
		cancel()
		return nil, err
	}
	for _, profile := range m.sharedProfiles {
		if profile.Build != options.SharedExampleHash {
			cancel()
			return nil, ErrConflict
		}
	}
	if options.ManagementOnly {
		return m, nil
	}
	m.broker = remotedialer.New(func(r *http.Request) (string, bool, error) {
		secret, e := machineSecret(r)
		if e != nil {
			return "", false, nil
		}
		agent, e := m.service.AuthenticateAgent(r.Context(), secret)
		if e != nil {
			return "", false, nil
		}
		if err := m.service.checkCatalog(r.Context(), m.service.db); err != nil {
			return "", false, nil
		}
		binding, ok := r.Context().Value(brokerBindingKey{}).(connectionBinding)
		current, present := m.devices.snapshot(agent.AgentID)
		if !ok || !present || binding.Identity != agent || current.Binding != binding || !m.acceptsBinding(binding) {
			return "", false, nil
		}
		return binding.brokerKey(), true, nil
	}, func(w http.ResponseWriter, r *http.Request, status int, e error) {
		http.Error(w, "device channel rejected", status)
	})
	return m, nil
}

// Start begins health checks after activation has been committed.
func (m *Module) Start() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.workerStarted || m.draining || m.options.ManagementOnly {
		return
	}
	m.workerStarted = true
	m.wg.Add(1)
	go m.healthWorker()
}
func (m *Module) ManagementRoutes() []routecontract.Route {
	return Routes(m.service, HTTPOptions{HealthCheck: m.checkApplicationHealth, Capture: m.options.Capture, Probe: m.probe, Status: m.agentStatus, VerifyAgent: m.verifyAgent, UnapproveAgent: m.unapproveAgent, Artifact: m.serveAgentArtifact, PrepareAgent: m.prepareAgent, Diagnostics: m.diagnoseApplication})
}
func (m *Module) Handler(console http.Handler) (http.Handler, error) {
	u, e := originURL(m.options.ConsoleURL)
	if e != nil {
		return nil, e
	}
	if m.options.ManagementOnly {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Host != u.Host || r.URL.Path == routecontract.TunnelEnrollmentPath || r.URL.Path == routecontract.TunnelConnectionPath || r.URL.Path == routecontract.TunnelCatalogPath {
				http.NotFound(w, r)
				return
			}
			console.ServeHTTP(w, r)
		}), nil
	}
	return routecontract.TunnelHosts(u.Host, m.options.CatalogHosts, m.options.Suffix, console, http.HandlerFunc(m.enroll), http.HandlerFunc(m.connect), http.HandlerFunc(m.agentCatalog), http.HandlerFunc(m.gateway))
}
func (m *Module) Ready(ctx context.Context) error {
	m.mu.Lock()
	draining := m.draining
	m.mu.Unlock()
	if draining {
		return ErrDraining
	}
	if err := CheckSchema(ctx, m.service.db); err != nil {
		return err
	}
	if err := m.service.checkSharedEntries(ctx, nil); err != nil {
		return err
	}
	return m.service.checkCatalog(ctx, m.service.db)
}
func (m *Module) Drain() {
	m.mu.Lock()
	m.draining = true
	m.mu.Unlock()
	m.cancel()
	m.pages.drain()
	m.devices.Drain()
}
func (m *Module) Close(ctx context.Context) error {
	m.closeOnce.Do(func() {
		m.Drain()
		go func() {
			m.wg.Wait()
			m.closeErr = m.pages.join(m.service)
			close(m.closed)
		}()
	})
	select {
	case <-m.closed:
		return m.closeErr
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (m *Module) begin(parent context.Context) (context.Context, func(), error) {
	m.mu.Lock()
	if m.draining {
		m.mu.Unlock()
		return nil, nil, ErrDraining
	}
	m.wg.Add(1)
	m.mu.Unlock()
	ctx, cancel := context.WithCancel(parent)
	done := make(chan struct{})
	stop := context.AfterFunc(m.root, func() { defer close(done); cancel() })
	return ctx, func() {
		if stop() {
			close(done)
		}
		<-done
		cancel()
		m.wg.Done()
	}, nil
}
func noStore(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
}
func gatewayFailure(w http.ResponseWriter, e error) {
	noStore(w)
	code, _ := transportevent.Classify(e)
	code = authorizationClass(e, code)
	if errors.Is(e, ErrCapacity) {
		code = "capacity"
	} else if errors.Is(e, ErrDeviceAuthentication) {
		code = "agent_unavailable"
	} else if errors.Is(e, ErrForbidden) {
		code = "connect_forbidden"
	} else if errors.Is(e, ErrGatewayAuthentication) {
		code = "gateway_authentication"
	}
	w.Header().Set("X-Starter-Tunnel-Error", "gateway_"+code)
	status, message := 503, "application unavailable"
	switch {
	case errors.Is(e, ErrGatewayAuthentication), errors.Is(e, identity.ErrUnauthenticated):
		status, message = 401, "sign in through the control console"
	case errors.Is(e, ErrForbidden):
		status, message = 403, "application access denied"
	case errors.Is(e, ErrCapacity):
		status, message = 429, "tunnel capacity reached"
	}
	http.Error(w, message, status)
}

// The stage and correlation come only from this compiled gateway, never input.
// A finite failure marker must not expose the underlying error or target.
func (m *Module) gatewayReject(w http.ResponseWriter, e error, stage string) {
	var failure *authorizationFailure
	if errors.As(e, &failure) {
		stage += "." + failure.phase
	}
	w.Header().Set("X-Starter-Tunnel-Stage", stage)
	gatewayFailure(w, e)
	if m.options.Observe != nil {
		event := ModuleEvent{At: time.Now().UTC(), Kind: "gateway_rejected", Reason: stage + ":" + w.Header().Get("X-Starter-Tunnel-Error"), RequestID: w.Header().Get("X-Starter-Tunnel-Request-ID")}
		if failure != nil {
			event.ContextState, event.Authorization = failure.contextState, failure.timings
			_, event.ProviderStatus, event.ProviderProtocolCode = providerDetails(e)
			event.ProviderProtocol, event.ProviderReused, event.ProviderIdle, event.ProviderConnections = providerConnection(e)
		}
		m.options.Observe(event)
	}
}
func headersWithinBudget(r *http.Request) bool {
	n := len(r.Host) + len(r.RequestURI)
	for key, values := range r.Header {
		n += len(key)
		for _, v := range values {
			n += len(v)
		}
	}
	return n <= 65536
}

// socketGuard joins only the callback for this request's owned frontend. Stop it
// BEFORE normal context cleanup, so a successful response can still be flushed.
func socketGuard(ctx context.Context, r *http.Request, clearDeadlines bool) (func(), error) {
	conn, ok := r.Context().Value(connectionKey{}).(net.Conn)
	if !ok {
		return nil, ErrDraining
	}
	if e := remotedialer.BoundSocket(conn); e != nil {
		return nil, e
	}
	if clearDeadlines {
		if e := conn.SetDeadline(time.Time{}); e != nil {
			return nil, e
		}
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); conn.Close() })
	return func() {
		if stop() {
			close(done)
		}
		<-done
	}, nil
}
func rejectMachineHints(r *http.Request) bool {
	return r.URL.RawQuery != "" || r.Header.Get("Cookie") != "" || r.Header.Get("Origin") != "" || r.Header.Get("x-token") != "" || !headersWithinBudget(r)
}
func machineSecret(r *http.Request) (string, error) {
	if rejectMachineHints(r) || len(r.Header.Values("Authorization")) != 1 {
		return "", ErrDeviceAuthentication
	}
	secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok || !validToken(secret) {
		return "", ErrDeviceAuthentication
	}
	return secret, nil
}

func (m *Module) enroll(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	if rejectMachineHints(r) || r.Header.Get("Authorization") != "" {
		http.Error(w, "device registration rejected", 401)
		return
	}
	select {
	case m.enrollment <- struct{}{}:
		defer func() { <-m.enrollment }()
	default:
		gatewayFailure(w, ErrCapacity)
		return
	}
	ctx, finish, e := m.begin(r.Context())
	if e != nil {
		gatewayFailure(w, e)
		return
	}
	defer finish()
	guard, e := socketGuard(ctx, r, false)
	if e != nil {
		gatewayFailure(w, e)
		return
	}
	defer guard()
	r.Body = http.MaxBytesReader(w, r.Body, 8192)
	raw, e := io.ReadAll(r.Body)
	if e != nil {
		http.Error(w, "invalid enrollment", 400)
		return
	}
	var body struct {
		TenantID string `json:"tenantId"`
		SiteID   string `json:"siteId"`
		AgentID  string `json:"agentId"`
		Token    string `json:"token"`
	}
	if httpinput.Decode(raw, &body) != nil {
		http.Error(w, "invalid enrollment", 400)
		return
	}
	credential, e := m.service.RegisterAgent(ctx, body.TenantID, body.SiteID, body.AgentID, body.Token)
	if e != nil {
		http.Error(w, "device registration rejected", 401)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(credential)
}
func (m *Module) connect(w http.ResponseWriter, r *http.Request) {
	noStore(w)
	select {
	case m.deviceGate <- struct{}{}:
		defer func() { <-m.deviceGate }()
	default:
		gatewayFailure(w, ErrCapacity)
		return
	}
	secret, e := machineSecret(r)
	if e != nil {
		http.Error(w, "device channel rejected", 401)
		return
	}
	agent, e := m.service.AuthenticateAgent(r.Context(), secret)
	if e != nil {
		http.Error(w, "device channel rejected", 401)
		return
	}
	ctx, finish, e := m.begin(r.Context())
	if e != nil {
		gatewayFailure(w, e)
		return
	}
	defer finish()
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	owned, ok := r.Context().Value(connectionKey{}).(net.Conn)
	if !ok {
		gatewayFailure(w, ErrDraining)
		return
	}
	if e = m.service.checkCatalog(ctx, m.service.db); e != nil {
		http.Error(w, "agent catalogue changed", http.StatusUpgradeRequired)
		return
	}
	hello, e := m.service.catalog.readHello(r.Header)
	if e != nil {
		http.Error(w, "agent build incompatible", http.StatusUpgradeRequired)
		return
	}
	var connectedSite Site
	if e = m.service.db.WithContext(ctx).Select("safety_revision").Where("id = ? AND tenant_id = ? AND enabled = ? AND deleted = ?", agent.SiteID, agent.TenantID, true, false).Take(&connectedSite).Error; e != nil {
		http.Error(w, "device channel rejected", 401)
		return
	}
	binding, detach, e := m.devices.attachAtCatalogRevision(agent, hello, connectedSite.SafetyRevision, m.service.catalog.revision, func() { cancel(); owned.Close() })
	if e != nil {
		gatewayFailure(w, ErrCapacity)
		return
	}
	defer detach()
	m.mu.Lock()
	m.next++
	deviceID := m.next
	m.deviceRequests[deviceID] = activeDevice{identity: agent, cancel: cancel}
	m.mu.Unlock()
	defer func() { m.mu.Lock(); delete(m.deviceRequests, deviceID); m.mu.Unlock() }()
	lease, e := NewLease(ctx, func(check context.Context) error {
		current, e := m.service.AuthenticateAgent(check, secret)
		if e != nil {
			return e
		}
		if current != agent || !m.acceptsBinding(binding) {
			return ErrDeviceAuthentication
		}
		if e := m.service.checkCatalog(check, m.service.db); e != nil {
			return e
		}
		m.scheduleRecovery(binding)
		return nil
	})
	if e != nil {
		gatewayFailure(w, e)
		return
	}
	defer lease.Close()
	guard, e := socketGuard(lease.Context(), r, true)
	if e != nil {
		gatewayFailure(w, e)
		return
	}
	defer guard()
	ack, e := (agentmeta.Ack{Hello: hello, Nonce: binding.Nonce}).HeaderValue()
	if e != nil {
		http.Error(w, "agent build incompatible", http.StatusUpgradeRequired)
		return
	}
	brokerContext := context.WithValue(lease.Context(), brokerBindingKey{}, binding)
	m.broker.ServeHTTPWithHeaders(w, r.WithContext(brokerContext), http.Header{agentmeta.AckHeader: []string{ack}})
	if m.options.Observe != nil {
		m.options.Observe(ModuleEvent{At: time.Now().UTC(), Kind: "device_transport_ended", Reason: lease.Reason(), AgentID: agent.AgentID, Generation: agent.Generation, Connection: deviceID})
	}
}
func (m *Module) currentAgent(ctx context.Context, app Application) (AgentIdentity, error) {
	var row Agent
	e := m.service.db.WithContext(ctx).Where("tenant_id = ? AND site_id = ? AND enabled = ? AND deleted = ? AND credential_hash <> ?", app.TenantID, app.SiteID, true, false, "").Take(&row).Error
	if e != nil {
		return AgentIdentity{}, ErrDeviceAuthentication
	}
	return AgentIdentity{TenantID: row.TenantID, SiteID: row.SiteID, AgentID: row.ID, Generation: row.Generation}, nil
}
func gatewayCookie(r *http.Request) (string, error) {
	var token string
	count := 0
	for _, c := range r.Cookies() {
		if c.Name == "__Host-starter_gateway" {
			token = c.Value
			count++
		}
	}
	if count != 1 || !validToken(token) {
		return "", ErrGatewayAuthentication
	}
	return token, nil
}
func (m *Module) authenticateGateway(ctx context.Context, token, host string) (context.Context, GatewayGrant, error) {
	var timings AuthorizationTimings
	start := time.Now()
	ref, e := m.service.GatewayReference(ctx, token, host)
	timings.ReferenceMS = milliseconds(start)
	if e != nil {
		return nil, GatewayGrant{}, authorizationError(ctx, "reference", timings, e)
	}
	start = time.Now()
	principal, e := m.options.Verify(ctx, ref)
	timings.VerificationMS = milliseconds(start)
	if e != nil {
		return nil, GatewayGrant{}, authorizationError(ctx, "control_session", timings, e)
	}
	authenticated := identity.WithPrincipal(ctx, principal)
	start = time.Now()
	grant, e := m.service.AuthorizeGateway(authenticated, token, host)
	timings.DecisionMS = milliseconds(start)
	if e != nil {
		e = authorizationError(ctx, "decision", timings, e)
	}
	return authenticated, grant, e
}

func (m *Module) gatewayAdmissionWindow() time.Duration {
	if ms := m.options.GatewayAdmissionMilliseconds; ms != 0 {
		return time.Duration(ms) * time.Millisecond
	}
	return admissionWindow
}

func (m *Module) gateway(w http.ResponseWriter, r *http.Request) {
	// One deployment-bounded absolute deadline, including both live checks.
	// Lease checks and the edge watch keep their own shorter independent limits.
	admissionDeadline := time.Now().Add(m.gatewayAdmissionWindow())
	defer ownGatewayBody(w, r)()
	noStore(w)
	requestID := uuid.NewString()
	w.Header().Set("X-Request-ID", requestID)
	w.Header().Set("X-Starter-Tunnel-Request-ID", requestID)
	if !headersWithinBudget(r) {
		http.Error(w, "headers too large", 431)
		return
	}
	ctx, finish, e := m.begin(r.Context())
	if e != nil {
		m.gatewayReject(w, e, "lifecycle")
		return
	}
	defer finish()
	// Cancellation/Drain closes and joins a queued request's own frontend too.
	pendingGuard, e := socketGuard(ctx, r, false)
	if e != nil {
		m.gatewayReject(w, e, "pending_socket")
		return
	}
	defer pendingGuard()
	admission, cancelAdmission := context.WithDeadline(ctx, admissionDeadline)
	defer cancelAdmission()
	if _, shared := m.options.SharedEntryDigests[r.Host]; shared && r.URL.Path == pageCancelPath {
		m.cancelSharedPage(admission, w, r)
		return
	}
	release, e := m.acquireGateway(admission)
	if e != nil {
		if admission.Err() != nil && ctx.Err() == nil {
			e = ErrCapacity
		}
		m.gatewayReject(w, e, "global_admission")
		return
	}
	defer release()
	if r.URL.Path == "/_starter/entry" {
		m.entry(admission, w, r)
		return
	}
	if _, shared := m.sharedProfiles[r.Host]; shared && publicIssuesScript(w, r) {
		return
	}
	if _, shared := m.options.SharedEntryDigests[r.Host]; shared && r.Method == "GET" && r.URL.RequestURI() == "/" {
		m.choosePage(admission, w, r)
		return
	}
	logoutCallback := r.Method == http.MethodGet && r.URL.Path == logoutCallbackPath
	logoutState := ""
	if logoutCallback {
		var stateErr error
		logoutState, stateErr = parseLogoutCallbackState(r)
		if stateErr != nil {
			noStore(w)
			http.Error(w, "invalid logout callback", 400)
			return
		}
	}
	token, e := gatewayCookie(r)
	if e != nil {
		m.gatewayReject(w, e, "gateway_cookie")
		return
	}
	logoutConsumeToken := ""
	var consumeMu sync.Mutex
	consumedBy := ""
	if logoutCallback {
		logoutConsumeToken, e = randomLogoutConsumeToken()
		if e != nil {
			m.gatewayReject(w, ErrCapacity, "logout_context")
			return
		}
	}
	getConsumedBy := func() string {
		consumeMu.Lock()
		defer consumeMu.Unlock()
		return consumedBy
	}
	setConsumedBy := func(value string) {
		consumeMu.Lock()
		consumedBy = value
		consumeMu.Unlock()
	}
	var page *pageContext
	var nativeCallback *sharedOIDCFlow
	digest, shared := m.options.SharedEntryDigests[r.Host]
	if shared {
		if strings.HasPrefix(r.URL.Path, sharedOIDCCallbackPrefix) {
			page, token, nativeCallback, e = m.pages.resolveOIDC(r, token, digest)
		} else {
			page, token, e = m.pages.resolve(r, token)
		}
		if e != nil {
			m.gatewayReject(w, e, "gateway_cookie")
			return
		}
	}
	authenticate := func(check context.Context) (GatewayGrant, error) {
		if nativeCallback != nil && !m.pages.oidcValid(page, nativeCallback, requestID) {
			return GatewayGrant{}, ErrGatewayAuthentication
		}
		return m.authenticatePage(check, page, token, r.Host, digest)
	}
	var grant GatewayGrant
	var pinned connectionSnapshot
	var initial sync.Once
	firstCheck := true
	lease, e := NewLease(ctx, func(check context.Context) error {
		if firstCheck {
			firstCheck = false
			var cancel context.CancelFunc
			check, cancel = context.WithDeadline(check, admissionDeadline)
			defer cancel()
		}
		if logoutCallback {
			current, e := m.service.VerifyGatewayLogoutPending(check, token, r.Host, logoutState, getConsumedBy())
			if e != nil {
				return e
			}
			currentBinding, bindingError := m.approvedConnection(check, current)
			if bindingError != nil {
				return bindingError
			}
			initial.Do(func() { grant = GatewayGrant{Application: current}; pinned = currentBinding })
			if currentBinding != pinned {
				return ErrAdmissionChanged
			}
			return nil
		}
		current, e := authenticate(check)
		if e == nil {
			currentBinding, bindingError := m.approvedConnection(check, current.Application)
			if bindingError != nil {
				return bindingError
			}
			initial.Do(func() { grant = current; pinned = currentBinding })
			if currentBinding != pinned {
				return ErrAdmissionChanged
			}
		}
		return e
	})
	if e != nil {
		m.gatewayReject(w, e, "initial_authorization")
		return
	}
	defer lease.Close()
	// Capture once: renewal checks are authorization only and never mutate the
	// forwarding target. Application version changes end the lease instead.
	app := grant.Application
	agent := pinned.Binding.Identity
	currentBinding, present := m.devices.snapshot(agent.AgentID)
	if !present || currentBinding != pinned || !m.broker.HasSession(pinned.Binding.brokerKey()) {
		m.gatewayReject(w, ErrDeviceAuthentication, "device_binding")
		return
	}
	waitContext, cancelWait := context.WithDeadline(lease.Context(), admissionDeadline)
	defer cancelWait()
	unwatch, e := m.watch(waitContext, app, agent, func() { m.cancelRequest(lease) }, pinned)
	if e != nil {
		if errors.Is(e, context.DeadlineExceeded) && lease.Context().Err() == nil {
			e = errors.Join(ErrCapacity, e)
		}
		m.gatewayReject(w, e, "edge_admission")
		return
	}
	defer unwatch()
	registered, present := m.devices.snapshot(agent.AgentID)
	if !present || registered != pinned {
		m.gatewayReject(w, ErrAdmissionChanged, "watch_binding")
		return
	}
	// Fence a resource/session change committed between the initial check and
	// watcher registration. The registered old-version watcher covers later commits.
	fenceContext, cancelFence := context.WithDeadline(lease.Context(), admissionDeadline)
	defer cancelFence()
	if logoutCallback {
		fencedApp, e := m.service.VerifyGatewayLogoutPending(fenceContext, token, r.Host, logoutState, getConsumedBy())
		if e != nil {
			m.gatewayReject(w, e, "fence_authorization")
			return
		}
		if fencedApp.ID != app.ID || fencedApp.RoutingRevision != app.RoutingRevision {
			m.gatewayReject(w, ErrGatewayAuthentication, "application_version")
			return
		}
	} else {
		fenced, e := authenticate(fenceContext)
		if e != nil {
			m.gatewayReject(w, e, "fence_authorization")
			return
		}
		if fenced.Application.ID != app.ID || fenced.Application.RoutingRevision != app.RoutingRevision {
			m.gatewayReject(w, ErrGatewayAuthentication, "application_version")
			return
		}
	}
	current, e := m.approvedConnection(fenceContext, app)
	if e != nil || current != pinned {
		m.gatewayReject(w, ErrDeviceAuthentication, "device_generation")
		return
	}
	target, e := m.service.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL})
	if e != nil {
		m.gatewayReject(w, e, "target_configuration")
		return
	}
	if logoutCallback {
		setConsumedBy(logoutConsumeToken)
		if e := m.service.ConsumeGatewayLogoutPending(fenceContext, token, r.Host, logoutState, logoutConsumeToken); e != nil {
			m.gatewayReject(w, e, "logout_consume")
			return
		}
	}
	if nativeCallback != nil {
		if e := m.pages.consumeOIDC(page, nativeCallback, requestID); e != nil {
			m.gatewayReject(w, e, "shared_oidc_consume")
			return
		}
		r = sharedOIDCForward(r, page)
	}
	var nativeRequest *sharedOIDCRequest
	if shared && r.Method == http.MethodPost && r.URL.Path == "/relay" {
		approval, err := m.service.sharedOIDCApproval(fenceContext, app)
		if err != nil {
			m.gatewayReject(w, err, "shared_oidc_configuration")
			return
		}
		if approval != nil {
			nativeRequest, e = m.pages.beginOIDC(page, *approval)
			if e != nil {
				m.gatewayReject(w, e, "shared_oidc_begin")
				return
			}
		}
	}
	var observers []func(*http.Response) error
	if r.Method == http.MethodPost && r.URL.Path == "/api/starter/auth/logout/unified" {
		observers = append(observers, m.observeUnifiedLogoutResponse(lease.Context(), token, r.Host, app))
	}
	dial := m.broker.Dialer(pinned.Binding.brokerKey())
	if shared {
		brokerDial := dial
		dial = func(ctx context.Context, network, address string) (net.Conn, error) {
			if lease.Context().Err() != nil || !m.pages.matches(page, grant, digest) || nativeCallback != nil && !m.pages.oidcValid(page, nativeCallback, requestID) || nativeRequest != nil && !m.pages.oidcRequestValid(page, nativeRequest) {
				return nil, ErrGatewayAuthentication
			}
			m.pages.dials.Add(1)
			return brokerDial(ctx, network, address)
		}
	}
	proxy, e := newApplicationProxy(target, dial, testUpstreamRoots, m.proxyFailureObserver(requestID, r.Context(), lease), observers...)
	if e != nil {
		m.gatewayReject(w, e, "proxy_configuration")
		return
	}
	guard, e := socketGuard(lease.Context(), r, true)
	if e != nil {
		m.gatewayReject(w, e, "proxy_socket")
		return
	}
	defer guard()
	if fenceContext.Err() != nil {
		m.gatewayReject(w, ErrCapacity, "final_admission")
		return
	}
	forward := lease.Context()
	if page != nil {
		profile := m.sharedProfiles[r.Host]
		forward = context.WithValue(forward, sharedProxyKey{}, sharedProxy{store: &m.pages, page: page, db: m.service.db, build: profile.Build, nativeRequired: profile.OIDCIssuer != "", native: nativeRequest, callback: nativeCallback, callbackRequestID: requestID})
	}
	proxy.ServeHTTP(w, r.WithContext(forward))
}
func (m *Module) cancelRequest(lease *Lease) {
	lease.mu.Lock()
	lease.endLocked("resource_changed")
	lease.mu.Unlock()
}
func (m *Module) entry(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" {
		w.Header().Set("Allow", "GET")
		w.WriteHeader(405)
		return
	}
	token, e := EntryToken(r.URL.RequestURI())
	if e != nil {
		gatewayFailure(w, e)
		return
	}
	check, cancel := context.WithTimeout(ctx, authorizationTimeout)
	defer cancel()
	ref, e := m.service.EntryReference(check, token, r.Host)
	if e != nil {
		gatewayFailure(w, e)
		return
	}
	principal, e := m.options.Verify(check, ref)
	if e != nil {
		gatewayFailure(w, e)
		return
	}
	var page *pageContext
	var binding *pageBinding
	if _, shared := m.options.SharedEntryDigests[r.Host]; shared {
		if _, e = pageProofCookies(r); e != nil {
			gatewayFailure(w, e)
			return
		}
		page, e = m.pages.reserve(pageSource{r.Host, principal.Subject, ref.Kind, ref.Reference, ref.ExpiresAt.UnixMicro()})
		if e != nil {
			gatewayFailure(w, e)
			return
		}
		binding = &pageBinding{}
	}
	secret, e := m.service.consumeEntry(identity.WithPrincipal(check, principal), token, r.Host, binding)
	if page != nil {
		if e == nil {
			e = m.pages.publish(check, page, secret, *binding)
		}
		if e != nil {
			m.pages.discard(page)
			if secret != "" {
				e = errors.Join(e, retireSessions(m.service.db, []string{tokenHash("gateway", secret)}))
			}
			gatewayFailure(w, e)
			return
		}
		http.SetCookie(w, &http.Cookie{Name: "__Host-starter_gateway", Value: page.sourceCookie, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: 300})
		m.setPageProof(w, r, page)
		http.Redirect(w, r, "/?ctx="+page.id+"&deployment="+binding.deployment, http.StatusSeeOther)
		return
	}
	if e != nil {
		gatewayFailure(w, e)
		return
	}
	http.SetCookie(w, &http.Cookie{Name: "__Host-starter_gateway", Value: secret, Path: "/", HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode, MaxAge: 900})
	http.Redirect(w, r, "/", http.StatusSeeOther)
}
func (m *Module) watch(ctx context.Context, app Application, agent AgentIdentity, cancel context.CancelFunc, pinned ...connectionSnapshot) (func(), error) {
	// Only gateway callers that already own one of the global16 tokens wait.
	// They allocate no transport buffer/socket until a per-edge slot is admitted.
	wait, stop := context.WithTimeout(ctx, 2*time.Second)
	defer stop()
	if len(pinned) > 1 {
		return nil, ErrInvalid
	}
	var safetyRevision, approvalVersion int64
	if len(pinned) == 1 {
		safetyRevision = pinned[0].Proof.SiteRevision
		approvalVersion = pinned[0].Proof.ApprovalVersion
	}
	for {
		m.mu.Lock()
		if m.draining {
			m.mu.Unlock()
			return nil, ErrDraining
		}
		if wait.Err() != nil {
			m.mu.Unlock()
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, ErrCapacity
		}
		if len(m.requests) < 16 && m.perSite[app.SiteID] < 8 {
			m.next++
			id := m.next
			m.requests[id] = activeRequest{application: app.ID, site: app.SiteID, agent: agent.AgentID, version: app.RoutingRevision, generation: agent.Generation, cancel: cancel, safetyRevision: safetyRevision, approvalVersion: approvalVersion}
			m.perSite[app.SiteID]++
			m.mu.Unlock()
			return func() {
				m.mu.Lock()
				defer m.mu.Unlock()
				if current, ok := m.requests[id]; ok {
					delete(m.requests, id)
					m.perSite[current.site]--
					if m.perSite[current.site] == 0 {
						delete(m.perSite, current.site)
					}
					if m.capacityChanged != nil {
						close(m.capacityChanged)
						m.capacityChanged = nil
					}
				}
			}, nil
		}
		if m.capacityChanged == nil {
			m.capacityChanged = make(chan struct{})
		}
		changed := m.capacityChanged
		m.mu.Unlock()
		select {
		case <-changed:
		case <-m.root.Done():
			return nil, ErrDraining
		case <-wait.Done():
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			return nil, ErrCapacity
		}
	}
}

func (m *Module) changed(change Change) {
	// Approval withdrawal is independent of target-set revision. A delayed event
	// must only fence versions through its exact committed approval revision.
	if change.Resource == "approvals" {
		if change.ApprovalRevision < 1 || change.Generation < 1 || change.ID == "" || change.SiteID == "" {
			return
		}
		m.mu.Lock()
		var cancels []context.CancelFunc
		for _, r := range m.requests {
			if r.agent == change.ID && r.site == change.SiteID && r.generation == change.Generation && r.approvalVersion <= change.ApprovalRevision {
				cancels = append(cancels, r.cancel)
			}
		}
		m.mu.Unlock()
		for _, cancel := range cancels {
			cancel()
		}
		m.devices.invalidateApproval(change.ID, change.SiteID, change.Generation, change.ApprovalRevision)
		return
	}
	if change.DisplayOnly {
		return
	}
	m.mu.Lock()
	cancels := []context.CancelFunc{}
	for _, r := range m.requests {
		matches := change.Resource == "sites" && r.site == change.ID || change.Resource == "agents" && r.agent == change.ID && r.generation == change.Generation || change.Resource == "applications" && r.site == change.SiteID
		if matches && (change.SafetyRevision == 0 || r.safetyRevision < change.SafetyRevision) {
			cancels = append(cancels, r.cancel)
		}
	}
	m.mu.Unlock()
	for _, cancel := range cancels {
		cancel()
	}
	if change.Resource == "agents" {
		m.devices.Revoke(change.ID, change.Generation)
	}
	if change.Resource == "sites" || change.Resource == "applications" {
		m.mu.Lock()
		devices := []AgentIdentity{}
		for _, device := range m.deviceRequests {
			if device.identity.SiteID == change.SiteID {
				devices = append(devices, device.identity)
			}
		}
		m.mu.Unlock()
		for _, device := range devices {
			bound, present := m.devices.snapshot(device.AgentID)
			if !present || bound.Binding.Identity != device {
				continue
			}
			if change.Resource == "applications" {
				m.devices.invalidateBeforeRevision(device.AgentID, change.SafetyRevision)
			} else {
				if change.SafetyRevision > 0 && (bound.Binding.SiteRevision >= change.SafetyRevision || bound.Proof.SiteRevision >= change.SafetyRevision) {
					continue
				}
				m.devices.revokeBinding(bound.Binding)
			}
		}
	}
}
func (m *Module) probe(ctx context.Context, app Application) (ProbeResult, error) {
	requestID := requestmeta.From(ctx).RequestID
	if requestID == "" {
		requestID = uuid.NewString()
	}
	result := ProbeResult{RequestID: requestID, Code: "agent_offline"}
	agent, e := m.currentAgent(ctx, app)
	binding, present := m.devices.snapshot(agent.AgentID)
	if e != nil || !present || binding.Binding.Identity != agent || !m.acceptsBinding(binding.Binding) || !m.broker.HasSession(binding.Binding.brokerKey()) {
		return result, nil
	}
	if err := m.service.checkCatalog(ctx, m.service.db); err != nil {
		return result, err
	}
	result.Online = true
	release, e := m.reserveVerification(app.SiteID)
	if e != nil {
		return result, e
	}
	defer release()
	check, cancel := context.WithTimeout(ctx, admissionWindow)
	defer cancel()
	code, _, _ := m.checkFixedTarget(check, binding.Binding, app)
	if err := m.service.checkCatalog(check, m.service.db); err != nil {
		return result, err
	}
	result.Code = code
	result.Reachable = code == "target_reachable"
	return result, nil
}

func (m *Module) agentStatus(ctx context.Context, agent Agent) (AgentStatus, error) {
	requestID := requestmeta.From(ctx).RequestID
	if requestID == "" {
		requestID = uuid.NewString()
	}
	result := AgentStatus{AgentVersion: agent.Version, Stage: "connection", RequestID: requestID}
	var approval agentApproval
	err := m.service.db.WithContext(ctx).Where("agent_id = ? AND tenant_id = ? AND owner_id = ?", agent.ID, agent.TenantID, agent.OwnerID).Take(&approval).Error
	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		return result, err
	}
	if err == nil {
		result.ApprovalVersion = approval.Version
	}
	state := func(value string) (AgentStatus, error) { result.State = value; result.Code = value; return result, nil }
	if !agent.Enabled {
		return state("disabled")
	}
	if agent.CredentialHash == "" {
		return state("unregistered")
	}
	var enabled int64
	if err = m.service.db.WithContext(ctx).Model(&Site{}).Where("id = ? AND tenant_id = ? AND enabled = ? AND deleted = ?", agent.SiteID, agent.TenantID, true, false).Count(&enabled).Error; err != nil {
		return result, err
	}
	if enabled != 1 {
		return state("site_disabled")
	}
	id := AgentIdentity{TenantID: agent.TenantID, SiteID: agent.SiteID, AgentID: agent.ID, Generation: agent.Generation}
	binding, present := m.devices.snapshot(agent.ID)
	if !present || binding.Binding.Identity != id || !m.acceptsBinding(binding.Binding) || !m.broker.HasSession(binding.Binding.brokerKey()) {
		return state("offline")
	}
	result.Online = true
	result.Stage = "admission"
	approved, err := m.service.approvedConfig(ctx, id, binding.Binding.Hello)
	if errors.Is(err, ErrAdmissionChanged) {
		return state("pending")
	}
	if err != nil {
		return result, err
	}
	if binding.Proof != approvalProof(approved) {
		return state("recovering")
	}
	return state("admitted")
}

// RouteShapes returns the management routes without a live module, so an
// online-toggle runtime can register them once and dispatch per request to the
// current module. The handlers are never invoked.
func RouteShapes() []routecontract.Route {
	return Routes(&Service{}, HTTPOptions{})
}
