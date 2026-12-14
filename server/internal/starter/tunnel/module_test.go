package tunnel

import (
	"bufio"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
	"github.com/gorilla/websocket"
)

func moduleCertificate(t *testing.T) (tls.Certificate, []byte, *x509.CertPool) {
	t.Helper()
	key, e := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if e != nil {
		t.Fatal(e)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(17), Subject: pkix.Name{CommonName: "task-loopback-only"}, IPAddresses: []net.IP{net.ParseIP("127.0.0.1"), net.ParseIP("127.0.0.2")}, NotBefore: time.Now().Add(-time.Minute), NotAfter: time.Now().Add(time.Hour), BasicConstraintsValid: true, IsCA: true, KeyUsage: x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign, ExtKeyUsage: []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
	der, e := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if e != nil {
		t.Fatal(e)
	}
	parsed, e := x509.ParseCertificate(der)
	if e != nil {
		t.Fatal(e)
	}
	roots := x509.NewCertPool()
	roots.AddCert(parsed)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}), roots
}
func TestModuleRealGatewayWSSSSESurviveBusinessTimeoutAndLiveRoleRevocation(t *testing.T) {
	f := setupService(t)
	certificate, certificatePEM, roots := moduleCertificate(t)
	control := httptest.NewUnstartedServer(http.NotFoundHandler())
	defer control.Close()
	_, controlPort, _ := net.SplitHostPort(control.Listener.Addr().String())
	console := "https://" + control.Listener.Addr().String()
	appHost := net.JoinHostPort("127.0.0.2", controlPort)
	appOrigin := "https://" + appHost
	principal, _ := identity.FromContext(f.alice)
	module, e := NewModule(context.Background(), f.db, ModuleOptions{Build: testConnectionHello().Info, ConsoleURL: console, ApplicationHosts: []string{appHost}, Capture: func(context.Context, *http.Request) (SessionReference, error) { return fixtureReference(), nil }, Verify: func(ctx context.Context, ref SessionReference) (identity.Principal, error) {
		if ref.Reference != fixtureReference().Reference {
			return identity.Principal{}, identity.ErrUnauthenticated
		}
		return principal, nil
	}})
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if e := module.Close(ctx); e != nil {
			t.Error("module did not join owned handlers")
		}
	})
	f.s = module.service
	handler, e := module.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(404) }))
	if e != nil {
		t.Fatal(e)
	}
	control.Config.Handler = handler
	control.Config.ConnContext = ConnectionContext
	control.Config.ReadTimeout = 30 * time.Second
	control.Config.WriteTimeout = 30 * time.Second
	control.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}
	control.StartTLS()
	heldArrivals := make(chan struct{}, 8)
	var forbiddenAfterWait atomic.Int64
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != appHost || r.Header.Get("X-Token") != "" || r.Header.Get("Forwarded") != "" {
			t.Error("public authority/header boundary failed")
			w.WriteHeader(500)
			return
		}
		for _, cookie := range r.Cookies() {
			if reservedCookie(cookie.Name) {
				t.Error("gateway/control cookie leaked upstream")
				w.WriteHeader(500)
				return
			}
		}
		switch r.URL.Path {
		case "/held":
			w.WriteHeader(200)
			w.(http.Flusher).Flush()
			heldArrivals <- struct{}{}
			<-r.Context().Done()
		case "/forbidden-after-wait":
			forbiddenAfterWait.Add(1)
			w.WriteHeader(200)
		case "/ws":
			upgrader := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return r.Header.Get("Origin") == appOrigin }}
			ws, e := upgrader.Upgrade(w, r, nil)
			if e != nil {
				return
			}
			defer ws.Close()
			for {
				kind, data, e := ws.ReadMessage()
				if e != nil {
					return
				}
				if ws.WriteMessage(kind, data) != nil {
					return
				}
			}
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			ticker := time.NewTicker(100 * time.Millisecond)
			defer ticker.Stop()
			for {
				select {
				case <-r.Context().Done():
					return
				case <-ticker.C:
					if _, e := io.WriteString(w, "data: alive\n\n"); e != nil {
						return
					}
					w.(http.Flusher).Flush()
				}
			}
		default:
			w.Header().Set("X-Edge", "through-tunnel")
			io.WriteString(w, "edge application")
		}
	}))
	defer target.Close()
	_, portText, _ := net.SplitHostPort(target.Listener.Addr().String())
	port, _ := strconv.Atoi(portText)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	app, e := f.s.CreateApplication(f.alice, "alpha", site.ID, ApplicationInput{Title: "Real gateway", Enabled: true, ParentVersion: 1, PublicHost: appHost, TargetURL: target.URL})
	if e != nil {
		t.Fatal(e)
	}
	material, e := f.s.RotateAgent(f.alice, "alpha", agent.ID, 1)
	if e != nil {
		t.Fatal(e)
	}
	private := t.TempDir()
	os.Chmod(private, 0700)
	caPath := filepath.Join(private, "ca.pem")
	os.WriteFile(caPath, certificatePEM, 0600)
	enrollmentPath := filepath.Join(private, "enrollment.json")
	encoded, _ := json.Marshal(material)
	os.WriteFile(enrollmentPath, encoded, 0600)
	cfg := edge.Config{ControlURL: console, CAFile: caPath, CredentialFile: filepath.Join(private, "credential.json"), Rules: []edge.Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{port}}}}
	if e = edge.Register(context.Background(), cfg, enrollmentPath); e != nil {
		t.Fatal("module HTTPS enrollment failed")
	}
	agentCtx, stopAgent := context.WithCancel(context.Background())
	agentDone := make(chan error, 1)
	connected := make(chan struct{})
	var once sync.Once
	startupDeadline := time.Now().Add(5 * time.Second)
	go func() {
		agentDone <- edge.RunObservedWithBuild(agentCtx, cfg, testConnectionHello().Info, func(event edge.StatusEvent) {
			if event.Status == "connected" {
				once.Do(func() { close(connected) })
			}
		})
	}()
	defer func() {
		stopAgent()
		select {
		case <-agentDone:
		case <-time.After(5 * time.Second):
			t.Error("edge did not stop")
		}
	}()
	select {
	case <-connected:
	case <-time.After(time.Until(startupDeadline)):
		t.Fatal("real module WSS did not connect")
	}
	untilPublished := startupDeadline
	for {
		bound, present := module.devices.snapshot(agent.ID)
		if present && module.broker.HasSession(bound.Binding.brokerKey()) {
			break
		}
		if time.Now().After(untilPublished) {
			t.Fatal("controller did not publish authenticated nonce")
		}
		time.Sleep(time.Millisecond)
	}
	registered, err := f.s.GetAgent(f.alice, "alpha", agent.ID)
	if err != nil {
		t.Fatal(err)
	}
	verified, err := module.verifyAgent(f.alice, "alpha", agent.ID, VerifyInput{registered.Version, 0})
	if err != nil || verified.State != "admitted" {
		t.Fatal("explicit fresh agent verification failed", err)
	}
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		if address != appHost {
			return nil, ErrTarget
		}
		return (&net.Dialer{}).DialContext(ctx, network, control.Listener.Addr().String())
	}
	transport := &http.Transport{Proxy: nil, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, DialContext: dial, DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 50 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	entry, e := client.Get(launch.EntryURL)
	if e != nil {
		t.Fatal("real HTTPS entry failed")
	}
	entry.Body.Close()
	if entry.StatusCode != 303 || entry.Header.Get("Location") != "/" || entry.Header.Get("Cache-Control") != "no-store" || entry.Header.Get("Referrer-Policy") != "no-referrer" {
		t.Fatal("entry did not clear its query safely")
	}
	cookies := entry.Cookies()
	if len(cookies) != 1 || cookies[0].Name != "__Host-starter_gateway" || !cookies[0].Secure || !cookies[0].HttpOnly || cookies[0].Domain != "" {
		t.Fatal("entry did not set host-only gateway cookie")
	}
	cookie := cookies[0]
	get := func(path string) *http.Response {
		r, _ := http.NewRequest("GET", appOrigin+path, nil)
		r.AddCookie(cookie)
		r.AddCookie(&http.Cookie{Name: "__Host-starter_control_oidc", Value: "must-not-leak"})
		r.Header.Set("X-Token", "must-not-leak")
		r.Header.Set("Forwarded", "host=evil")
		response, e := client.Do(r)
		if e != nil {
			t.Fatal("gateway request failed")
		}
		return response
	}
	response := get("/")
	body, e := io.ReadAll(response.Body)
	response.Body.Close()
	if e != nil || response.StatusCode != 200 || string(body) != "edge application" || response.Header.Get("X-Edge") != "through-tunnel" {
		t.Fatal("real gateway response failed")
	}
	replay, e := client.Get(launch.EntryURL)
	if e != nil {
		t.Fatal("entry replay request failed")
	}
	replay.Body.Close()
	if replay.StatusCode != 401 {
		t.Fatal("real gateway replay accepted")
	}

	// The ninth request authorizes version1, then waits behind eight real streams.
	// Disable at version2 while it waits: the postcommit event precedes its watcher
	// registration. The existing post-watch DB fence must reject before a dial.
	heldResponses := []*http.Response{}
	for i := 0; i < 8; i++ {
		heldResponses = append(heldResponses, get("/held"))
		select {
		case <-heldArrivals:
		case <-time.After(time.Second):
			t.Fatal("held target did not start")
		}
	}
	type pendingReply struct {
		response *http.Response
		err      error
	}
	queued := make(chan pendingReply, 1)
	go func() {
		r, _ := http.NewRequest("GET", appOrigin+"/forbidden-after-wait", nil)
		r.AddCookie(cookie)
		response, e := client.Do(r)
		queued <- pendingReply{response, e}
	}()
	until := time.Now().Add(time.Second)
	for {
		module.mu.Lock()
		waiting := module.capacityChanged != nil
		module.mu.Unlock()
		if waiting {
			break
		}
		if time.Now().After(until) {
			t.Fatal("real request did not wait at edge admission")
		}
		time.Sleep(time.Millisecond)
	}
	updated, e := f.s.UpdateApplication(f.alice, "alpha", app.ID, ApplicationInput{Title: "Disabled while queued", Enabled: false, PublicHost: appHost, TargetURL: target.URL}, app.Version)
	if e != nil {
		t.Fatal(e)
	}
	select {
	case reply := <-queued:
		if reply.response != nil {
			reply.response.Body.Close()
			if reply.response.StatusCode == 200 {
				t.Fatal("old version forwarded after wait")
			}
		} else if reply.err == nil {
			t.Fatal("missing queued response")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("queued request survived admission deadline")
	}
	for _, r := range heldResponses {
		r.Body.Close()
	}
	if forbiddenAfterWait.Load() != 0 {
		t.Fatal("waiting request dialed/wrote using stale version")
	}
	// A fresh explicit enable creates a new safety revision, never resurrects
	// the queued request. Pure title changes now deliberately preserve routing.
	updated, e = f.s.UpdateApplication(f.alice, "alpha", app.ID, ApplicationInput{Title: "Enabled again", Enabled: true, PublicHost: appHost, TargetURL: target.URL}, updated.Version)
	if e != nil {
		t.Fatal(e)
	}
	verified, err = module.verifyAgent(f.alice, "alpha", agent.ID, VerifyInput{registered.Version, verified.ApprovalVersion})
	if err != nil || verified.State != "admitted" {
		t.Fatal("reenabled target did not require fresh approval", err)
	}
	app = updated
	fresh, e := f.s.Launch(f.alice, "alpha", app.ID, app.Version, fixtureReference())
	if e != nil {
		t.Fatal(e)
	}
	freshEntry, e := client.Get(fresh.EntryURL)
	if e != nil {
		t.Fatal(e)
	}
	freshEntry.Body.Close()
	if freshEntry.StatusCode != 303 || len(freshEntry.Cookies()) != 1 {
		t.Fatal("fresh gateway after version change unavailable")
	}
	cookie = freshEntry.Cookies()[0]

	sse := get("/sse")
	defer sse.Body.Close()
	if sse.StatusCode != 200 {
		t.Fatal("SSE did not start")
	}
	reader := bufio.NewReader(sse.Body)
	wsDialer := &websocket.Dialer{NetDialContext: dial, TLSClientConfig: &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12}, HandshakeTimeout: 5 * time.Second}
	ws, upgrade, e := wsDialer.Dial("wss://"+appHost+"/ws", http.Header{"Cookie": []string{cookie.String()}, "Origin": []string{appOrigin}})
	if e != nil {
		t.Fatal("real gateway WS failed")
	}
	upgrade.Body.Close()
	defer ws.Close()
	started := time.Now()
	messages := 0
	for time.Since(started) < 35*time.Second {
		payload := []byte(fmt.Sprintf("frame-%d", messages))
		if e = ws.WriteMessage(websocket.TextMessage, payload); e != nil {
			t.Fatal("WS stopped before business timeout")
		}
		_, reply, e := ws.ReadMessage()
		if e != nil || string(reply) != string(payload) {
			t.Fatal("WS tunnel changed/stopped frame")
		}
		if _, e = reader.ReadString('\n'); e != nil {
			t.Fatal("SSE stopped before business timeout")
		}
		messages++
		time.Sleep(100 * time.Millisecond)
	}
	revoked := time.Now()
	f.removePermission(t, "tunnel.applications.connect")
	denied := get("/")
	denied.Body.Close()
	if denied.StatusCode != 403 {
		t.Fatal("new request ignored revoked connect")
	}
	wsStopped := make(chan error, 1)
	sseStopped := make(chan error, 1)
	go func() {
		for {
			if _, _, e := ws.ReadMessage(); e != nil {
				wsStopped <- e
				return
			}
		}
	}()
	go func() { _, e := io.Copy(io.Discard, reader); sseStopped <- e }()
	for _, done := range []chan error{wsStopped, sseStopped} {
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatal("live revoked WS/SSE did not stop within10s")
		}
	}
	elapsed := time.Since(revoked)
	if elapsed > 10*time.Second {
		t.Fatal("combined withdrawal exceeded10s")
	}
	module.Drain()
	closeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if e = module.Close(closeCtx); e != nil {
		t.Fatal("module did not drain actual handlers")
	}
	if _, e = f.s.GetSite(f.alice, "alpha", site.ID); e != nil {
		t.Fatal("disable/drain removed persisted data")
	}
	t.Logf("classification=loopback-module-not-TN08 trustedFixtureIdentity=true streamSeconds=%.2f echoedWSFrames=%d revocationMilliseconds=%d", time.Since(started).Seconds(), messages, elapsed.Milliseconds())
}
