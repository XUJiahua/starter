//go:build linux && (amd64 || arm64)

package tunnel

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/routecontract"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
	"gorm.io/gorm"
)

func machineCatalogCredential(t *testing.T, a *agentRuntimeFixture) edge.Credential {
	t.Helper()
	raw, err := os.ReadFile(a.cfg.CredentialFile)
	if err != nil {
		t.Fatal("owned credential unavailable")
	}
	var c edge.Credential
	if json.Unmarshal(raw, &c) != nil {
		t.Fatal("owned credential invalid")
	}
	return c
}

func TestMachineCatalogFreshReadWhileTwoActualAgentsKeepTheirWSS(t *testing.T) {
	catalog, current, previous := wireCatalogFixture(t)
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, current.Info, true, catalog)
	a.start(t)
	site := createSite(t, a.f, a.f.alice, "alpha")
	agent := createAgent(t, a.f, a.f.alice, site)
	material, err := a.f.s.RotateAgent(a.f.alice, "alpha", agent.ID, agent.Version)
	if err != nil {
		t.Fatal("second owned Agent material failed")
	}
	dir := t.TempDir()
	if err = os.Chmod(dir, 0700); err != nil {
		t.Fatal("private second Agent directory failed")
	}
	cfg := a.cfg
	cfg.CredentialFile = filepath.Join(dir, "credential.json")
	cfg.AgentID = agent.ID
	if err = edge.Register(context.Background(), cfg, registrationCode(t, material)); err != nil {
		t.Fatal("second actual HTTPS registration failed")
	}
	b := &agentRuntimeFixture{build: previous.Info, f: a.f, m: a.m, agent: agent, cfg: cfg, roots: a.roots}
	t.Cleanup(func() {
		if b.cancel != nil {
			b.cancel()
			select {
			case <-b.done:
			case <-time.After(5 * time.Second):
				t.Error("second owned Agent did not join")
			}
		}
	})
	b.start(t)
	first, ok := a.m.devices.snapshot(a.agent.ID)
	if !ok {
		t.Fatal("first accepted Agent absent")
	}
	second, ok := a.m.devices.snapshot(b.agent.ID)
	if !ok {
		t.Fatal("second accepted Agent absent")
	}
	if cap(a.m.deviceGate) != 2 || len(a.m.deviceGate) != 2 || !a.m.broker.HasSession(first.Binding.brokerKey()) || !a.m.broker.HasSession(second.Binding.brokerKey()) {
		t.Fatal("test did not reach two actual persistent WSS sessions")
	}
	for _, active := range []*agentRuntimeFixture{a, b} {
		credential := machineCatalogCredential(t, active)
		observation, err := edge.ReadCatalog(context.Background(), active.cfg)
		if err != nil {
			t.Fatal("fresh catalogue blocked while two actual WSS are online")
		}
		if observation.AgentID() != credential.AgentID || observation.Generation() != credential.Generation || observation.Revision() != 1 || observation.Digest() != catalog.Digest() {
			t.Fatal("fresh catalogue lost exact live identity")
		}
	}
	// No third persistent connection or larger lifetime pool is introduced.
	credential := machineCatalogCredential(t, b)
	hello := agentmeta.Hello{Info: previous.Info, ConfigHash: strings.Repeat("d", 64)}
	metadata, err := hello.HeaderValue()
	if err != nil {
		t.Fatal("fixed third attempt metadata invalid")
	}
	dialer := websocket.Dialer{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: a.roots}, HandshakeTimeout: time.Second}
	conn, response, err := dialer.Dial("wss"+strings.TrimPrefix(cfg.ControlURL, "https")+"/api/starter/tunnel/agent/connect", http.Header{"Authorization": []string{"Bearer " + credential.Secret}, agentmeta.HelloHeader: []string{metadata}, remotedialer.ProtocolHeader: []string{remotedialer.ProtocolVersion}})
	if conn != nil {
		conn.Close()
	}
	if response != nil {
		response.Body.Close()
	}
	if err == nil || response == nil || response.StatusCode != 429 {
		t.Fatal("third WSS attempt bypassed original capacity2")
	}
	for _, before := range []connectionSnapshot{first, second} {
		after, ok := a.m.devices.snapshot(before.Binding.Identity.AgentID)
		if !ok || after.Binding != before.Binding || !a.m.broker.HasSession(after.Binding.brokerKey()) {
			t.Fatal("catalogue read or overload disconnected an existing WSS")
		}
	}
	if len(a.m.deviceGate) != 2 || len(a.m.enrollment) != 0 {
		t.Fatal("catalogue request leaked or changed lifetime capacity")
	}
}

func machineCatalogRequest(t *testing.T, a *agentRuntimeFixture, method, suffix string, h http.Header) (int, http.Header, []byte) {
	t.Helper()
	client := &http.Client{Transport: &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: a.roots}, DisableKeepAlives: true}, Timeout: 3 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	req, err := http.NewRequest(method, a.cfg.ControlURL+routecontract.TunnelCatalogPath+suffix, nil)
	if err != nil {
		t.Fatal("bounded request invalid")
	}
	req.Header = h.Clone()
	resp, err := client.Do(req)
	if err != nil {
		t.Fatal("owned machine HTTPS request failed")
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 8193))
	if err != nil || len(raw) > 8192 {
		t.Fatal("machine response unbounded")
	}
	return resp.StatusCode, resp.Header, raw
}

func TestMachineCatalogDefaultDoesNotSynthesizeDescriptorsAndChecksCredentialFirst(t *testing.T) {
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	c := machineCatalogCredential(t, a)
	status, headers, body := machineCatalogRequest(t, a, "GET", "", http.Header{})
	if status != 401 || strings.Contains(string(body), "catalogRevision") || headers.Get("Cache-Control") != "no-store" {
		t.Fatal("anonymous learnt operator catalogue")
	}
	status, headers, body = machineCatalogRequest(t, a, "GET", "", http.Header{"Authorization": []string{"Bearer " + c.Secret}})
	if status != 409 || headers.Get("X-Starter-Tunnel-Error") != "upgrade_catalog_not_configured" || strings.TrimSpace(string(body)) != "upgrade_catalog_not_configured" {
		t.Fatal("default current fabricated complete catalogue")
	}
	if _, err := edge.ReadCatalog(context.Background(), a.cfg); !errors.Is(err, edge.ErrCatalogNotConfigured) {
		t.Fatal("zero catalog client refusal changed")
	}
}

func TestMachineCatalogActualLoadedBundlesFiniteHTTPBoundariesAndLiveFences(t *testing.T) {
	catalog, current, _ := wireCatalogFixture(t)
	a := newAgentRuntimeCatalog(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) }, current.Info, true, catalog)
	c := machineCatalogCredential(t, a)
	valid := http.Header{"Authorization": []string{"Bearer " + c.Secret}}
	status, headers, raw := machineCatalogRequest(t, a, "GET", "", valid)
	value, err := agentartifact.DecodeCatalogResponse(raw, c.AgentID, c.Generation)
	if status != 200 || err != nil || headers.Get("Cache-Control") != "no-store" || value.CatalogRevision != 1 || value.CatalogDigest != catalog.Digest() || len(value.Bundles) != 2 {
		t.Fatal("loaded immutable catalog response mismatch")
	}
	observation, err := edge.ReadCatalog(context.Background(), a.cfg)
	if err != nil || observation.AgentID() != c.AgentID || observation.Generation() != c.Generation || observation.Revision() != 1 || observation.Digest() != catalog.Digest() {
		t.Fatal("real HTTPS client/server binding failed")
	}
	if snapshot, ok := a.m.devices.snapshot(c.AgentID); ok || snapshot.Proof != (connectionProof{}) {
		t.Fatal("catalog read manufactured connection or admission")
	}
	for _, kind := range []string{"query", "bare query", "cookie", "origin", "x-token", "duplicate bearer", "bad bearer", "header budget", "POST"} {
		t.Run(kind, func(t *testing.T) {
			h := valid.Clone()
			method, suffix := "GET", ""
			switch kind {
			case "query":
				suffix = "?agentId=other"
			case "bare query":
				suffix = "?"
			case "cookie":
				h.Set("Cookie", "session=private-marker")
			case "origin":
				h.Set("Origin", "https://other.invalid")
			case "x-token":
				h.Set("X-Token", "private-marker")
			case "duplicate bearer":
				h.Add("Authorization", "Bearer "+c.Secret)
			case "bad bearer":
				h.Set("Authorization", "Bearer invalid")
			case "header budget":
				h.Set("X-Extra", strings.Repeat("a", 65536))
			case "POST":
				method = "POST"
			}
			status, _, body := machineCatalogRequest(t, a, method, suffix, h)
			want := 401
			if method == "POST" {
				want = 405
			}
			if status != want || strings.Contains(string(body), "catalogRevision") || strings.Contains(string(body), c.Secret) {
				t.Fatal("machine boundary leaked metadata or accepted hints")
			}
		})
	}
	// Same original four short-request slots, shared with registration.
	for range 4 {
		a.m.enrollment <- struct{}{}
	}
	status, headers, _ = machineCatalogRequest(t, a, "GET", "", valid)
	for range 4 {
		<-a.m.enrollment
	}
	if status != 429 || headers.Get("X-Starter-Tunnel-Error") != "gateway_capacity" {
		t.Fatal("catalog bypassed original handshake capacity")
	}
	if err = a.f.db.Model(&agentCatalogState{}).Where("id=1").Update("revision", 2).Error; err != nil {
		t.Fatal("owned catalog mutation failed")
	}
	status, headers, raw = machineCatalogRequest(t, a, "GET", "", valid)
	if status != 409 || headers.Get("X-Starter-Tunnel-Error") != "upgrade_catalog_changed" || strings.Contains(string(raw), "bundles") {
		t.Fatal("DB/runtime pin mismatch served old catalogue")
	}
	if err = a.f.db.Model(&agentCatalogState{}).Where("id=1").Update("revision", 1).Error; err != nil {
		t.Fatal("owned catalog restore failed")
	}
	if err = a.f.db.Model(&Agent{}).Where("id=?", a.agent.ID).Update("generation", a.agent.Generation+1).Error; err != nil {
		t.Fatal("owned generation change failed")
	}
	// Generation without a credential hash change is observed, never copied from
	// a prior response; the old local credential cannot accept the new binding.
	status, _, raw = machineCatalogRequest(t, a, "GET", "", valid)
	if status != 200 {
		t.Fatal("live generation unavailable")
	}
	if _, err = agentartifact.DecodeCatalogResponse(raw, c.AgentID, c.Generation); err == nil {
		t.Fatal("historical generation response reused")
	}
	if _, err = edge.ReadCatalog(context.Background(), a.cfg); !errors.Is(err, edge.ErrCatalogRead) {
		t.Fatal("client accepted different live generation")
	}
	if err = a.f.db.Model(&Agent{}).Where("id=?", a.agent.ID).Update("credential_hash", "").Error; err != nil {
		t.Fatal("owned revocation failed")
	}
	status, _, raw = machineCatalogRequest(t, a, "GET", "", valid)
	if status != 401 || strings.Contains(string(raw), "bundles") {
		t.Fatal("revoked credential retained catalog access")
	}
}

func TestMachineCatalogDrainCancelsAndJoinsOriginalModuleRequest(t *testing.T) {
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	arrived := make(chan struct{})
	joined := make(chan struct{})
	done := make(chan error, 1)
	if err := a.f.db.Callback().Query().Before("gorm:query").Register("test:catalog_block_auth", func(tx *gorm.DB) {
		if !strings.Contains(tx.Statement.SQL.String(), "a.credential_hash=") {
			return
		}
		close(arrived)
		<-tx.Statement.Context.Done()
		close(joined)
	}); err != nil {
		t.Fatal("owned auth barrier unavailable")
	}
	t.Cleanup(func() { a.f.db.Callback().Query().Remove("test:catalog_block_auth") })
	go func() { _, err := edge.ReadCatalog(context.Background(), a.cfg); done <- err }()
	select {
	case <-arrived:
	case <-time.After(time.Second):
		a.m.Drain()
		t.Fatal("catalog did not reach real authentication query")
	}
	a.m.Drain()
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if err := a.m.Close(ctx); err != nil {
		t.Fatal("Module did not join catalog handler")
	}
	select {
	case <-joined:
	case <-ctx.Done():
		t.Fatal("auth query ignored drain context")
	}
	select {
	case err := <-done:
		if err == nil {
			t.Fatal("cancelled request served catalog")
		}
	case <-ctx.Done():
		t.Fatal("owned TLS client did not join")
	}
	if len(a.m.enrollment) != 0 || len(a.m.deviceGate) != 0 {
		t.Fatal("drain leaked original machine request slot")
	}
}

func TestMachineCatalogCloseWaitsForSlotReturn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		root, cancel := context.WithCancel(t.Context())
		defer cancel()
		m := &Module{
			root: root, cancel: cancel, devices: NewConnections(),
			closed: make(chan struct{}), enrollment: make(chan struct{}),
		}
		// Admit one request, but hold its slot return at the channel receive.
		// The missing socket rejects the request after begin, without a database.
		go func() { <-m.enrollment }()
		synctest.Wait()
		req := httptest.NewRequest(http.MethodGet, routecontract.TunnelCatalogPath, nil)
		req.Header.Set("Authorization", "Bearer "+strings.Repeat("A", 43))
		res := httptest.NewRecorder()
		go m.agentCatalog(res, req)
		synctest.Wait()
		if res.Code != http.StatusServiceUnavailable {
			t.Fatalf("unexpected socket rejection: %d", res.Code)
		}

		done := make(chan error, 1)
		go func() { done <- m.Close(t.Context()) }()
		synctest.Wait()
		select {
		case <-m.closed:
			t.Error("module closed before the catalog slot was returned")
		default:
		}
		m.enrollment <- struct{}{}
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	})
}

func TestMachineCatalogAndRegistrationShareFourActualShortRequests(t *testing.T) {
	a := newAgentRuntime(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(200) })
	credential := machineCatalogCredential(t, a)
	arrived := make(chan struct{}, 5)
	release := make(chan struct{})
	var releaseOnce sync.Once
	if err := a.f.db.Callback().Query().Before("gorm:query").Register("test:catalog_shared_capacity", func(tx *gorm.DB) {
		if !strings.Contains(tx.Statement.SQL.String(), "a.credential_hash=") {
			return
		}
		arrived <- struct{}{}
		select {
		case <-release:
		case <-tx.Statement.Context.Done():
		}
	}); err != nil {
		t.Fatal("owned shared capacity barrier failed")
	}
	var cancels []context.CancelFunc
	var requests sync.WaitGroup
	t.Cleanup(func() {
		for _, cancel := range cancels {
			cancel()
		}
		releaseOnce.Do(func() { close(release) })
		requests.Wait()
		a.f.db.Callback().Query().Remove("test:catalog_shared_capacity")
	})
	start := func() <-chan error {
		ctx, cancel := context.WithCancel(context.Background())
		cancels = append(cancels, cancel)
		done := make(chan error, 1)
		requests.Add(1)
		go func() { defer requests.Done(); _, err := edge.ReadCatalog(ctx, a.cfg); done <- err }()
		return done
	}
	results := make([]<-chan error, 4)
	for i := range results {
		results[i] = start()
	}
	for range 4 {
		select {
		case <-arrived:
		case <-time.After(time.Second):
			t.Fatal("four actual catalog requests did not reach auth")
		}
	}
	if cap(a.m.enrollment) != 4 || len(a.m.enrollment) != 4 || len(a.m.deviceGate) != 0 {
		t.Fatal("short requests consumed WSS slots or changed original short limit")
	}
	status, headers, _ := machineCatalogRequest(t, a, "GET", "", http.Header{"Authorization": []string{"Bearer " + credential.Secret}})
	if status != 429 || headers.Get("X-Starter-Tunnel-Error") != "gateway_capacity" {
		t.Fatal("fifth short catalogue request bypassed capacity")
	}
	client := &http.Client{Transport: &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: a.roots}, DisableKeepAlives: true}, Timeout: time.Second}
	defer client.CloseIdleConnections()
	req, err := http.NewRequest("POST", a.cfg.ControlURL+routecontract.TunnelEnrollmentPath, strings.NewReader("{}"))
	if err != nil {
		t.Fatal("owned registration request failed")
	}
	response, err := client.Do(req)
	if err != nil {
		t.Fatal("bounded registration overload request failed")
	}
	response.Body.Close()
	if response.StatusCode != 429 || response.Header.Get("X-Starter-Tunnel-Error") != "gateway_capacity" {
		t.Fatal("registration did not share the same four short slots")
	}
	cancels[0]()
	select {
	case err := <-results[0]:
		if !errors.Is(err, context.Canceled) {
			t.Fatal("caller cancellation lost")
		}
	case <-time.After(time.Second):
		t.Fatal("cancelled short request did not finish")
	}
	runtimeEventually(t, time.Now().Add(time.Second), func() bool { return len(a.m.enrollment) == 3 })
	last := start()
	select {
	case <-arrived:
	case <-time.After(time.Second):
		t.Fatal("cancel did not release a usable short slot")
	}
	if len(a.m.enrollment) != 4 {
		t.Fatal("replacement request did not share original short capacity")
	}
	releaseOnce.Do(func() { close(release) })
	for _, done := range append(results[1:], last) {
		select {
		case err := <-done:
			if !errors.Is(err, edge.ErrCatalogNotConfigured) {
				t.Fatal("completed short request changed default refusal")
			}
		case <-time.After(time.Second):
			t.Fatal("short response did not finish")
		}
	}
	runtimeEventually(t, time.Now().Add(time.Second), func() bool { return len(a.m.enrollment) == 0 })
	status, _, _ = machineCatalogRequest(t, a, "GET", "?rejected=1", http.Header{"Authorization": []string{"Bearer " + credential.Secret}})
	if status != 401 || len(a.m.enrollment) != 0 {
		t.Fatal("early machine rejection leaked short slot")
	}
}
