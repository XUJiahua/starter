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
	defer upstream.Close()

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
	defer release()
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
	defer server.Close()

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
