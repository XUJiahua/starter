package tunnel

import (
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

type blockingCloseConn struct {
	net.Conn
	closeOnce sync.Once
	started   chan struct{}
	release   chan struct{}
	finished  chan struct{}
	err       error
}

func (c *blockingCloseConn) Close() error {
	c.closeOnce.Do(func() {
		close(c.started)
		<-c.release
		c.err = c.Conn.Close()
		close(c.finished)
	})
	<-c.finished
	return c.err
}

func TestProxyClosesTrackedUpstreamBeforeReturn(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/javascript")
		_, _ = io.WriteString(w, "edge application asset")
	}))
	t.Cleanup(upstream.Close)

	target, err := ValidateTarget("https://edge.example", upstream.URL, "https://console.example", []string{"edge.example"})
	if err != nil {
		t.Fatal(err)
	}
	var (
		observedMu sync.Mutex
		observed   *blockingCloseConn
		releaseMu  sync.Mutex
		releaseCh  = make(chan struct{})
		releaseSet = false
	)
	release := func() {
		releaseMu.Lock()
		defer releaseMu.Unlock()
		if !releaseSet {
			releaseSet = true
			close(releaseCh)
		}
	}
	proxy, err := newApplicationProxy(target, func(ctx context.Context, network, address string) (net.Conn, error) {
		conn, err := (&net.Dialer{}).DialContext(ctx, network, upstream.Listener.Addr().String())
		if err != nil {
			return nil, err
		}
		blocking := &blockingCloseConn{Conn: conn, started: make(chan struct{}), release: releaseCh, finished: make(chan struct{})}
		observedMu.Lock()
		observed = blocking
		observedMu.Unlock()
		return blocking, nil
	}, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.ServeHTTP(w, r)
		close(served)
	}))
	t.Cleanup(server.Close)
	// Release the held Close before server.Close can wait for its handler.
	t.Cleanup(release)

	client := &http.Client{Transport: &http.Transport{Proxy: nil, DisableKeepAlives: true}}
	request, err := http.NewRequest(http.MethodGet, server.URL+"/asset.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "edge.example"
	response, err := client.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if err != nil || response.StatusCode != http.StatusOK || string(body) != "edge application asset" {
		t.Fatalf("fixture response failed: status=%d err=%v", response.StatusCode, err)
	}
	observedMu.Lock()
	conn := observed
	observedMu.Unlock()
	if conn == nil {
		t.Fatal("fixture upstream dial not observed")
	}
	select {
	case <-conn.started:
	case <-time.After(3 * time.Second):
		t.Fatal("tracked upstream connection Close was not reached")
	}
	select {
	case <-served:
		t.Fatal("proxy returned while tracked upstream stream Close was still pending; per-site slot released before remote stream close")
	case <-time.After(100 * time.Millisecond):
	}
	release()
	select {
	case <-served:
	case <-time.After(3 * time.Second):
		t.Fatal("proxy did not finish after tracked upstream Close was released")
	}
}

func TestProxyJoinsCanceledInFlightDialBeforeReturn(t *testing.T) {
	target, err := ValidateTarget("https://edge.example", "http://private.test", "https://console.example", []string{"edge.example"})
	if err != nil {
		t.Fatal(err)
	}
	dialStarted := make(chan struct{})
	dialRelease := make(chan struct{})
	closeRelease := make(chan struct{})
	var dialOnce, closeOnce sync.Once
	releaseDial := func() { dialOnce.Do(func() { close(dialRelease) }) }
	releaseClose := func() { closeOnce.Do(func() { close(closeRelease) }) }
	pipeClient, pipeServer := net.Pipe()
	t.Cleanup(func() { _ = pipeServer.Close() })
	var closeObserved sync.Once
	closeStarted := make(chan struct{})
	closeObservedCh := make(chan struct{}, 1)
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		closeObserved.Do(func() { close(dialStarted) })
		waitForSignalOrCancellation(ctx, dialRelease)
		blocking := &blockingCloseConn{Conn: pipeClient, started: closeStarted, release: closeRelease, finished: make(chan struct{})}
		closeObservedCh <- struct{}{}
		return blocking, nil
	}
	proxy, err := newApplicationProxy(target, dial, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.ServeHTTP(w, r)
		close(served)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(func() {
		releaseClose()
		releaseDial()
	})

	clientTransport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	client := &http.Client{Transport: clientTransport}
	t.Cleanup(clientTransport.CloseIdleConnections)
	requestContext, cancelRequest := context.WithCancel(context.Background())
	defer cancelRequest()
	request, err := http.NewRequestWithContext(requestContext, http.MethodGet, server.URL+"/asset.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "edge.example"
	requestDone := make(chan error, 1)
	go func() {
		response, requestErr := client.Do(request)
		if response != nil {
			_ = response.Body.Close()
		}
		requestDone <- requestErr
	}()
	select {
	case <-dialStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("fixture dial did not start")
	}
	cancelRequest()
	select {
	case requestErr := <-requestDone:
		if requestErr == nil {
			t.Fatal("canceled request succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("canceled request did not return from getConn/RoundTrip")
	}
	select {
	case <-served:
		t.Fatal("proxy returned and released its gateway slot while canceled DialContext was still in flight")
	case <-time.After(100 * time.Millisecond):
	}
	releaseDial()
	select {
	case <-closeObservedCh:
	case <-time.After(3 * time.Second):
		t.Fatal("late dial result was not retired by proxy")
	}
	select {
	case <-closeStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("late dial result Close was not started")
	}
	select {
	case <-served:
		t.Fatal("proxy returned while late dial result Close was still pending")
	case <-time.After(100 * time.Millisecond):
	}
	releaseClose()
	select {
	case <-served:
	case <-time.After(3 * time.Second):
		t.Fatal("proxy did not finish after late dial result Close was released")
	}
}

func TestProxyCanceledDialRetiresFinite(t *testing.T) {
	target, err := ValidateTarget("https://edge.example", "http://private.test", "https://console.example", []string{"edge.example"})
	if err != nil {
		t.Fatal(err)
	}
	dialStarted := make(chan struct{})
	dial := func(ctx context.Context, network, address string) (net.Conn, error) {
		close(dialStarted)
		<-ctx.Done()
		return nil, ctx.Err()
	}
	proxy, err := newApplicationProxy(target, dial, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	served := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		proxy.ServeHTTP(w, r)
		close(served)
	}))
	t.Cleanup(server.Close)
	clientTransport := &http.Transport{Proxy: nil, DisableKeepAlives: true}
	client := &http.Client{Transport: clientTransport}
	t.Cleanup(clientTransport.CloseIdleConnections)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, server.URL+"/asset.js", nil)
	if err != nil {
		t.Fatal(err)
	}
	request.Host = "edge.example"
	requestDone := make(chan error, 1)
	go func() {
		response, requestErr := client.Do(request)
		if response != nil {
			_ = response.Body.Close()
		}
		requestDone <- requestErr
	}()
	select {
	case <-dialStarted:
	case <-time.After(3 * time.Second):
		t.Fatal("fixture dial did not start")
	}
	cancel()
	select {
	case requestErr := <-requestDone:
		if requestErr == nil {
			t.Fatal("canceled request succeeded")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("canceled request did not return")
	}
	select {
	case <-served:
	case <-time.After(3 * time.Second):
		t.Fatal("cancellation-aware dial did not retire within the request lifecycle")
	}
}

func TestUpstreamLifecycleRejectsLateStartAfterClose(t *testing.T) {
	lifecycle := newUpstreamLifecycle()
	_, finish, admitted := lifecycle.beginDial(context.Background())
	if !admitted || finish == nil {
		t.Fatal("initial dial admission failed")
	}
	closed := make(chan struct{})
	go func() {
		lifecycle.close(nil)
		close(closed)
	}()
	deadline := time.Now().Add(time.Second)
	for {
		lifecycle.mu.Lock()
		closing := lifecycle.closing
		lifecycle.mu.Unlock()
		if closing {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("lifecycle close did not close dial admission")
		}
	}
	if ctx, lateFinish, ok := lifecycle.beginDial(context.Background()); ok || ctx != nil || lateFinish != nil {
		t.Fatal("late-start dial was admitted after lifecycle close began")
	}
	if lifecycle.track(&requestConn{}) {
		t.Fatal("late connection was tracked after lifecycle close began")
	}
	finish()
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("lifecycle close did not join active dial")
	}
	if _, lateFinish, ok := lifecycle.beginDial(context.Background()); ok || lateFinish != nil {
		t.Fatal("dial admitted after lifecycle retirement")
	}
}

func waitForSignalOrCancellation(ctx context.Context, signal <-chan struct{}) {
	select {
	case <-signal:
	case <-ctx.Done():
	}
}
