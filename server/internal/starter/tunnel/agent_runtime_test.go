package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"

	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
	"gorm.io/gorm"
)

// A module-level fixture with actual HTTPS enrollment, WSS/ACL sockets and HTTP
// gateway. The explicit Go authentication adapter uses disposable live local
// accounts; it is not signed-OIDC/browser/network-isolation evidence.
type agentRuntimeFixture struct {
	build   agentmeta.Info
	f       *serviceFixture
	m       *Module
	site    Site
	agent   Agent
	app     Application
	control *httptest.Server
	cfg     edge.Config
	roots   *x509.CertPool
	client  *http.Client
	cancel  context.CancelFunc
	done    chan error
}

func runtimeEventually(t *testing.T, deadline time.Time, condition func() bool) {
	t.Helper()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		if condition() {
			return
		}
		select {
		case <-timer.C:
			t.Fatal("owned runtime readiness condition not met")
		case <-ticker.C:
		}
	}
}

func newAgentRuntime(t *testing.T, target http.HandlerFunc) *agentRuntimeFixture {
	return newAgentRuntimeBuild(t, target, testConnectionHello().Info, true)
}
func newAgentRuntimeBuild(t *testing.T, target http.HandlerFunc, build agentmeta.Info, enroll bool) *agentRuntimeFixture {
	t.Helper()
	return newAgentRuntimeCatalog(t, target, build, enroll, nil)
}
func newAgentRuntimeCatalog(t *testing.T, target http.HandlerFunc, build agentmeta.Info, enroll bool, catalog *agentartifact.Catalog, configure ...func(*ModuleOptions)) *agentRuntimeFixture {
	t.Helper()
	a := &agentRuntimeFixture{f: setupService(t), build: build}
	if catalog != nil {
		plan, e := PlanAgentCatalog(context.Background(), a.f.db, catalog)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = ApplyAgentCatalog(context.Background(), a.f.db, catalog, plan.SHA256, true); e != nil {
			t.Fatal(e)
		}
	}
	certificate, _, roots := controlCertificate(t)
	a.roots = roots
	a.control = httptest.NewUnstartedServer(http.NotFoundHandler())
	_, port, _ := net.SplitHostPort(a.control.Listener.Addr().String())
	console := "https://" + a.control.Listener.Addr().String()
	host := net.JoinHostPort("127.0.0.2", port)
	principal, _ := identity.FromContext(a.f.alice)
	var err error
	options := ModuleOptions{Build: build, AgentCatalog: catalog, ConsoleURL: console, CatalogHosts: []string{host}, Verify: func(_ context.Context, ref SessionReference) (identity.Principal, error) {
		if ref.Reference != fixtureReference().Reference {
			return identity.Principal{}, identity.ErrUnauthenticated
		}
		return principal, nil
	}, Capture: func(context.Context, *http.Request) (SessionReference, error) { return fixtureReference(), nil }}
	for _, apply := range configure {
		apply(&options)
	}
	if options.Suffix != "" {
		activateFixtureDomain(t, a.f, console)
		host = ""
	}
	a.m, err = NewModule(context.Background(), a.f.db, options)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if a.cancel != nil {
			a.cancel()
			select {
			case <-a.done:
			case <-time.After(5 * time.Second):
				t.Error("owned Agent did not join")
			}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if a.m.Close(ctx) != nil {
			t.Error("owned Module did not join")
		}
		if a.client != nil {
			a.client.CloseIdleConnections()
		}
		a.control.Close()
	})
	a.f.s = a.m.service
	handler, err := a.m.Handler(http.NotFoundHandler())
	if err != nil {
		t.Fatal(err)
	}
	a.control.Config.Handler = handler
	a.control.Config.ConnContext = ConnectionContext
	a.control.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}
	a.control.StartTLS()
	upstream := httptest.NewServer(target)
	t.Cleanup(upstream.Close)
	_, targetPort, _ := net.SplitHostPort(upstream.Listener.Addr().String())
	n, _ := strconv.Atoi(targetPort)
	a.site = createSite(t, a.f, a.f.alice, "alpha")
	a.agent = createAgent(t, a.f, a.f.alice, a.site)
	a.app, err = a.f.s.CreateApplication(a.f.alice, "alpha", a.site.ID, ApplicationInput{Title: "fixture app", Enabled: true, ParentVersion: a.site.Version, PublicHost: host, TargetURL: upstream.URL})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal(err)
	}
	a.cfg = edge.Config{AgentID: a.agent.ID, ControlURL: console, CredentialFile: filepath.Join(dir, "credential.json"), Rules: []edge.Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{n}}}}
	if enroll {
		material, err := a.f.s.RotateAgent(a.f.alice, "alpha", a.agent.ID, a.agent.Version)
		if err != nil {
			t.Fatal(err)
		}
		if edge.Register(context.Background(), a.cfg, registrationCode(t, material)) != nil {
			t.Fatal("actual HTTPS enrollment failed")
		}
	}
	a.agent, err = a.f.s.GetAgent(a.f.alice, "alpha", a.agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	a.client = &http.Client{Transport: &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != host {
			return nil, ErrTarget
		}
		return (&net.Dialer{}).DialContext(ctx, network, a.control.Listener.Addr().String())
	}, DisableKeepAlives: true}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, Timeout: time.Second}
	return a
}

func (a *agentRuntimeFixture) start(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	a.cancel = cancel
	a.done = make(chan error, 1)
	connected := make(chan struct{})
	var once sync.Once
	go func() {
		a.done <- edge.RunObservedWithBuild(ctx, a.cfg, a.build, func(event edge.StatusEvent) {
			if event.Status == "connected" {
				once.Do(func() { close(connected) })
			}
		})
	}()
	deadline := time.Now().Add(5 * time.Second)
	select {
	case <-connected:
	case <-time.After(time.Until(deadline)):
		t.Fatal("actual compatible Agent handshake failed")
	}
	runtimeEventually(t, deadline, func() bool {
		current, ok := a.m.devices.snapshot(a.agent.ID)
		return ok && a.m.broker.HasSession(current.Binding.brokerKey())
	})
}

func (a *agentRuntimeFixture) gatewayCookie(t *testing.T) *http.Cookie {
	t.Helper()
	launch, err := a.f.s.Launch(a.f.alice, "alpha", a.app.ID, a.app.Version, fixtureReference())
	if err != nil {
		t.Fatal(err)
	}
	response, err := a.client.Get(launch.EntryURL)
	if err != nil {
		t.Fatal("actual gateway entry failed")
	}
	response.Body.Close()
	if response.StatusCode != 303 || len(response.Cookies()) != 1 {
		t.Fatal("actual gateway entry did not establish its own session")
	}
	return response.Cookies()[0]
}

func (a *agentRuntimeFixture) get(t *testing.T, cookie *http.Cookie) int {
	t.Helper()
	request, _ := http.NewRequest("GET", "https://"+a.app.PublicHost+"/", nil)
	request.AddCookie(cookie)
	response, err := a.client.Do(request)
	if err != nil {
		t.Fatal("bounded gateway response unavailable")
	}
	defer response.Body.Close()
	io.Copy(io.Discard, io.LimitReader(response.Body, 4096))
	return response.StatusCode
}

func TestModuleHandshakeRejectsOldBuildProtocolAndIgnoresClaimedNonce(t *testing.T) {
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) })
	b, err := os.ReadFile(a.cfg.CredentialFile)
	if err != nil {
		t.Fatal(err)
	}
	var credential edge.Credential
	if json.Unmarshal(b, &credential) != nil {
		t.Fatal("credential fixture invalid")
	}
	hello := testConnectionHello()
	value, _ := hello.HeaderValue()
	dialer := &websocket.Dialer{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: a.roots}, HandshakeTimeout: time.Second}
	for _, test := range []struct {
		name, path, protocol, metadata string
		want                           int
	}{
		{"old_agent", "/api/starter/tunnel/agent/connect", remotedialer.ProtocolVersion, "", 426},
		{"wrong_protocol", "/api/starter/tunnel/agent/connect", "starter-tunnel/old", value, 426},
		{"old_path", "/api/starter/tunnel/connect", remotedialer.ProtocolVersion, value, 404},
		{"unsupported_capability", "/api/starter/tunnel/agent/connect", remotedialer.ProtocolVersion, func() string {
			bad := hello
			bad.Capability = "old"
			b, _ := json.Marshal(bad)
			return base64.RawURLEncoding.EncodeToString(b)
		}(), 426},
	} {
		t.Run(test.name, func(t *testing.T) {
			h := http.Header{"Authorization": []string{"Bearer " + credential.Secret}, remotedialer.ProtocolHeader: []string{test.protocol}}
			if test.metadata != "" {
				h.Set(agentmeta.HelloHeader, test.metadata)
			}
			conn, res, err := dialer.Dial("wss"+strings.TrimPrefix(a.cfg.ControlURL, "https")+test.path, h)
			if conn != nil {
				conn.Close()
			}
			if res != nil {
				res.Body.Close()
			}
			if err == nil || res == nil || res.StatusCode != test.want || res.Header.Get(agentmeta.AckHeader) != "" {
				t.Fatal("incompatible actual Module handshake accepted or acknowledged")
			}
		})
	}
	runtimeEventually(t, time.Now().Add(time.Second), func() bool { _, ok := a.m.devices.snapshot(a.agent.ID); return !ok })
	const forged = "44444444-4444-4444-8444-444444444444"
	h := http.Header{"Authorization": []string{"Bearer " + credential.Secret}, remotedialer.ProtocolHeader: []string{remotedialer.ProtocolVersion}, agentmeta.HelloHeader: []string{value}, agentmeta.AckHeader: []string{forged}}
	conn, res, err := dialer.Dial("wss"+strings.TrimPrefix(a.cfg.ControlURL, "https")+"/api/starter/tunnel/agent/connect", h)
	if err != nil {
		t.Fatal("actual Module TLS ACK missing")
	}
	defer conn.Close()
	ack, err := agentmeta.ReadAck(res.Header, hello)
	if err != nil || ack.Nonce == forged {
		t.Fatal("Agent selected controller nonce")
	}
	var binding connectionSnapshot
	runtimeEventually(t, time.Now().Add(time.Second), func() bool {
		var ok bool
		binding, ok = a.m.devices.snapshot(a.agent.ID)
		return ok && a.m.broker.HasSession(binding.Binding.brokerKey())
	})
	if binding.Binding.Nonce != ack.Nonce || binding.Proof != (connectionProof{}) {
		t.Fatal("actual101 did not bind current pending connection")
	}
	if a.m.broker.HasSession(a.agent.ID + "." + strconv.FormatInt(a.agent.Generation, 10)) {
		t.Fatal("generation-only key was still usable")
	}
}

func TestModuleApprovedConfigurationRecoversOnFreshNonceWithoutReenrollment(t *testing.T) {
	var gets, heads atomic.Int32
	var hold atomic.Bool
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var releaseOnce sync.Once
	defer releaseOnce.Do(func() { close(release) })
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			heads.Add(1)
			if hold.Load() {
				select {
				case entered <- struct{}{}:
				default:
				}
				select {
				case <-release:
				case <-r.Context().Done():
					return
				}
			}
			w.WriteHeader(503)
			return // reachable, explicitly not healthy
		}
		gets.Add(1)
		w.WriteHeader(200)
	})
	a.start(t)
	cookie := a.gatewayCookie(t)
	if code := a.get(t, cookie); code != 503 || gets.Load() != 0 {
		t.Fatal("pending connection dialed business target")
	}
	verified, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if err != nil || verified.State != "admitted" || heads.Load() != 1 {
		t.Fatal("actual fixed-target approval failed", err)
	}
	if a.get(t, cookie) != 200 || gets.Load() != 1 {
		t.Fatal("approved real business request failed")
	}
	old, _ := a.m.devices.snapshot(a.agent.ID)
	hold.Store(true)
	a.m.devices.Revoke(a.agent.ID, a.agent.Generation) // short socket loss, not credential/config withdrawal
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("existing lease tick did not start bounded reconnect recheck")
	}
	current, ok := a.m.devices.snapshot(a.agent.ID)
	if !ok || current.Binding.Nonce == old.Binding.Nonce || current.Proof != (connectionProof{}) {
		t.Fatal("new connection copied old proof")
	}
	if code := a.get(t, cookie); code != 503 || gets.Load() != 1 {
		t.Fatal("recovering connection forwarded business request")
	}
	releaseOnce.Do(func() { close(release) })
	runtimeEventually(t, time.Now().Add(time.Second), func() bool { _, err := a.m.approvedConnection(context.Background(), a.app); return err == nil })
	if a.get(t, cookie) != 200 || gets.Load() != 2 || heads.Load() != 2 {
		t.Fatal("recovery replayed business write or skipped target check")
	}
	retained, err := a.f.s.GetAgent(a.f.alice, "alpha", a.agent.ID)
	if err != nil || retained.Generation != a.agent.Generation || retained.Version != a.agent.Version || retained.CredentialHash != a.agent.CredentialHash {
		t.Fatal("short disconnect reinstalled or rotated valid credential")
	}
	if a.m.devices.publish(old, current.Proof) {
		t.Fatal("old nonce result published after recovery")
	}
}

func TestModuleCommittedApprovalCannotPublishAfterConnectionDisappears(t *testing.T) {
	var networkFinished atomic.Bool
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" {
			networkFinished.Store(true)
		}
		w.WriteHeader(200)
	})
	var disconnected atomic.Bool
	// Both adapters fence after a real successful COMMIT, before verify returns
	// to its publication CAS. No product hook, fake commit, sleep or PG skip.
	afterCommit := func() {
		if networkFinished.Load() && disconnected.CompareAndSwap(false, true) {
			a.m.devices.Revoke(a.agent.ID, a.agent.Generation)
		}
	}
	if a.f.db.Dialector.Name() == "sqlite" {
		if err := a.f.db.Callback().Raw().After("gorm:raw").Register("test:disconnect_before_publication", func(tx *gorm.DB) {
			if tx.Error == nil && tx.Statement.SQL.String() == "COMMIT" {
				afterCommit()
			}
		}); err != nil {
			t.Fatal(err)
		}
	} else {
		wrapped := approvalCommitBoundary(t, a.f.db, afterCommit)
		// The fixture has not started the Agent or any DB-using requests yet.
		a.f.db, a.f.s.db, a.m.service.db = wrapped, wrapped, wrapped
	}

	a.start(t)
	start, ok := a.m.devices.snapshot(a.agent.ID)
	if !ok {
		t.Fatal("connection not published")
	}
	_, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if !disconnected.Load() || !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("committed approval published across disconnect", err)
	}
	approved, err := a.f.s.approvedConfig(context.Background(), start.Binding.Identity, start.Binding.Hello)
	if err != nil || approved.Version != 1 {
		t.Fatal("counterexample did not reach real committed approval")
	}
	if a.m.devices.publish(start, approvalProof(approved)) {
		t.Fatal("old connection proof resurrected after commit gap")
	}
	if _, err = a.m.approvedConnection(context.Background(), a.app); err == nil {
		t.Fatal("committed durable approval alone admitted a connection")
	}
}

func TestModuleExplicitWithdrawalWinsAgainstInflightVerify(t *testing.T) {
	var hold atomic.Bool
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var once sync.Once
	defer once.Do(func() { close(release) })
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == "HEAD" && hold.Load() {
			select {
			case entered <- struct{}{}:
			default:
			}
			select {
			case <-release:
			case <-r.Context().Done():
				return
			}
		}
		w.WriteHeader(200)
	})
	a.start(t)
	first, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if err != nil || first.State != "admitted" {
		t.Fatal("initial real approval failed")
	}
	hold.Store(true)
	done := make(chan error, 1)
	go func() {
		_, err := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, first.ApprovalVersion})
		done <- err
	}()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("real verification did not reach controlled network phase")
	}
	if err = a.m.unapproveAgent(a.f.alice, "alpha", a.agent.ID, first.ApprovalVersion); err != nil {
		t.Fatal(err)
	}
	once.Do(func() { close(release) }) // released inside the original 2s operation window
	select {
	case err = <-done:
	case <-time.After(time.Second):
		t.Fatal("verification did not join after controlled release")
	}
	if !errors.Is(err, ErrConflict) && !errors.Is(err, ErrAdmissionChanged) {
		t.Fatal("withdrawal did not cause the exact safety fence", err)
	}
	var approved agentApproval
	if err = a.f.db.Where("agent_id = ?", a.agent.ID).Take(&approved).Error; err != nil || approved.Approved || approved.Version != 2 {
		t.Fatal("inflight old result overwrote committed withdrawal")
	}
	current, ok := a.m.devices.snapshot(a.agent.ID)
	if !ok || current.Proof != (connectionProof{}) {
		t.Fatal("withdrawal lost management connection or retained business proof")
	}
}

func TestModuleReadOnlyDiagnosticsDoesNotRequireCredentialProbeOrGrantAdmission(t *testing.T) {
	var heads atomic.Int32
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { heads.Add(1); w.WriteHeader(503) })
	a.start(t)
	for _, key := range []string{"tunnel.agents.credential", "tunnel.applications.probe", "tunnel.applications.connect", "tunnel.agents.verify"} {
		a.f.removePermission(t, key)
	}
	result, err := a.m.diagnoseApplication(a.f.alice, "alpha", a.app.ID)
	if err != nil || !result.Online || !result.Reachable || result.HTTPStatus != 503 || result.Healthy != nil || result.Code != "target_reachable" {
		t.Fatal("read-only diagnostic inferred write/credential/probe or business health", err)
	}
	if heads.Load() != 1 {
		t.Fatal("diagnostics did not use exactly one fixed target request")
	}
	var approvals int64
	if err = a.f.db.Model(&agentApproval{}).Count(&approvals).Error; err != nil || approvals != 0 {
		t.Fatal("diagnostics granted business admission")
	}
	if _, err = a.m.diagnoseApplication(a.f.bob, "alpha", a.app.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("foreign owner obtained diagnostic detail")
	}
	if _, err = a.m.diagnoseApplication(context.Background(), "alpha", a.app.ID); !errors.Is(err, identity.ErrUnauthenticated) {
		t.Fatal("anonymous diagnostic accepted")
	}
	a.f.removePermission(t, "tunnel.applications.diagnostics")
	if _, err = a.m.diagnoseApplication(a.f.alice, "alpha", a.app.ID); !errors.Is(err, ErrForbidden) {
		t.Fatal("ordinary read inferred diagnostics")
	}
	if heads.Load() != 1 {
		t.Fatal("unauthorized diagnostics reached target")
	}
}

func TestModuleDelayedWithdrawalCannotCancelNewApprovalOrNewLongStream(t *testing.T) {
	commands := make(chan struct{}, 1)
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodHead {
			w.WriteHeader(200)
			return
		}
		w.Write([]byte("x"))
		w.(http.Flusher).Flush()
		if r.URL.Path == "/new" {
			select {
			case <-commands:
				w.Write([]byte("live"))
				w.(http.Flusher).Flush()
			case <-r.Context().Done():
				return
			}
		}
		<-r.Context().Done()
	})
	// A second owned SQLite connection permits a real new transaction while the
	// first transaction's COMMIT callback is paused after releasing its DB lock.
	if a.f.db.Dialector.Name() != "sqlite" {
		t.Skip("controlled SQLite post-COMMIT barrier; PostgreSQL final acceptance remains separate")
	}
	pool, e := a.f.db.DB()
	if e != nil {
		t.Fatal(e)
	}
	pool.SetMaxOpenConns(2)
	a.start(t)
	first, e := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if e != nil || first.State != "admitted" {
		t.Fatal("first actual approval failed")
	}
	cookie := a.gatewayCookie(t)
	streamClient := *a.client
	streamClient.Timeout = 0
	open := func(path string) *http.Response {
		t.Helper()
		request, _ := http.NewRequest(http.MethodGet, "https://"+a.app.PublicHost+path, nil)
		request.AddCookie(cookie)
		response, e := streamClient.Do(request)
		if e != nil || response.StatusCode != 200 {
			t.Fatal("actual long stream did not open")
		}
		t.Cleanup(func() { response.Body.Close() })
		var initial [1]byte
		if _, e = io.ReadFull(response.Body, initial[:]); e != nil || initial[0] != 'x' {
			t.Fatal("long stream target not reached")
		}
		return response
	}
	old := open("/old")
	committed := make(chan struct{})
	release := make(chan struct{})
	var paused atomic.Bool
	var once sync.Once
	defer once.Do(func() { close(release) })
	if e = a.f.db.Callback().Raw().After("gorm:raw").Register("test:hold_committed_withdrawal", func(tx *gorm.DB) {
		if tx.Error == nil && tx.Statement.SQL.String() == "COMMIT" && paused.CompareAndSwap(false, true) {
			close(committed)
			<-release
		}
	}); e != nil {
		t.Fatal(e)
	}
	done := make(chan error, 1)
	go func() { done <- a.m.unapproveAgent(a.f.alice, "alpha", a.agent.ID, first.ApprovalVersion) }()
	select {
	case <-committed:
	case <-time.After(time.Second):
		t.Fatal("withdrawal did not reach real post-COMMIT barrier")
	}
	newer, e := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, first.ApprovalVersion + 1})
	if e != nil || newer.State != "admitted" || newer.ApprovalVersion != first.ApprovalVersion+2 {
		t.Fatal("new actual approval did not commit during delayed callback", e)
	}
	current := open("/new")
	once.Do(func() { close(release) })
	select {
	case e = <-done:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("withdrawal callback did not finish")
	}
	var approved agentApproval
	if e = a.f.db.Where("agent_id = ?", a.agent.ID).Take(&approved).Error; e != nil || !approved.Approved || approved.Version != newer.ApprovalVersion {
		t.Fatal("fixture lost the new durable approval")
	}
	proof, ok := a.m.devices.snapshot(a.agent.ID)
	if !ok || proof.Proof.ApprovalVersion != newer.ApprovalVersion {
		t.Fatal("late withdrawal erased newer committed connection proof")
	}
	oldEnded := make(chan error, 1)
	go func() { var b [1]byte; _, e := old.Body.Read(b[:]); oldEnded <- e }()
	select {
	case e = <-oldEnded:
		if e == nil {
			t.Fatal("old approved stream remained usable")
		}
	case <-time.After(time.Second):
		t.Fatal("explicit withdrawal did not end old stream")
	}
	commands <- struct{}{}
	alive := make(chan bool, 1)
	go func() {
		var b [4]byte
		_, e := io.ReadFull(current.Body, b[:])
		alive <- e == nil && string(b[:]) == "live"
	}()
	select {
	case ok := <-alive:
		if !ok {
			t.Fatal("late withdrawal canceled newer actual long stream")
		}
	case <-time.After(time.Second):
		t.Fatal("newer long stream did not make progress")
	}
}

func TestModuleVerificationReferencesFailedMemberOfCompleteTargetSet(t *testing.T) {
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	otherHost := strings.Replace(a.app.PublicHost, "127.0.0.2", "127.0.0.3", 1)
	a.f.s.options.AllowedHosts = append(a.f.s.options.AllowedHosts, otherHost)
	var deniedReads atomic.Int32
	bad := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { deniedReads.Add(1); w.WriteHeader(200) }))
	defer bad.Close()
	// The second target's owned port is intentionally outside the actual Agent's
	// locally approved ACL. The first target remains healthy and diagnosable.
	broken, e := a.f.s.CreateApplication(a.f.alice, "alpha", a.site.ID, ApplicationInput{Title: "second target needs local correction", Enabled: true, ParentVersion: a.site.Version, PublicHost: otherHost, TargetURL: bad.URL})
	if e != nil {
		t.Fatal(e)
	}
	a.start(t)
	healthy, e := a.m.diagnoseApplication(a.f.alice, "alpha", a.app.ID)
	if e != nil || !healthy.Reachable {
		t.Fatalf("first target precondition: code=%s stage=%s capacity=%t", healthy.Code, healthy.Stage, errors.Is(e, ErrCapacity))
	}
	failed, e := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if e != nil || failed.State != "pending" {
		t.Fatal("complete target set did not fail")
	}
	encoded, _ := json.Marshal(failed)
	var fields map[string]any
	json.Unmarshal(encoded, &fields)
	if fields["failureApplicationId"] != broken.ID {
		t.Fatal("verification omitted the failed second application reference")
	}
	if fields["nextAction"] != "diagnose_failed_application" || strings.Contains(string(encoded), bad.URL) || strings.Contains(string(encoded), a.app.TargetURL) {
		t.Fatal("failure reference leaked address or lacks bounded next action")
	}
	local := edge.Diagnose(a.f.alice, a.cfg, edge.DiagnoseInput{TargetURL: broken.TargetURL})
	if local.Stage != "acl" || local.Code != "acl_denied" || local.Reachable || local.HTTPStatus != 0 {
		t.Fatal("exact failed target did not retain the local ACL diagnostic")
	}
	diagnosis, e := a.m.diagnoseApplication(a.f.alice, "alpha", broken.ID)
	// CONNECT submission returns before the Agent's asynchronous local dial.
	// Rejection can reach HTTP Write or Read; neither confirms remote TCP dial.
	remoteHTTPFailure := diagnosis.Stage == "target_http" && (diagnosis.Code == "target_unreachable" || diagnosis.Code == "target_http_unavailable")
	if e != nil || !diagnosis.Online || diagnosis.Reachable || diagnosis.Healthy != nil || diagnosis.HTTPStatus != 0 || !remoteHTTPFailure || deniedReads.Load() != 0 {
		t.Fatalf("pending failed target diagnosis: code=%s stage=%s online=%t reachable=%t error=%t", diagnosis.Code, diagnosis.Stage, diagnosis.Online, diagnosis.Reachable, e != nil)
	}
	connection, present := a.m.devices.snapshot(a.agent.ID)
	if !present || connection.Proof != (connectionProof{}) {
		t.Fatal("failed target diagnosis lost management connection or granted admission")
	}
	a.f.removePermission(t, "tunnel.applications.diagnostics")
	if _, e = a.m.diagnoseApplication(a.f.alice, "alpha", broken.ID); !errors.Is(e, ErrForbidden) {
		t.Fatal("failure reference granted independent diagnostics")
	}
	// A separately authorized explicit disable changes the complete safety set.
	_, e = a.f.s.UpdateApplication(a.f.alice, "alpha", broken.ID, ApplicationInput{Title: broken.Title, Enabled: false, PublicHost: broken.PublicHost, TargetURL: broken.TargetURL}, broken.Version)
	if e != nil {
		t.Fatal(e)
	}
	waitForFreshScope(t, a.m, a.agent.ID, connection.Binding)
	fixed, e := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, 0})
	if e != nil || fixed.State != "admitted" {
		t.Fatal("complete healthy remainder did not admit after explicit disable", e)
	}
	a.f.removePermission(t, "tunnel.applications.probe")
	refused, e := a.m.verifyAgent(a.f.alice, "alpha", a.agent.ID, VerifyInput{a.agent.Version, fixed.ApprovalVersion})
	encoded, _ = json.Marshal(refused)
	fields = map[string]any{}
	json.Unmarshal(encoded, &fields)
	if !errors.Is(e, ErrForbidden) || fields["failureApplicationId"] != nil {
		t.Fatal("incomplete target authorization leaked a target reference")
	}
}

func registrationCode(t *testing.T, m EnrollmentMaterial) []byte {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal("could not prepare registration")
	}
	return []byte("se1." + base64.RawURLEncoding.EncodeToString(raw))
}

func TestAgentRejectsPlainHTTPControl(t *testing.T) {
	a := newAgentRuntimeBuild(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, testConnectionHello().Info, false)
	a.cfg.ControlURL = strings.Replace(a.cfg.ControlURL, "https://", "http://", 1)
	material, err := a.f.s.RotateAgent(a.f.alice, "alpha", a.agent.ID, a.agent.Version)
	if err != nil {
		t.Fatal(err)
	}
	if obs, err := edge.RegisterObserved(context.Background(), a.cfg, registrationCode(t, material)); err == nil || obs.Stage != "configuration" {
		t.Fatal("plaintext enrollment enabled")
	}
	if err := edge.RunObservedWithBuild(context.Background(), a.cfg, a.build, nil); err == nil {
		t.Fatal("plaintext control enabled")
	}
}

// A routing change destroys the old management session, including its scope.
// Observe the new unapproved revision before issuing exactly one user write.
func waitForFreshScope(t *testing.T, m *Module, id string, previous connectionBinding) {
	t.Helper()
	var site Site
	if err := m.service.db.Where("id = ?", previous.Identity.SiteID).Take(&site).Error; err != nil || site.SafetyRevision <= previous.SiteRevision {
		t.Fatal("site revision did not change")
	}
	runtimeEventually(t, time.Now().Add(8*time.Second), func() bool {
		current, ok := m.devices.snapshot(id)
		return ok && current.Binding.Nonce != previous.Nonce && current.Binding.SiteRevision == site.SafetyRevision && current.Proof == (connectionProof{}) && m.broker.HasSession(current.Binding.brokerKey()) && !m.broker.HasSession(previous.brokerKey())
	})
	// A delayed post-commit notification for this revision cannot revoke it.
	m.changed(Change{Resource: "applications", SiteID: site.ID, SafetyRevision: site.SafetyRevision})
	if current, ok := m.devices.snapshot(id); !ok || current.Binding.SiteRevision != site.SafetyRevision {
		t.Fatal("late event removed new scope")
	}
}
