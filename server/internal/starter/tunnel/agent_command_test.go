package tunnel

import (
	"bufio"
	"bytes"
	"context"
	"crypto/x509"
	"encoding/json"
	"encoding/pem"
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

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/agentmeta"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/edge"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/transportevent"
	"github.com/google/uuid"
	"github.com/rancher/remotedialer"
)

func TestStandaloneAgentRegistersPrivatelyAndUsesRealWSS(t *testing.T) {
	standaloneApprovedAgent(t, nil)
}

func TestStandaloneAgentWaitsForRealControllerPublication(t *testing.T) {
	standaloneApprovedAgent(t, &standalonePublicationBarrier{entered: make(chan struct{}), release: make(chan struct{})})
}

// Hold the real HTTPS101 after the Agent can read it, before Upgrade returns
// and the controller publishes its Session. This is test-only scheduling.
type standalonePublicationBarrier struct {
	entered, release  chan struct{}
	written, released sync.Once
}

func (b *standalonePublicationBarrier) held() bool {
	select {
	case <-b.release:
		return false
	default:
		return true
	}
}
func (b *standalonePublicationBarrier) resume() { b.released.Do(func() { close(b.release) }) }

type standaloneUpgradeWriter struct {
	http.ResponseWriter
	barrier *standalonePublicationBarrier
}

func (w *standaloneUpgradeWriter) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	c, rw, err := http.NewResponseController(w.ResponseWriter).Hijack()
	if err != nil {
		return nil, nil, err
	}
	wrapped := &standaloneUpgradeConn{Conn: c, barrier: w.barrier}
	return wrapped, bufio.NewReadWriter(rw.Reader, bufio.NewWriter(wrapped)), nil
}

type standaloneUpgradeConn struct {
	net.Conn
	barrier *standalonePublicationBarrier
}

func (c *standaloneUpgradeConn) NetConn() net.Conn { return c.Conn }
func (c *standaloneUpgradeConn) Write(data []byte) (int, error) {
	n, err := c.Conn.Write(data)
	if err == nil && n == len(data) && bytes.HasPrefix(data, []byte("HTTP/1.1 101 ")) {
		c.barrier.written.Do(func() { close(c.barrier.entered); <-c.barrier.release })
	}
	return n, err
}
func waitStandaloneStartup(t *testing.T, connected <-chan struct{}, deadline time.Time, ready func() bool, disconnected <-chan edge.StatusEvent) {
	t.Helper()
	timer := time.NewTimer(time.Until(deadline))
	defer timer.Stop()
	select {
	case <-connected:
	case <-disconnected:
		t.Fatal("standalone disconnected before startup readiness")
	case <-timer.C:
		t.Fatal("standalone WSS did not connect")
	}
	ticker := time.NewTicker(time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-disconnected:
			t.Fatal("standalone disconnected before controller publication")
		case <-timer.C:
			t.Fatal("standalone controller did not publish within startup deadline")
		default:
		}
		if ready() {
			return
		}
		select {
		case <-disconnected:
			t.Fatal("standalone disconnected before controller publication")
		case <-timer.C:
			t.Fatal("standalone controller did not publish within startup deadline")
		case <-ticker.C:
		}
	}
}

func standaloneApprovedAgent(t *testing.T, publication *standalonePublicationBarrier) {
	t.Helper()
	if publication != nil {
		defer publication.resume()
	}
	f := setupService(t)
	site := createSite(t, f, f.alice, "alpha")
	agent := createAgent(t, f, f.alice, site)
	material, e := f.s.RotateAgent(f.alice, "alpha", agent.ID, 1)
	if e != nil {
		t.Fatal(e)
	}
	var targetCalls atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetCalls.Add(1)
		if r.Method != "POST" {
			t.Error("wrong forwarded method")
		}
		io.Copy(w, r.Body)
	}))
	defer target.Close()
	_, portText, e := net.SplitHostPort(target.Listener.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	port, e := strconv.Atoi(portText)
	if e != nil {
		t.Fatal(e)
	}
	var enrollmentCalls atomic.Int32
	broker := remotedialer.New(func(r *http.Request) (string, bool, error) {
		secret, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok {
			return "", false, nil
		}
		machine, e := f.s.AuthenticateAgent(r.Context(), secret)
		if e != nil {
			return "", false, nil
		}
		return machine.AgentID, true, nil
	}, func(w http.ResponseWriter, r *http.Request, status int, e error) { w.WriteHeader(status) })
	control := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/starter/tunnel/agent/enroll":
			enrollmentCalls.Add(1)
			var body struct{ TenantID, SiteID, AgentID, Token string }
			if json.NewDecoder(io.LimitReader(r.Body, 8192)).Decode(&body) != nil {
				w.WriteHeader(400)
				return
			}
			credential, e := f.s.RegisterAgent(r.Context(), body.TenantID, body.SiteID, body.AgentID, body.Token)
			if e != nil {
				w.WriteHeader(401)
				return
			}
			json.NewEncoder(w).Encode(credential)
		case "/api/starter/tunnel/agent/connect":
			if publication != nil {
				w = &standaloneUpgradeWriter{ResponseWriter: w, barrier: publication}
			}
			hello, err := agentmeta.ReadHello(r.Header, testConnectionHello().Info)
			if err != nil {
				w.WriteHeader(426)
				return
			}
			ack, err := (agentmeta.Ack{Hello: hello, Nonce: uuid.NewString()}).HeaderValue()
			if err != nil {
				w.WriteHeader(426)
				return
			}
			broker.ServeHTTPWithHeaders(w, r, http.Header{agentmeta.AckHeader: []string{ack}})
		default:
			w.WriteHeader(404)
		}
	}))
	defer control.Close()
	private := t.TempDir()
	if e = os.Chmod(private, 0700); e != nil {
		t.Fatal(e)
	}
	cert, e := x509.ParseCertificate(control.TLS.Certificates[0].Certificate[0])
	if e != nil {
		t.Fatal(e)
	}
	caPath := filepath.Join(private, "ca.pem")
	if e = os.WriteFile(caPath, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: cert.Raw}), 0600); e != nil {
		t.Fatal(e)
	}
	materialPath := filepath.Join(private, "enrollment.json")
	raw, e := json.Marshal(material)
	if e != nil {
		t.Fatal(e)
	}
	if e = os.WriteFile(materialPath, raw, 0600); e != nil {
		t.Fatal(e)
	}
	cfg := edge.Config{ControlURL: control.URL, CAFile: caPath, CredentialFile: filepath.Join(private, "credential.json"), Rules: []edge.Rule{{CIDR: "127.0.0.1/32", Host: "127.0.0.1", Ports: []int{port}}}}
	if e = edge.Register(context.Background(), cfg, materialPath); e != nil {
		t.Fatal("real HTTPS registration failed")
	}
	stat, e := os.Stat(cfg.CredentialFile)
	if e != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("device credential not private")
	}
	if e = edge.Register(context.Background(), cfg, materialPath); e == nil || enrollmentCalls.Load() != 1 {
		t.Fatal("existing private credential was overwritten or enrollment retried")
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	connected := make(chan struct{})
	disconnected := make(chan edge.StatusEvent, 1)
	done := make(chan error, 1)
	joined := false
	defer func() {
		cancel()
		if !joined {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("standalone owned worker did not join")
			}
		}
	}()
	var once sync.Once
	startupDeadline := time.Now().Add(5 * time.Second)
	go func() {
		done <- edge.RunObservedWithBuild(ctx, cfg, testConnectionHello().Info, func(event edge.StatusEvent) {
			if event.Status == "connected" {
				once.Do(func() { close(connected) })
			}
			if event.Status == "disconnected" {
				select {
				case disconnected <- event:
				default:
				}
			}
		})
	}()
	observePublication := func() bool {
		if publication == nil {
			return true
		}
		select {
		case <-publication.entered:
		case <-time.After(time.Until(startupDeadline)):
			return false
		}
		didConnect := false
		select {
		case <-connected:
			didConnect = true
		default:
		}
		t.Logf("finite_standalone_publication connected=%t barrierHeld=%t registryAbsent=%t rootActive=%t", didConnect, publication.held(), !broker.HasSession(agent.ID), ctx.Err() == nil)
		return true
	}
	ready := func() bool {
		present := broker.HasSession(agent.ID)
		if publication != nil && publication.held() {
			if !observePublication() {
				return false
			}
			publication.resume()
		}
		return present
	}
	waitStandaloneStartup(t, connected, startupDeadline, ready, disconnected)
	dial := broker.Dialer(agent.ID)
	transport := &http.Transport{DisableKeepAlives: true, DialContext: func(dialCtx context.Context, network, address string) (net.Conn, error) {
		if publication == nil || !publication.held() {
			return dial(dialCtx, network, address)
		}
		if !observePublication() {
			publication.resume()
			return nil, context.DeadlineExceeded
		}
		c, err := dial(dialCtx, network, address)
		t.Logf("finite_standalone_lookup registryLookupMissing=%t targetRequests=%d", err != nil && err.Error() == "failed to find Session for client "+agent.ID, targetCalls.Load())
		publication.resume()
		return c, err
	}}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 5 * time.Second}
	res, e := client.Post(target.URL+"/echo?kept=1", "application/octet-stream", strings.NewReader("through-real-agent"))
	if e != nil {
		class, code := transportevent.Classify(e)
		t.Logf("finite_standalone_request class=%s closeCode=%d contextActive=%t sessionPresent=%t", class, code, ctx.Err() == nil, broker.HasSession(agent.ID))
		select {
		case event := <-disconnected:
			t.Logf("finite_standalone_peer class=%s closeCode=%d httpStatus=%d", event.Code, event.CloseCode, event.HTTPStatus)
		default:
		}
		t.Fatal("approved target request failed")
	}
	reply, e := io.ReadAll(res.Body)
	res.Body.Close()
	if e != nil || string(reply) != "through-real-agent" {
		t.Fatal("real agent changed body")
	}
	denied, e := client.Get("http://127.0.0.1:1/denied")
	if denied != nil {
		denied.Body.Close()
	}
	if e == nil {
		t.Fatal("local port policy bypassed")
	}
	if targetCalls.Load() != 1 {
		t.Fatal("first business request was replayed or did not reach its target exactly once")
	}
	cancel()
	select {
	case e = <-done:
		joined = true
		if e != nil {
			t.Fatal("agent cancellation failed")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("agent did not join tunnel shutdown")
	}
}
