package tunnel

import (
	"context"
	"crypto/tls"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
)

func TestConnectionScopeRejectsOtherSiteEvenWhenLocalACLAllows(t *testing.T) {
	var unexpected atomic.Int32
	other := httptest.NewUnstartedServer(http.NotFoundHandler())
	other.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			unexpected.Add(1)
		}
	}
	other.Start()
	defer other.Close()
	a := newAgentRuntime(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	second := createSite(t, a.f, a.f.alice, "alpha")
	host := strings.Replace(a.app.PublicHost, "127.0.0.2", "127.0.0.3", 1)
	a.f.s.options.AllowedHosts = append(a.f.s.options.AllowedHosts, host)
	if _, err := a.f.s.CreateApplication(a.f.alice, "alpha", second.ID, ApplicationInput{Title: "other site only", PublicHost: host, TargetURL: other.URL, Enabled: true, ParentVersion: second.Version}); err != nil {
		t.Fatal(err)
	}
	// Both loopback ports have local approval. Exercise a control-side
	// request directly on this broker key to isolate enforcement in the Agent.
	port := other.Listener.Addr().(*net.TCPAddr).Port
	a.cfg.Rules[0].Ports = append(a.cfg.Rules[0].Ports, port)
	a.start(t)
	current, ok := a.m.devices.snapshot(a.agent.ID)
	if !ok {
		t.Fatal("missing WSS binding")
	}
	transport := &http.Transport{DialContext: a.m.broker.Dialer(current.Binding.brokerKey()), DisableKeepAlives: true}
	defer transport.CloseIdleConnections()
	client := &http.Client{Transport: transport, Timeout: 3 * time.Second}
	if res, err := client.Get(other.URL); err == nil {
		res.Body.Close()
		t.Fatal("Agent opened the other site's target")
	} else if errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("scope did not actively reject the request")
	}
	res, err := client.Get(a.app.TargetURL)
	if err != nil {
		t.Fatal("denial interrupted approved WSS session")
	}
	res.Body.Close()
	if res.StatusCode != http.StatusNoContent || unexpected.Load() != 0 {
		t.Fatal("unexpected socket or response after scope denial")
	}
}

// Send an actual WSS upgrade through a TLS reverse proxy preserving Host.
// Read the maximum response off the wire, then verify each endpoint and the
// nonce, device, generation and site revision selected for that socket.
func TestConnectionScopeMaximumThroughTLSReverseProxy(t *testing.T) {
	const n = agentmeta.MaxTargets
	a := newAgentRuntimeCatalog(t, func(http.ResponseWriter, *http.Request) {}, testConnectionHello().Info, true, nil, func(o *ModuleOptions) {
		_, port, _ := net.SplitHostPort(o.CatalogHosts[0])
		for i := 1; i <= n; i++ {
			o.CatalogHosts = append(o.CatalogHosts, net.JoinHostPort("127.0.0."+strconv.Itoa(i+2), port))
		}
	})
	targets := []string{strings.TrimPrefix(a.app.TargetURL, "http://")}
	add := func(i int) error {
		target := net.JoinHostPort("192.0.2.1", strconv.Itoa(8000+i))
		_, err := a.f.s.CreateApplication(a.f.alice, "alpha", a.site.ID, ApplicationInput{Title: "target " + strconv.Itoa(i), Enabled: true, ParentVersion: a.site.Version, PublicHost: a.m.options.CatalogHosts[i], TargetURL: "http://" + target})
		if err == nil {
			targets = append(targets, target)
		}
		return err
	}
	for i := 1; i < n; i++ {
		if err := add(i); err != nil {
			t.Fatal(err)
		}
	}
	backend, _ := url.Parse(a.cfg.ControlURL)
	reverse := httputil.NewSingleHostReverseProxy(backend)
	trusted := &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: a.roots}
	transport := &http.Transport{TLSClientConfig: trusted}
	reverse.Transport = transport
	defer transport.CloseIdleConnections()
	proxy := httptest.NewUnstartedServer(reverse)
	certificate, _, _ := controlCertificate(t)
	proxy.TLS = &tls.Config{MinVersion: tls.VersionTLS12, Certificates: []tls.Certificate{certificate}}
	proxy.StartTLS()
	defer proxy.Close()
	raw, err := os.ReadFile(a.cfg.CredentialFile)
	if err != nil {
		t.Fatal("missing test credential")
	}
	credential, err := edge.ParseCredential(raw, a.agent.ID, a.cfg.ControlURL)
	if err != nil {
		t.Fatal("invalid test credential")
	}
	hello := testConnectionHello()
	value, _ := hello.HeaderValue()
	headers := http.Header{"Authorization": []string{"Bearer " + credential.Secret}, remotedialer.ProtocolHeader: []string{remotedialer.ProtocolVersion}, agentmeta.HelloHeader: []string{value}}
	dialer := websocket.Dialer{TLSClientConfig: trusted, HandshakeTimeout: 3 * time.Second, NetDialContext: func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, proxy.Listener.Addr().String())
	}}
	conn, res, err := dialer.Dial("wss://"+backend.Host+"/api/starter/tunnel/agent/connect", headers)
	if err != nil {
		t.Fatal("maximum scope failed real HTTP upgrade")
	}
	defer conn.Close()
	ack, err := agentmeta.ReadAck(res.Header, hello)
	if err != nil {
		t.Fatal("missing ACK through proxy")
	}
	scope, err := agentmeta.ReadScope(res.Header, ack.Nonce, a.agent.ID, a.agent.Generation)
	if err != nil || len(scope.Targets) != n {
		t.Fatal("incomplete or unbound target scope")
	}
	for _, addr := range targets {
		if !scope.Allows("tcp", addr) {
			t.Fatal("expected endpoint missing from scope")
		}
	}
	runtimeEventually(t, time.Now().Add(2*time.Second), func() bool {
		c, ok := a.m.devices.snapshot(a.agent.ID)
		return ok && c.Binding.Nonce == ack.Nonce && c.Binding.SiteRevision == scope.SiteRevision
	})
	id := AgentIdentity{AgentID: a.agent.ID, SiteID: a.site.ID, TenantID: "alpha", Generation: a.agent.Generation}
	if !errors.Is(add(n), ErrCapacity) {
		t.Fatal("write limit exceeds the scope contract")
	}
	if _, addresses, err := a.f.s.connectionTargets(a.f.alice, id); err != nil || len(addresses) != n {
		t.Fatal("maximum target scope was truncated")
	}
	id.Generation--
	if _, _, err := a.f.s.connectionTargets(a.f.alice, id); !errors.Is(err, ErrDeviceAuthentication) {
		t.Fatal("withdrawn generation received target scope")
	}
}
