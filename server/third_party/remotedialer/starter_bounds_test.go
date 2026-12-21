package remotedialer

import (
	"bufio"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
)

type zeroStream struct{}

func (zeroStream) Read(p []byte) (int, error) { clear(p); return len(p), nil }
func waitUntil(t *testing.T, condition func() bool) {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for !condition() {
		if time.Now().After(deadline) {
			t.Fatal("owned condition did not settle")
		}
		time.Sleep(time.Millisecond)
	}
}
func TestStarterFixedRingWindowAndDeadline(t *testing.T) {
	ring := newReadBuffer(1, nil)
	for range ReceiveWindow / MaxDataPayload {
		if e := ring.Offer(bytes.NewReader(make([]byte, MaxDataPayload))); e != nil {
			t.Fatal(e)
		}
	}
	if e := ring.Offer(bytes.NewReader([]byte("overflow"))); !errors.Is(e, ErrBufferLimit) {
		t.Fatal("ring grew beyond fixed budget")
	}
	if len(ring.data) != ReceiveWindow || cap(ring.data) != ReceiveWindow {
		t.Fatal("ring allocation changed")
	}
	if _, e := ring.Read(make([]byte, MaxDataPayload)); e != nil {
		t.Fatal(e)
	}
	if e := ring.Offer(bytes.NewReader(make([]byte, MaxDataPayload))); e != nil {
		t.Fatal("wrapped ring failed")
	}
	ring.Close(io.ErrClosedPipe)
	if n, e := ring.Read(make([]byte, 1)); n != 0 || !errors.Is(e, io.ErrClosedPipe) {
		t.Fatal("canceled buffered data revived")
	}
	graceful := newReadBuffer(2, nil)
	graceful.Offer(strings.NewReader("last data"))
	graceful.Close(io.EOF)
	b, e := io.ReadAll(graceful)
	if e != nil || string(b) != "last data" {
		t.Fatal("graceful EOF truncated data")
	}
	blocked := newReadBuffer(3, nil)
	done := make(chan error, 1)
	go func() { _, e := blocked.Read(make([]byte, 1)); done <- e }()
	for range 50 {
		blocked.SetReadDeadline(time.Now().Add(time.Second))
	}
	blocked.SetReadDeadline(time.Now().Add(20 * time.Millisecond))
	select {
	case e := <-done:
		if !errors.Is(e, os.ErrDeadlineExceeded) {
			t.Fatal("read ignored deadline")
		}
	case <-time.After(time.Second):
		t.Fatal("deadline reader leaked")
	}
	window := newSendWindow()
	for range ReceiveWindow / MaxDataPayload {
		if e := window.reserve(context.Background(), MaxDataPayload); e != nil {
			t.Fatal(e)
		}
	}
	ctx, cancel := context.WithCancel(context.Background())
	pending := make(chan error, 1)
	go func() { pending <- window.reserve(ctx, 1) }()
	if e := window.acknowledge(ReceiveWindow / 2); e != nil {
		t.Fatal(e)
	}
	select {
	case e := <-pending:
		if e != nil {
			t.Fatal(e)
		}
	case <-time.After(time.Second):
		t.Fatal("ACK did not release writer")
	}
	if e := window.acknowledge(ReceiveWindow * 2); e != ErrCredit {
		t.Fatal("overgrant accepted")
	}
	if e := window.acknowledge(1); e != ErrCredit {
		t.Fatal("regressing credit accepted")
	}
	cancel()
	window.close()
}
func TestStarterBoundedDecoderRejectsHugeControl(t *testing.T) {
	for _, kind := range []messageType{AddClient, RemoveClient, Pause, Resume, SyncConnections, WindowAck, messageType(99)} {
		id := int64(2)
		if kind == SyncConnections {
			id = 0
		}
		m := &message{id: nextid(), connID: id, messageType: kind}
		reader := io.MultiReader(bytes.NewReader(m.header(0)), io.LimitReader(zeroStream{}, 64<<20))
		if _, e := newServerMessage(reader); e == nil {
			t.Fatal("huge/unsupported control accepted")
		}
	}
}
func testBroker(t *testing.T) (*Server, *httptest.Server, *websocket.Dialer) {
	t.Helper()
	broker := New(func(*http.Request) (string, bool, error) { return "bounded-test", true, nil }, func(w http.ResponseWriter, _ *http.Request, code int, _ error) { w.WriteHeader(code) })
	server := httptest.NewTLSServer(broker)
	t.Cleanup(server.Close)
	dialer := &websocket.Dialer{TLSClientConfig: server.Client().Transport.(*http.Transport).TLSClientConfig.Clone(), HandshakeTimeout: time.Second}
	return broker, server, dialer
}
func TestStarterActualWSSRejectsMalformedFramesAndVersions(t *testing.T) {
	for _, version := range []string{"", "0", "1", "3", "2,2"} {
		t.Run("version="+version, func(t *testing.T) {
			broker, server, dialer := testBroker(t)
			headers := http.Header{}
			if version != "" {
				headers.Set(ProtocolHeader, version)
			}
			c, response, e := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), headers)
			if c != nil {
				c.Close()
			}
			if response != nil {
				defer response.Body.Close()
			}
			if e == nil || response == nil || response.StatusCode != 426 || broker.HasSession("bounded-test") {
				t.Fatal("unsupported version upgraded")
			}
		})
	}
	for _, kind := range []messageType{Data, SyncConnections, AddClient, messageType(99)} {
		t.Run(fmt.Sprint("malicious-", kind), func(t *testing.T) {
			broker, server, dialer := testBroker(t)
			c, response, e := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), http.Header{ProtocolHeader: []string{ProtocolVersion}})
			if e != nil {
				t.Fatal("fixture WSS failed")
			}
			defer c.Close()
			response.Body.Close()
			if response.Header.Get(ProtocolHeader) != ProtocolVersion {
				t.Fatal("missing negotiated response")
			}
			waitUntil(t, func() bool { return broker.HasSession("bounded-test") })
			id := int64(2)
			if kind == SyncConnections {
				id = 0
			}
			m := &message{id: nextid(), connID: id, messageType: kind}
			c.SetWriteDeadline(time.Now().Add(time.Second))
			writer, e := c.NextWriter(websocket.BinaryMessage)
			if e != nil {
				t.Fatal(e)
			}
			_, _ = writer.Write(m.header(0))
			_, _ = io.CopyN(writer, zeroStream{}, 1<<20)
			_ = writer.Close()
			c.SetReadDeadline(time.Now().Add(time.Second))
			if _, _, e = c.NextReader(); e == nil {
				t.Fatal("malicious frame remained open")
			}
			waitUntil(t, func() bool { return !broker.HasSession("bounded-test") })
		})
	}
}
func idleSocketFixture(t *testing.T, read bool) (*wsWrapper, <-chan []byte) {
	t.Helper()
	release := make(chan struct{})
	serverDone := make(chan struct{})
	messages := make(chan []byte, 8)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(serverDone)
		c, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer c.Close()
		if tcp, ok := c.UnderlyingConn().(*net.TCPConn); ok {
			tcp.SetReadBuffer(1024)
		}
		if !read {
			<-release
			return
		}
		for {
			_, data, e := c.ReadMessage()
			if e != nil {
				return
			}
			select {
			case messages <- data:
			case <-release:
				return
			}
		}
	}))
	c, _, e := websocket.DefaultDialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if e != nil {
		server.Close()
		t.Fatal(e)
	}
	wrapper := newWSConn(c)
	if tcp, ok := c.UnderlyingConn().(*net.TCPConn); ok {
		tcp.SetWriteBuffer(1024)
	}
	t.Cleanup(func() {
		wrapper.Close()
		close(release)
		select {
		case <-serverDone:
		case <-time.After(time.Second):
			t.Error("socket fixture handler leaked")
		}
		server.Close()
	})
	return wrapper, messages
}
func TestStarterLegalFrameDeadlineOnActuallyBlockedSocket(t *testing.T) {
	wrapper, _ := idleSocketFixture(t, false)
	wire := newMessage(2, make([]byte, MaxDataPayload)).Bytes()
	if len(wire) > MaxFramePayload {
		t.Fatal("test frame exceeds legal size")
	}
	var last error
	var duration time.Duration
	for range 512 {
		start := time.Now()
		last = wrapper.WriteMessage(websocket.BinaryMessage, time.Now().Add(30*time.Millisecond), wire)
		duration = time.Since(start)
		if last != nil {
			break
		}
	}
	var timeout net.Error
	if last == nil || errors.Is(last, ErrFrameLimit) || !(errors.Is(last, context.DeadlineExceeded) || errors.Is(last, context.Canceled) || errors.As(last, &timeout) && timeout.Timeout()) || duration < 10*time.Millisecond {
		t.Fatal("legal socket write did not really block until timeout/cancel")
	}
	waitUntil(t, func() bool {
		if wrapper.TryLock() {
			wrapper.Unlock()
			return true
		}
		return false
	})
}
func TestStarterExpiredQueuedFrameNeverWritesLater(t *testing.T) {
	wrapper, messages := idleSocketFixture(t, true)
	wrapper.Lock()
	locked := true
	defer func() {
		if locked {
			wrapper.Unlock()
		}
	}()
	first := make(chan error, 1)
	go func() {
		first <- wrapper.WriteMessage(websocket.BinaryMessage, time.Now().Add(time.Second), newMessage(2, []byte("first")).Bytes())
	}()
	waitUntil(t, func() bool { wrapper.activeMu.Lock(); defer wrapper.activeMu.Unlock(); return wrapper.active != nil })
	start := time.Now()
	e := wrapper.WriteMessage(websocket.BinaryMessage, time.Now().Add(30*time.Millisecond), newMessage(2, []byte("expired")).Bytes())
	if !errors.Is(e, context.DeadlineExceeded) || time.Since(start) < 10*time.Millisecond {
		t.Fatal("queued deadline not exercised")
	}
	wrapper.Unlock()
	locked = false
	if e = <-first; e != nil {
		t.Fatal("first write failed")
	}
	if e = wrapper.WriteMessage(websocket.BinaryMessage, time.Now().Add(time.Second), newMessage(2, []byte("last")).Bytes()); e != nil {
		t.Fatal("writer did not recover")
	}
	for _, want := range []string{"first", "last"} {
		select {
		case data := <-messages:
			m, e := newServerMessage(bytes.NewReader(data))
			if e != nil {
				t.Fatal("invalid DATA in queue test")
			}
			payload, e := io.ReadAll(m.body)
			if e != nil || string(payload) != want {
				t.Fatal("expired queued frame was written")
			}
		case <-time.After(time.Second):
			t.Fatal("missing live frame")
		}
	}
	select {
	case <-messages:
		t.Fatal("extra queued frame written")
	case <-time.After(50 * time.Millisecond):
	}
}
func TestStarterControlQueueFullAbortsWithoutBlockingReader(t *testing.T) {
	wrapper, _ := idleSocketFixture(t, false)
	wrapper.Lock()
	locked := true
	defer func() {
		if locked {
			wrapper.Unlock()
		}
	}()
	start := time.Now()
	var err error
	for range MaxWriteQueue + 2 {
		err = wrapper.TryMessage(context.Background(), func() ([]byte, error) { return newErrorMessage(2, io.ErrClosedPipe).Bytes(), nil })
		if err != nil {
			break
		}
	}
	if err != ErrQueueLimit || time.Since(start) > time.Second {
		t.Fatal("full control queue blocked or grew")
	}
	wrapper.Unlock()
	locked = false
	select {
	case <-wrapper.done:
	case <-time.After(time.Second):
		t.Fatal("writer queue did not drain")
	}
}

type ownedTargetSocket struct {
	net.Conn
	closes atomic.Int32
	hook   *targetCloseBarrier
}

func (c *ownedTargetSocket) Close() error {
	c.closes.Add(1)
	e := c.Conn.Close()
	if c.hook != nil {
		c.hook.once.Do(func() { close(c.hook.entered) })
		<-c.hook.release
		c.hook.returned.Add(1)
	}
	return e
}
func (c *ownedTargetSocket) NetConn() net.Conn { return c.Conn }

type boundedHarness struct {
	serverSession *Session
	broker        *Server
	agent         *Session
	client        *http.Client
	transport     *http.Transport
	connections   chan *connection
	sockets       chan *ownedTargetSocket
	socketHook    atomic.Pointer[targetCloseBarrier]
	stop          context.CancelFunc
	agentDone     chan struct{}
	once          sync.Once
}

func startBoundedHarness(t *testing.T, target string) *boundedHarness {
	t.Helper()
	broker, server, dialer := testBroker(t)
	ws, response, e := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), http.Header{ProtocolHeader: []string{ProtocolVersion}})
	if e != nil {
		t.Fatal("WSS fixture handshake failed")
	}
	response.Body.Close()
	h := &boundedHarness{broker: broker, connections: make(chan *connection, 16), sockets: make(chan *ownedTargetSocket, 16), agentDone: make(chan struct{})}
	h.agent = NewClientSessionWithDialer(func(proto, addr string) bool { return proto == "tcp" && addr == target }, ws, func(ctx context.Context, network, addr string) (net.Conn, error) {
		if addr != target {
			return nil, ErrProtocol
		}
		c, e := (&net.Dialer{}).DialContext(ctx, network, addr)
		if e != nil {
			return nil, e
		}
		if e = BoundSocket(c); e != nil {
			c.Close()
			return nil, e
		}
		owned := &ownedTargetSocket{Conn: c, hook: h.socketHook.Load()}
		h.sockets <- owned
		return owned, nil
	})
	ctx, cancel := context.WithCancel(context.Background())
	h.stop = cancel
	go func() { defer close(h.agentDone); h.agent.Serve(ctx) }()
	waitUntil(t, func() bool { return broker.HasSession("bounded-test") })
	broker.sessions.Lock()
	h.serverSession = broker.sessions.clients["bounded-test"][0]
	broker.sessions.Unlock()
	h.transport = &http.Transport{DisableKeepAlives: true, DialContext: func(ctx context.Context, n, addr string) (net.Conn, error) {
		c, e := broker.Dialer("bounded-test")(ctx, n, addr)
		if e == nil {
			h.connections <- c.(*connection)
		}
		return c, e
	}}
	h.client = &http.Client{Transport: h.transport, Timeout: 90 * time.Second}
	t.Cleanup(func() {
		h.close()
		select {
		case <-h.agentDone:
		case <-time.After(time.Second):
			t.Error("owned agent worker did not join")
		}
		select {
		case <-h.agent.conn.(*wsWrapper).done:
		case <-time.After(time.Second):
			t.Error("owned writer did not join")
		}
	})
	return h
}
func (h *boundedHarness) close() {
	h.once.Do(func() { h.transport.CloseIdleConnections(); h.stop(); h.agent.conn.Abort(); h.agent.Close() })
}
func TestStarterSlowStreamOtherStreamAnd32MiBStreamingUpload(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	var releaseOnce sync.Once
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/fast" {
			io.WriteString(w, "fast")
			return
		}
		close(started)
		<-release
		hash := sha256.New()
		n, e := io.Copy(hash, r.Body)
		if e != nil {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(201)
		fmt.Fprintf(w, "%d %s", n, hex.EncodeToString(hash.Sum(nil)))
	}))
	t.Cleanup(upstream.Close)
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	h := startBoundedHarness(t, upstream.Listener.Addr().String())
	body := io.LimitReader(zeroStream{}, 32<<20)
	request, e := http.NewRequest("POST", upstream.URL+"/blocked", body)
	if e != nil {
		t.Fatal(e)
	}
	request.ContentLength = 32 << 20
	type outcome struct {
		status int
		body   string
		err    error
	}
	result := make(chan outcome, 1)
	go func() {
		res, e := h.client.Do(request)
		if e != nil {
			result <- outcome{err: e}
			return
		}
		b, e := io.ReadAll(res.Body)
		res.Body.Close()
		result <- outcome{res.StatusCode, string(b), e}
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("real target not reached")
	}
	uploadConn := <-h.connections
	waitUntil(t, func() bool { return h.agent.getConnection(uploadConn.connID) != nil })
	remote := h.agent.getConnection(uploadConn.connID)
	time.Sleep(100 * time.Millisecond)
	select {
	case <-result:
		t.Fatal("blocked target unexpectedly completed upload")
	default:
	}
	remote.buffer.cond.L.Lock()
	capacity := cap(remote.buffer.data)
	used := remote.buffer.used
	remote.buffer.cond.L.Unlock()
	if capacity != ReceiveWindow || used > ReceiveWindow {
		t.Fatal("receive memory not bounded")
	}
	start := time.Now()
	fast, e := h.client.Get(upstream.URL + "/fast")
	if e != nil {
		t.Fatal("second stream starved")
	}
	fastBody, e := io.ReadAll(fast.Body)
	fast.Body.Close()
	if e != nil || string(fastBody) != "fast" || time.Since(start) > time.Second {
		t.Fatal("slow stream blocked another stream")
	}
	releaseOnce.Do(func() { close(release) })
	var completed outcome
	select {
	case completed = <-result:
	case <-time.After(80 * time.Second):
		t.Fatal("large streaming upload stalled")
	}
	expected := sha256.New()
	io.Copy(expected, io.LimitReader(zeroStream{}, 32<<20))
	want := fmt.Sprintf("%d %s", 32<<20, hex.EncodeToString(expected.Sum(nil)))
	if completed.err != nil || completed.status != 201 || completed.body != want {
		t.Fatal("legal32MiB stream truncated or changed")
	}
	uploadConn.window.mu.Lock()
	events, peak := uploadConn.window.ackEvents, uploadConn.window.peak
	uploadConn.window.mu.Unlock()
	if events < 4 || peak > ReceiveWindow {
		t.Fatal("upload did not cross bounded acknowledgement windows")
	}
	select {
	case <-remote.pipeDone:
	case <-time.After(time.Second):
		t.Fatal("upload target workers did not exit")
	}
	t.Logf("streamedBytes=%d acknowledgements=%d peakWindowBytes=%d fixedRingBytes=%d", 32<<20, events, peak, capacity)
}
func TestStarterBlockedTargetCancellationAndRepeatedCloseKeepOtherStreamAlive(t *testing.T) {
	release := make(chan struct{})
	started := make(chan struct{})
	var releaseOnce sync.Once
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/blocked":
			close(started)
			<-release
			io.Copy(io.Discard, r.Body)
		case "/stream":
			w.Header().Set("Content-Type", "text/event-stream")
			ticker := time.NewTicker(10 * time.Millisecond)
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
			io.WriteString(w, "fast")
		}
	}))
	t.Cleanup(upstream.Close)
	t.Cleanup(func() { releaseOnce.Do(func() { close(release) }) })
	h := startBoundedHarness(t, upstream.Listener.Addr().String())
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	req, e := http.NewRequestWithContext(ctx, "POST", upstream.URL+"/blocked", io.LimitReader(zeroStream{}, 32<<20))
	if e != nil {
		t.Fatal(e)
	}
	req.ContentLength = 32 << 20
	result := make(chan error, 1)
	go func() {
		res, e := h.client.Do(req)
		if res != nil {
			res.Body.Close()
		}
		result <- e
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		t.Fatal("target not reached")
	}
	local := <-h.connections
	firstSocket := <-h.sockets
	waitUntil(t, func() bool { return h.agent.getConnection(local.connID) != nil })
	remote := h.agent.getConnection(local.connID)
	waitUntil(t, func() bool {
		local.window.mu.Lock()
		used := local.window.sent - local.window.acked
		local.window.mu.Unlock()
		w := h.agent.conn.(*wsWrapper)
		w.activeMu.Lock()
		idle := w.active == nil
		w.activeMu.Unlock()
		return used == ReceiveWindow && idle
	})
	stream, e := h.client.Get(upstream.URL + "/stream")
	if e != nil {
		t.Fatal("independent stream failed")
	}
	defer stream.Body.Close()
	_ = <-h.connections
	secondSocket := <-h.sockets
	reader := bufio.NewReader(stream.Body)
	if _, e = reader.ReadString('\n'); e != nil {
		t.Fatal("stream did not start")
	}
	waitUntil(t, func() bool {
		w := h.serverSession.conn.(*wsWrapper)
		w.activeMu.Lock()
		idle := w.active == nil
		w.activeMu.Unlock()
		return idle && len(w.queue) == 0
	})
	start := time.Now()
	cancel()
	var closes sync.WaitGroup
	for range 8 {
		closes.Add(1)
		go func() { defer closes.Done(); local.Close(); remote.Close(); runtime.Gosched() }()
	}
	closes.Wait()
	select {
	case e = <-result:
		if e == nil {
			t.Fatal("canceled upload succeeded")
		}
	case <-time.After(time.Second):
		t.Fatal("blocked upload did not cancel")
	}
	select {
	case <-remote.pipeDone:
	case <-time.After(time.Second):
		t.Fatal("target callback/pipe workers leaked")
	}
	if firstSocket.closes.Load() == 0 || secondSocket.closes.Load() != 0 {
		t.Fatal("cancellation closed wrong target socket")
	}
	for range 4 {
		if _, e = reader.ReadString('\n'); e != nil {
			t.Fatal("cancellation killed unrelated stream")
		}
	}
	if time.Since(start) > time.Second {
		t.Fatal("stream cancellation not bounded")
	}
	releaseOnce.Do(func() { close(release) })
}

func TestStarterIncompleteActualFrameWatchdog(t *testing.T) {
	broker, server, dialer := testBroker(t)
	c, response, e := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), http.Header{ProtocolHeader: []string{ProtocolVersion}})
	if e != nil {
		t.Fatal(e)
	}
	defer c.Close()
	response.Body.Close()
	waitUntil(t, func() bool { return broker.HasSession("bounded-test") })
	writer, e := c.NextWriter(websocket.BinaryMessage)
	if e != nil {
		t.Fatal(e)
	}
	start := time.Now()
	_, e = writer.Write(append(newMessage(2, nil).header(0), make([]byte, 8192)...))
	if e != nil {
		t.Fatal("could not begin incomplete legal-size frame")
	}
	c.SetReadDeadline(time.Now().Add(FrameTimeout + time.Second))
	if _, _, e = c.NextReader(); e == nil {
		t.Fatal("incomplete frame stayed open")
	}
	elapsed := time.Since(start)
	if elapsed < FrameTimeout-500*time.Millisecond || elapsed > FrameTimeout+time.Second {
		t.Fatal("frame watchdog deadline was not exercised")
	}
	waitUntil(t, func() bool { return !broker.HasSession("bounded-test") })
}
func TestStarterEightStreamsRefuseBeforeAllocationAndClose(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "target") }))
	t.Cleanup(target.Close)
	h := startBoundedHarness(t, target.Listener.Addr().String())
	connections := []*connection{}
	for range MaxSessionStreams {
		conn, e := h.broker.Dialer("bounded-test")(context.Background(), "tcp", target.Listener.Addr().String())
		if e != nil {
			t.Fatal("within-budget stream refused")
		}
		connections = append(connections, conn.(*connection))
	}
	for range 100 {
		if conn, e := h.broker.Dialer("bounded-test")(context.Background(), "tcp", target.Listener.Addr().String()); !errors.Is(e, ErrStreamLimit) {
			if conn != nil {
				conn.Close()
			}
			t.Fatal("stream limit not enforced")
		}
	}
	waitUntil(t, func() bool { h.agent.RLock(); defer h.agent.RUnlock(); return len(h.agent.conns) == MaxSessionStreams })
	remote := []*connection{}
	for _, conn := range connections {
		r := h.agent.getConnection(conn.connID)
		if r == nil {
			t.Fatal("missing admitted peer stream")
		}
		remote = append(remote, r)
	}
	for _, conn := range connections {
		conn.Close()
		conn.Close()
	}
	for _, conn := range remote {
		select {
		case <-conn.pipeDone:
		case <-time.After(time.Second):
			t.Fatal("admitted target callback/pipe leaked")
		}
	}
	waitUntil(t, func() bool { h.agent.RLock(); defer h.agent.RUnlock(); return len(h.agent.conns) == 0 })
}

func TestStarterCancelClaimedFrameKeepsSiblingStreamAndCreditIndependent(t *testing.T) {
	wrapper, messages := idleSocketFixture(t, true)
	wrapper.Lock()
	locked := true
	defer func() {
		if locked {
			wrapper.Unlock()
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	result := make(chan error, 1)
	go func() {
		result <- wrapper.WriteMessageContext(ctx, websocket.BinaryMessage, time.Time{}, newMessage(2, []byte("canceled before socket write")).Bytes())
	}()
	var claimed *writeJob
	waitUntil(t, func() bool {
		wrapper.activeMu.Lock()
		defer wrapper.activeMu.Unlock()
		claimed = wrapper.active
		return claimed != nil
	})
	cancel()
	select {
	case e := <-result:
		if !errors.Is(e, context.Canceled) {
			t.Fatal("stream cancel not returned")
		}
	case <-time.After(time.Second):
		t.Fatal("claimed cancel did not release caller")
	}
	select {
	case <-claimed.callbackDone:
	case <-time.After(time.Second):
		t.Fatal("claimed cancellation callback leaked")
	}
	sharedClosed := false
	select {
	case <-wrapper.closed:
		sharedClosed = true
	default:
	}
	wrapper.Unlock()
	locked = false
	if sharedClosed {
		t.Fatal("cancel before socket write aborted sibling stream")
	}
	if e := wrapper.WriteMessage(websocket.BinaryMessage, time.Now().Add(time.Second), newMessage(4, []byte("sibling progress")).Bytes()); e != nil {
		t.Fatal("sibling stream could not progress")
	}
	select {
	case wire := <-messages:
		m, e := newServerMessage(bytes.NewReader(wire))
		if e != nil || m.connID != 4 {
			t.Fatal("canceled frame wrote late")
		}
		payload, e := io.ReadAll(m.body)
		if e != nil || string(payload) != "sibling progress" {
			t.Fatal("sibling payload changed")
		}
	case <-time.After(time.Second):
		t.Fatal("sibling stream starved")
	}
	canceledWindow := newSendWindow()
	if e := canceledWindow.reserve(context.Background(), MaxDataPayload); e != nil {
		t.Fatal(e)
	}
	canceledWindow.close()
	beforeSent, beforeAcked := canceledWindow.sent, canceledWindow.acked
	if e := canceledWindow.acknowledge(beforeSent); e != nil || canceledWindow.sent != beforeSent || canceledWindow.acked != beforeAcked {
		t.Fatal("late ACK changed a terminal stream counter")
	}
	if e := canceledWindow.reserve(context.Background(), 1); !errors.Is(e, ErrClosed) {
		t.Fatal("closed stream credit revived")
	}
	sibling := newSendWindow()
	if e := sibling.reserve(context.Background(), MaxDataPayload); e != nil {
		t.Fatal("closed stream retained sibling credit")
	}
	if sibling.sent != MaxDataPayload || sibling.acked != 0 || !canceledWindow.closed {
		t.Fatal("stream credit counters crossed identities")
	}
	select {
	case <-messages:
		t.Fatal("canceled job sent after sibling")
	case <-time.After(20 * time.Millisecond):
	}
}

type emittedPrefixBarrier struct {
	entered, release chan struct{}
	once             sync.Once
}
type prefixBarrierSocket struct {
	net.Conn
	barrier atomic.Pointer[emittedPrefixBarrier]
}

func (c *prefixBarrierSocket) NetConn() net.Conn { return c.Conn }
func (c *prefixBarrierSocket) Write(data []byte) (int, error) {
	barrier := c.barrier.Load()
	if barrier == nil {
		return c.Conn.Write(data)
	}
	n := len(data)
	if n > 8 {
		n = 8
	}
	sent, e := c.Conn.Write(data[:n])
	if e != nil {
		return sent, e
	}
	barrier.once.Do(func() { close(barrier.entered) })
	<-barrier.release
	rest, e := c.Conn.Write(data[sent:])
	return sent + rest, e
}
func TestStarterCancelAlreadyEmittedFrameFinishesBeforeSibling(t *testing.T) {
	type received struct {
		id   int64
		hash [32]byte
	}
	messages := make(chan received, 4)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer ws.Close()
		for {
			_, wire, e := ws.ReadMessage()
			if e != nil {
				return
			}
			m, e := newServerMessage(bytes.NewReader(wire))
			if e != nil {
				return
			}
			body, e := io.ReadAll(m.body)
			if e != nil {
				return
			}
			messages <- received{m.connID, sha256.Sum256(body)}
		}
	}))
	defer server.Close()
	var socket *prefixBarrierSocket
	dialer := websocket.Dialer{NetDialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		c, e := (&net.Dialer{}).DialContext(ctx, network, address)
		if e != nil {
			return nil, e
		}
		socket = &prefixBarrierSocket{Conn: c}
		return socket, nil
	}}
	ws, _, e := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if e != nil {
		t.Fatal(e)
	}
	wrapper := newWSConn(ws)
	barrier := &emittedPrefixBarrier{entered: make(chan struct{}), release: make(chan struct{})}
	socket.barrier.Store(barrier)
	var release sync.Once
	defer func() { release.Do(func() { close(barrier.release) }); wrapper.Close() }()
	original := bytes.Repeat([]byte("x"), MaxDataPayload)
	wire := newMessage(2, original).Bytes()
	want := sha256.Sum256(original)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	returned := make(chan error, 1)
	go func() { returned <- wrapper.WriteMessageContext(ctx, websocket.BinaryMessage, time.Time{}, wire) }()
	select {
	case <-barrier.entered:
	case <-time.After(time.Second):
		t.Fatal("actual TCP frame prefix was not emitted")
	}
	wrapper.activeMu.Lock()
	active := wrapper.active
	wrapper.activeMu.Unlock()
	if active == nil {
		t.Fatal("active socket job not observable")
	}
	cancel()
	select {
	case <-active.callbackDone:
	case <-time.After(time.Second):
		t.Fatal("active stream cancellation callback did not complete")
	}
	select {
	case e = <-returned:
		t.Fatalf("canceled caller returned before completed socket frame result: %v", e)
	default:
	}
	select {
	case <-wrapper.closed:
		t.Fatal("stream cancellation interrupted a partial WS frame")
	default:
	}
	release.Do(func() { close(barrier.release) })
	select {
	case e = <-returned:
		if e != nil {
			t.Fatalf("completed socket frame did not report its real success: %v", e)
		}
	case <-time.After(time.Second):
		t.Fatal("completed socket frame did not return caller result")
	}
	if e = wrapper.WriteMessage(websocket.BinaryMessage, time.Now().Add(time.Second), newMessage(4, []byte("sibling")).Bytes()); e != nil {
		t.Fatal("sibling could not follow completed frame")
	}
	for _, expected := range []received{{2, want}, {4, sha256.Sum256([]byte("sibling"))}} {
		select {
		case got := <-messages:
			if got != expected {
				t.Fatal("frame integrity/order changed on cancellation")
			}
		case <-time.After(time.Second):
			t.Fatal("canceled active frame or sibling was lost")
		}
	}
}

func TestStarterCancelQueuedFrameNeverWritesLater(t *testing.T) {
	wrapper, messages := idleSocketFixture(t, true)
	wrapper.Lock()
	locked := true
	defer func() {
		if locked {
			wrapper.Unlock()
		}
	}()
	first := make(chan error, 1)
	go func() {
		first <- wrapper.WriteMessage(websocket.BinaryMessage, time.Now().Add(time.Second), newMessage(2, []byte("first")).Bytes())
	}()
	waitUntil(t, func() bool { wrapper.activeMu.Lock(); defer wrapper.activeMu.Unlock(); return wrapper.active != nil })
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	queuedResult := make(chan error, 1)
	go func() {
		queuedResult <- wrapper.WriteMessageContext(ctx, websocket.BinaryMessage, time.Time{}, newMessage(2, []byte("queued canceled")).Bytes())
	}()
	waitUntil(t, func() bool { return len(wrapper.queue) == 1 })
	cancel()
	select {
	case e := <-queuedResult:
		if !errors.Is(e, context.Canceled) {
			t.Fatal("queued cancellation did not return context cancellation")
		}
	case <-time.After(time.Second):
		t.Fatal("queued cancellation blocked caller")
	}
	wrapper.Unlock()
	locked = false
	if e := <-first; e != nil {
		t.Fatal("first write failed after queued cancellation")
	}
	if e := wrapper.WriteMessage(websocket.BinaryMessage, time.Now().Add(time.Second), newMessage(4, []byte("last")).Bytes()); e != nil {
		t.Fatal("writer did not recover after queued cancellation")
	}
	for _, want := range []string{"first", "last"} {
		select {
		case data := <-messages:
			m, e := newServerMessage(bytes.NewReader(data))
			if e != nil {
				t.Fatal("invalid DATA after queued cancellation")
			}
			payload, e := io.ReadAll(m.body)
			if e != nil || string(payload) != want {
				t.Fatal("queued canceled frame wrote or sibling changed")
			}
		case <-time.After(time.Second):
			t.Fatal("missing live frame after queued cancellation")
		}
	}
	select {
	case <-messages:
		t.Fatal("queued canceled frame wrote late")
	case <-time.After(50 * time.Millisecond):
	}
}

type failingPrefixSocket struct {
	net.Conn
	barrier *emittedPrefixBarrier
	failure error
	once    sync.Once
}

func (c *failingPrefixSocket) NetConn() net.Conn { return c.Conn }

func (c *failingPrefixSocket) Write(data []byte) (int, error) {
	if c.barrier == nil {
		return c.Conn.Write(data)
	}
	first := false
	c.once.Do(func() { first = true })
	if !first {
		return c.Conn.Write(data)
	}
	n := len(data)
	if n > 8 {
		n = 8
	}
	sent, e := c.Conn.Write(data[:n])
	if e != nil {
		return sent, e
	}
	close(c.barrier.entered)
	<-c.barrier.release
	return sent, c.failure
}

func TestStarterCancelledSocketWriteFailureReturnsPhysicalFailure(t *testing.T) {
	physicalFailure := errors.New("physical socket write sentinel")
	serverDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer close(serverDone)
		ws, e := (&websocket.Upgrader{}).Upgrade(w, r, nil)
		if e != nil {
			return
		}
		defer ws.Close()
		for {
			if _, _, e := ws.NextReader(); e != nil {
				return
			}
		}
	}))
	defer server.Close()
	var socket *failingPrefixSocket
	dialer := websocket.Dialer{NetDialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
		c, e := (&net.Dialer{}).DialContext(ctx, network, address)
		if e != nil {
			return nil, e
		}
		socket = &failingPrefixSocket{Conn: c, failure: physicalFailure}
		return socket, nil
	}}
	ws, _, e := dialer.Dial("ws"+strings.TrimPrefix(server.URL, "http"), nil)
	if e != nil {
		t.Fatal(e)
	}
	wrapper := newWSConn(ws)
	barrier := &emittedPrefixBarrier{entered: make(chan struct{}), release: make(chan struct{})}
	socket.barrier = barrier
	var release sync.Once
	defer func() {
		release.Do(func() { close(barrier.release) })
		wrapper.Close()
		select {
		case <-serverDone:
		case <-time.After(time.Second):
			t.Error("failing socket fixture handler leaked")
		}
	}()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	wire := newMessage(2, bytes.Repeat([]byte("x"), MaxDataPayload)).Bytes()
	returned := make(chan error, 1)
	go func() { returned <- wrapper.WriteMessageContext(ctx, websocket.BinaryMessage, time.Time{}, wire) }()
	select {
	case <-barrier.entered:
	case <-time.After(time.Second):
		t.Fatal("failing socket write prefix was not reached")
	}
	wrapper.activeMu.Lock()
	active := wrapper.active
	wrapper.activeMu.Unlock()
	if active == nil {
		t.Fatal("active failing socket job not observable")
	}
	cancel()
	select {
	case <-active.callbackDone:
	case <-time.After(time.Second):
		t.Fatal("failing socket cancellation callback did not complete")
	}
	release.Do(func() { close(barrier.release) })
	select {
	case got := <-returned:
		if got == nil || errors.Is(got, context.Canceled) || !errors.Is(got, physicalFailure) {
			t.Fatal("canceled socket write failure did not preserve physical failure")
		}
	case <-time.After(time.Second):
		t.Fatal("canceled socket failure did not return caller result")
	}
	waitUntil(t, func() bool {
		select {
		case <-wrapper.closed:
			return true
		default:
			return false
		}
	})
	select {
	case <-wrapper.done:
	case <-time.After(time.Second):
		t.Fatal("failing socket writer did not exit bounded")
	}
}

func TestStarterSessionCloseDuringSocketWriteIsBounded(t *testing.T) {
	wrapper, _ := idleSocketFixture(t, false)
	wire := newMessage(2, bytes.Repeat([]byte("y"), 4<<20)).Bytes()
	returned := make(chan error, 1)
	go func() {
		returned <- wrapper.WriteMessageContext(context.Background(), websocket.BinaryMessage, time.Time{}, wire)
	}()
	waitUntil(t, func() bool {
		wrapper.activeMu.Lock()
		active := wrapper.active
		wrapper.activeMu.Unlock()
		if active == nil {
			return false
		}
		active.mu.Lock()
		defer active.mu.Unlock()
		return active.state == jobSocketWriting
	})
	closed := make(chan struct{})
	go func() {
		wrapper.Close()
		close(closed)
	}()
	select {
	case e := <-returned:
		if e == nil {
			t.Fatal("session close reported a completed socket write success")
		}
	case <-time.After(2 * time.Second):
		t.Fatal("session close left socket writer blocked")
	}
	select {
	case <-closed:
	case <-time.After(2 * time.Second):
		t.Fatal("session close did not join writer bounded")
	}
	select {
	case <-wrapper.done:
	default:
		t.Fatal("session close returned before writer done channel")
	}
}

type targetCloseBarrier struct {
	entered, release chan struct{}
	once             sync.Once
	returned         atomic.Int32
}

func TestStarterSessionCloseJoinsActualTargetCallbacksAndPipes(t *testing.T) {
	target, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer target.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, e := target.Accept()
		if e == nil {
			accepted <- c
		}
	}()
	h := startBoundedHarness(t, target.Addr().String())
	barrier := &targetCloseBarrier{entered: make(chan struct{}), release: make(chan struct{})}
	h.socketHook.Store(barrier)
	var release sync.Once
	defer release.Do(func() { close(barrier.release) })
	local, e := h.broker.Dialer("bounded-test")(context.Background(), "tcp", target.Addr().String())
	if e != nil {
		t.Fatal("owned target dial failed")
	}
	defer local.Close()
	select {
	case peer := <-accepted:
		defer peer.Close()
	case <-time.After(time.Second):
		t.Fatal("real target not accepted")
	}
	socket := <-h.sockets
	id := local.(*connection).connID
	waitUntil(t, func() bool { return h.agent.getConnection(id) != nil })
	remote := h.agent.getConnection(id)
	uploadDone := make(chan struct{})
	go func() { defer close(uploadDone); io.Copy(local, io.LimitReader(zeroStream{}, 32<<20)) }()
	closed := make(chan struct{})
	go func() { h.agent.Close(); close(closed) }()
	select {
	case <-barrier.entered:
	case <-time.After(time.Second):
		t.Fatal("actual target close callback not reached")
	}
	premature := false
	select {
	case <-closed:
		premature = true
	case <-time.After(20 * time.Millisecond):
	}
	release.Do(func() { close(barrier.release) })
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Session.Close self-joined or failed to join workers")
	}
	if premature {
		t.Fatal("Session.Close returned before owned target callbacks/pipes")
	}
	select {
	case <-remote.pipeDone:
	default:
		t.Fatal("Session.Close did not join pipe cleanup")
	}
	if socket.closes.Load() != barrier.returned.Load() {
		t.Fatal("Session.Close left target close callbacks running")
	}
	select {
	case <-uploadDone:
	case <-time.After(time.Second):
		t.Fatal("Session.Close left upload worker")
	}
}

func TestStarterPendingDialCancellationJoinsSession(t *testing.T) {
	broker, server, dialer := testBroker(t)
	ws, response, e := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), http.Header{ProtocolHeader: []string{ProtocolVersion}})
	if e != nil {
		t.Fatal(e)
	}
	response.Body.Close()
	entered, returned := make(chan struct{}), make(chan struct{})
	agent := NewClientSessionWithDialer(func(string, string) bool { return true }, ws, func(ctx context.Context, network, address string) (net.Conn, error) {
		close(entered)
		<-ctx.Done()
		close(returned)
		return nil, ctx.Err()
	})
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	served := make(chan struct{})
	go func() { defer close(served); agent.Serve(root) }()
	defer agent.Close()
	waitUntil(t, func() bool { return broker.HasSession("bounded-test") })
	local, e := broker.Dialer("bounded-test")(context.Background(), "tcp", "127.0.0.1:1234")
	if e != nil {
		t.Fatal(e)
	}
	defer local.Close()
	select {
	case <-entered:
	case <-time.After(time.Second):
		t.Fatal("pending dial was not reached")
	}
	closed := make(chan struct{})
	go func() { agent.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(time.Second):
		t.Fatal("Session.Close did not cancel/join pending dial")
	}
	select {
	case <-returned:
	default:
		t.Fatal("dial callback still running after Close")
	}
	select {
	case <-served:
	case <-time.After(time.Second):
		t.Fatal("Serve/Close self-joined")
	}
}
func TestStarterActualTargetEOFAndConcurrentClosesJoin(t *testing.T) {
	target, e := net.Listen("tcp", "127.0.0.1:0")
	if e != nil {
		t.Fatal(e)
	}
	defer target.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, e := target.Accept()
		if e == nil {
			accepted <- c
		}
	}()
	h := startBoundedHarness(t, target.Addr().String())
	local, e := h.broker.Dialer("bounded-test")(context.Background(), "tcp", target.Addr().String())
	if e != nil {
		t.Fatal(e)
	}
	defer local.Close()
	var peer net.Conn
	select {
	case peer = <-accepted:
	case <-time.After(time.Second):
		t.Fatal("target not reached")
	}
	defer peer.Close()
	id := local.(*connection).connID
	waitUntil(t, func() bool { return h.agent.getConnection(id) != nil })
	remote := h.agent.getConnection(id)
	socket := <-h.sockets
	var closes sync.WaitGroup
	start := make(chan struct{})
	for range 8 {
		closes.Add(1)
		go func() { defer closes.Done(); <-start; h.agent.Close(); local.Close() }()
	}
	closes.Add(1)
	go func() { defer closes.Done(); <-start; peer.Close() }()
	close(start)
	joined := make(chan struct{})
	go func() { closes.Wait(); close(joined) }()
	select {
	case <-joined:
	case <-time.After(2 * time.Second):
		t.Fatal("EOF/concurrent Close deadlocked")
	}
	select {
	case <-remote.pipeDone:
	default:
		t.Fatal("EOF/concurrent Close did not join admitted pipes")
	}
	if socket.closes.Load() == 0 {
		t.Fatal("owned target was not closed")
	}
}

// This wrapper delays a legal caller before enqueue, without changing its
// CONNECT bytes. The peer observes real WSS frames rather than invented IDs.
type connectSubmissionBarrier struct {
	wsConn
	armed            atomic.Bool
	entered, release chan struct{}
}

func (w *connectSubmissionBarrier) WriteMessageContext(ctx context.Context, kind int, deadline time.Time, data []byte) error {
	m, e := newServerMessage(bytes.NewReader(data))
	if e == nil && m.messageType == Connect && w.armed.CompareAndSwap(true, false) {
		close(w.entered)
		select {
		case <-w.release:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	return w.wsConn.WriteMessageContext(ctx, kind, deadline, data)
}

type connectWireObservation struct {
	wsConn
	ids chan int64
}

func (w *connectWireObservation) NextReader() (int, io.Reader, error) {
	kind, r, e := w.wsConn.NextReader()
	if e != nil {
		return kind, r, e
	}
	data, e := io.ReadAll(io.LimitReader(r, MaxFramePayload+1))
	if e != nil {
		return kind, nil, e
	}
	if len(data) > MaxFramePayload {
		return kind, nil, ErrFrameLimit
	}
	m, e := newServerMessage(bytes.NewReader(data))
	if e == nil && m.messageType == Connect {
		select {
		case w.ids <- m.connID:
		default:
			return kind, nil, ErrQueueLimit
		}
	}
	return kind, bytes.NewReader(data), nil
}
func TestStarterConcurrentDialPreservesActualConnectWireOrder(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Length", "5")
		io.WriteString(w, "probe")
	}))
	defer target.Close()
	address := strings.TrimPrefix(target.URL, "http://")
	barrier := &connectSubmissionBarrier{entered: make(chan struct{}), release: make(chan struct{})}
	serverReady := make(chan *Session, 1)
	serverDone := make(chan error, 1)
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ws, e := (&websocket.Upgrader{}).Upgrade(w, r, http.Header{ProtocolHeader: []string{ProtocolVersion}})
		if e != nil {
			serverDone <- e
			return
		}
		barrier.wsConn = newWSConn(ws)
		s := newSession(1, "connect-order-test", barrier)
		serverReady <- s
		_, e = s.Serve(r.Context())
		serverDone <- e
	}))
	defer server.Close()
	dialer := &websocket.Dialer{TLSClientConfig: server.Client().Transport.(*http.Transport).TLSClientConfig.Clone(), HandshakeTimeout: time.Second}
	ws, response, e := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), http.Header{ProtocolHeader: []string{ProtocolVersion}})
	if e != nil {
		t.Fatal("real WSS setup unavailable")
	}
	response.Body.Close()
	agent := NewClientSessionWithDialer(func(network, peer string) bool { return network == "tcp" && peer == address }, ws, (&net.Dialer{}).DialContext)
	observed := &connectWireObservation{wsConn: agent.conn, ids: make(chan int64, MaxSessionStreams)}
	agent.conn = observed
	root, cancel := context.WithCancel(context.Background())
	defer cancel()
	agentDone := make(chan error, 1)
	go func() { _, e := agent.Serve(root); agentDone <- e }()
	var sender *Session
	select {
	case sender = <-serverReady:
	case <-time.After(time.Second):
		t.Fatal("owned server session unavailable")
	}
	var release sync.Once
	agentJoined := false
	defer func() {
		release.Do(func() { close(barrier.release) })
		cancel()
		agent.Close()
		sender.Close()
		pending := []chan error{serverDone}
		if !agentJoined {
			pending = append(pending, agentDone)
		}
		for _, done := range pending {
			select {
			case <-done:
			case <-time.After(time.Second):
				t.Error("owned WSS worker did not join")
			}
		}
	}()
	ctx, stop := context.WithTimeout(root, 3*time.Second)
	defer stop()
	exchange := func(c net.Conn) {
		t.Helper()
		c.SetDeadline(time.Now().Add(time.Second))
		if _, e := io.WriteString(c, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); e != nil {
			t.Fatal("owned stream write failed")
		}
		r, e := http.ReadResponse(bufio.NewReader(c), nil)
		if e != nil {
			t.Fatal("owned stream response failed")
		}
		b, e := io.ReadAll(r.Body)
		r.Body.Close()
		if e != nil || r.StatusCode != 200 || string(b) != "probe" {
			t.Fatal("owned stream semantics lost")
		}
	}
	sibling, e := sender.Dial(ctx, "tcp", address)
	if e != nil {
		t.Fatal("sibling admission failed")
	}
	defer sibling.Close()
	exchange(sibling)
	ids := []int64{<-observed.ids}
	barrier.armed.Store(true)
	type result struct {
		conn net.Conn
		err  error
	}
	first, second := make(chan result, 1), make(chan result, 1)
	go func() { c, e := sender.Dial(ctx, "tcp", address); first <- result{c, e} }()
	select {
	case <-barrier.entered:
	case <-ctx.Done():
		t.Fatal("first legal caller did not reach submission barrier")
	}
	go func() { c, e := sender.Dial(ctx, "tcp", address); second <- result{c, e} }()
	// Old sender reaches the peer with the higher ID while the first is paused.
	// Correct serialization keeps this bounded observation empty until release.
	select {
	case id := <-observed.ids:
		ids = append(ids, id)
	case <-time.After(100 * time.Millisecond):
	}
	release.Do(func() { close(barrier.release) })
	for _, done := range []chan result{first, second} {
		select {
		case r := <-done:
			if r.conn != nil {
				defer r.conn.Close()
			}
			if r.err != nil {
				t.Error("concurrent legal Dial failed")
			}
		case <-ctx.Done():
			t.Fatal("concurrent caller did not join")
		}
	}
	for len(ids) < 3 {
		select {
		case id := <-observed.ids:
			ids = append(ids, id)
		case <-ctx.Done():
			t.Fatal("actual CONNECT frames missing")
		}
	}
	if !(ids[0] < ids[1] && ids[1] < ids[2]) {
		select {
		case err := <-agentDone:
			agentJoined = true
			t.Logf("finite_connect_order peerProtocol=%t rootContextActive=%t", errors.Is(err, ErrProtocol), root.Err() == nil)
		case <-ctx.Done():
			t.Fatal("reversed CONNECT observed without peer termination receipt")
		}
		t.Fatalf("legal concurrent CONNECT wire order reversed: %v", ids)
	}
	exchange(sibling)
	// Both admitted target paths, not only the old sibling, must remain useful.
	for _, id := range ids[1:] {
		c := sender.getConnection(id)
		if c == nil {
			t.Fatal("new stream disappeared")
		}
		exchange(c)
	}
}

type gateWaitContext struct {
	context.Context
	observed chan struct{}
	once     sync.Once
}

func (c *gateWaitContext) Done() <-chan struct{} {
	c.once.Do(func() { close(c.observed) })
	return c.Context.Done()
}
func TestStarterConnectGateCancellationDoesNotAllocateOrSend(t *testing.T) {
	for _, rootCancel := range []bool{false, true} {
		t.Run(fmt.Sprint("root-", rootCancel), func(t *testing.T) {
			s := newSession(1, "gate-wait-only", nil)
			defer s.cancel() // No writer, target, receiver or connection was admitted.
			s.connectGate <- struct{}{}
			defer func() { <-s.connectGate }()
			base, cancel := context.WithCancel(context.Background())
			defer cancel()
			ctx := &gateWaitContext{Context: base, observed: make(chan struct{})}
			done := make(chan error, 1)
			go func() { _, e := s.Dial(ctx, "tcp", "never-dial.invalid:1"); done <- e }()
			select {
			case <-ctx.observed:
			case <-time.After(time.Second):
				t.Fatal("caller did not enter actual gate select")
			}
			if rootCancel {
				s.cancel()
			} else {
				cancel()
			}
			select {
			case e := <-done:
				if rootCancel && !errors.Is(e, ErrClosed) || !rootCancel && !errors.Is(e, context.Canceled) {
					t.Fatal("waiting cancellation lost")
				}
			case <-time.After(time.Second):
				t.Fatal("gate waiter did not join")
			}
			if atomic.LoadInt64(&s.nextConnID) != 1 || len(s.conns) != 0 || len(s.connectGate) != 1 {
				t.Fatal("canceled waiter allocated ID or stream or released another caller gate")
			}
		})
	}
}
func TestStarterActualWSSStillRejectsDuplicateAndClosedConnectReplay(t *testing.T) {
	for _, mode := range []string{"active-duplicate", "closed-replay", "regressing"} {
		t.Run(mode, func(t *testing.T) {
			target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "ok") }))
			defer target.Close()
			address := strings.TrimPrefix(target.URL, "http://")
			h := startBoundedHarness(t, address)
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			c, e := h.serverSession.Dial(ctx, "tcp", address)
			if e != nil {
				t.Fatal("valid initial Dial failed")
			}
			defer c.Close()
			if _, e = io.WriteString(c, "GET / HTTP/1.1\r\nHost: test\r\n\r\n"); e != nil {
				t.Fatal("valid request failed")
			}
			r, e := http.ReadResponse(bufio.NewReader(c), nil)
			if e != nil {
				t.Fatal("valid response failed")
			}
			body, e := io.ReadAll(r.Body)
			r.Body.Close()
			if e != nil || string(body) != "ok" {
				t.Fatal("valid target failed")
			}
			id := c.(*connection).connID
			if mode == "closed-replay" {
				c.Close()
				waitUntil(t, func() bool { return h.agent.getConnection(id) == nil })
			}
			if mode == "regressing" {
				id--
			}
			// This is a malicious-peer negative, separate from the legal callers
			// in the real submission-order regression above.
			if e = h.serverSession.conn.WriteMessage(websocket.BinaryMessage, time.Now().Add(time.Second), newConnect(id, "tcp", address).Bytes()); e != nil {
				t.Fatal("malicious probe did not reach wire")
			}
			waitUntil(t, func() bool { return h.agent.ctx.Err() != nil && !h.broker.HasSession("bounded-test") })
		})
	}
}

func TestStarterPeerCloseTextNeverEntersOrdinaryLog(t *testing.T) {
	// Deliberately invalid, synthetic canary; no device token or app data. Never
	// print the logger buffer, canary, close text or raw error, including on red.
	canary := "SYNTHETIC private close text (not a credential)"
	var capture starterPrivateLogCapture
	previousOutput, previousLevel := logrus.StandardLogger().Out, logrus.GetLevel()
	logrus.SetOutput(&capture)
	logrus.SetLevel(logrus.InfoLevel)
	t.Cleanup(func() { logrus.SetOutput(previousOutput); logrus.SetLevel(previousLevel) })
	broker, server, dialer := testBroker(t)
	c, response, e := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), http.Header{ProtocolHeader: []string{ProtocolVersion}})
	if e != nil {
		t.Fatal("accepted real WSS privacy fixture unavailable")
	}
	response.Body.Close()
	defer c.Close()
	waitUntil(t, func() bool { return broker.HasSession("bounded-test") })
	if e = c.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(websocket.CloseNormalClosure, canary), time.Now().Add(time.Second)); e != nil {
		t.Fatal("controlled close frame did not reach wire")
	}
	waitUntil(t, func() bool { return !broker.HasSession("bounded-test") })
	leaked := capture.contains(canary)
	t.Logf("finite_peer_close_text_in_ordinary_log=%t", leaked)
	if leaked {
		t.Fatal("peer-controlled text reached ordinary transport log")
	}
}
func TestStarterLegacyEnvironmentCannotEnablePayloadDump(t *testing.T) {
	const marker = "STARTER_PAYLOAD_ENV_CHILD"
	if os.Getenv(marker) == "1" {
		fmt.Printf("finite_legacy_environment_payload_flag=%t\n", PrintTunnelData)
		if PrintTunnelData {
			t.Fatal("legacy environment enabled payload flag")
		}
		return
	}
	childCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	child := exec.CommandContext(childCtx, os.Args[0], "-test.run=^TestStarterLegacyEnvironmentCannotEnablePayloadDump$")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, marker+"=") && !strings.HasPrefix(item, "CATTLE_TUNNEL_DATA_DEBUG=") {
			child.Env = append(child.Env, item)
		}
	}
	child.Env = append(child.Env, marker+"=1", "CATTLE_TUNNEL_DATA_DEBUG=true")
	out, e := child.CombinedOutput()
	if e != nil {
		if childCtx.Err() != nil {
			t.Fatal("isolated legacy environment check timed out before a flag verdict")
		}
		enabled := bytes.Contains(out, []byte("finite_legacy_environment_payload_flag=true"))
		t.Logf("finite_legacy_environment_enabled_payload_flag=%t", enabled)
		if enabled {
			t.Fatal("legacy environment activated payload flag in isolated child")
		}
		t.Fatal("isolated legacy environment check failed before a flag verdict")
	}
	if !bytes.Contains(out, []byte("finite_legacy_environment_payload_flag=false")) {
		t.Fatal("isolated child did not record the disabled flag")
	}
	t.Log("finite_legacy_environment_enabled_payload_flag=false")
}

// The child owns its logger and only returns finite booleans. Raw DATA and
// peer error-control text are separate observations, never printed or persisted.
func TestStarterLegacyEnvironmentCannotExposeWireText(t *testing.T) {
	const marker = "STARTER_WIRE_PRIVACY_CHILD"
	if os.Getenv(marker) == "1" {
		var capture starterPrivateLogCapture
		logger := logrus.StandardLogger()
		oldOutput, oldLevel := logger.Out, logger.GetLevel()
		logger.SetOutput(&capture)
		logger.SetLevel(logrus.DebugLevel)
		defer func() { logger.SetOutput(oldOutput); logger.SetLevel(oldLevel) }()
		dataCanary := "SYNTHETIC noncredential data text for privacy test"
		errorCanary := "SYNTHETIC noncredential peer error text for privacy test"
		target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if _, e := io.Copy(w, r.Body); e != nil {
				t.Error("synthetic target copy failed")
			}
		}))
		defer target.Close()
		h := startBoundedHarness(t, strings.TrimPrefix(target.URL, "http://"))
		response, e := h.client.Post(target.URL, "application/octet-stream", strings.NewReader(dataCanary))
		if e != nil {
			t.Fatal("real WSS DATA privacy fixture failed")
		}
		body, e := io.ReadAll(response.Body)
		response.Body.Close()
		if e != nil || string(body) != dataCanary {
			t.Fatal("synthetic WSS DATA did not round trip")
		}
		// A conforming incoming Error frame can carry arbitrary bounded peer text.
		// Bypass only the local outgoing errorPayload sanitizer in this peer fixture,
		// never the real incoming decoder or its limits.
		if e = h.agent.conn.WriteMessageContext(context.Background(), websocket.BinaryMessage, time.Now().Add(time.Second), (&message{id: nextid(), connID: 100, messageType: Error, bytes: []byte(errorCanary)}).Bytes()); e != nil {
			t.Fatal("real WSS error-control probe failed")
		}
		// A later successful request on the same ordered websocket is a processing
		// fence, not a business retry. Its body differs from both sensitive canaries.
		response, e = h.client.Post(target.URL, "application/octet-stream", strings.NewReader("processing fence"))
		if e != nil {
			t.Fatal("WSS privacy processing fence failed")
		}
		_, e = io.Copy(io.Discard, response.Body)
		response.Body.Close()
		if e != nil {
			t.Fatal("WSS privacy fence did not complete")
		}
		h.close()
		dataVisible, errorVisible := capture.contains(dataCanary), capture.contains(errorCanary)
		fmt.Printf("finite_wire_privacy flag=%t debugSelected=true dataText=%t errorControlText=%t\n", PrintTunnelData, dataVisible, errorVisible)
		if dataVisible || errorVisible {
			t.Fatal("legacy environment exposed wire text in debug log")
		}
		return
	}
	childCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	child := exec.CommandContext(childCtx, os.Args[0], "-test.run=^TestStarterLegacyEnvironmentCannotExposeWireText$")
	for _, item := range os.Environ() {
		if !strings.HasPrefix(item, marker+"=") && !strings.HasPrefix(item, "CATTLE_TUNNEL_DATA_DEBUG=") {
			child.Env = append(child.Env, item)
		}
	}
	child.Env = append(child.Env, marker+"=1", "CATTLE_TUNNEL_DATA_DEBUG=true")
	out, e := child.CombinedOutput()
	flag := bytes.Contains(out, []byte("flag=true"))
	dataVisible := bytes.Contains(out, []byte("dataText=true"))
	errorVisible := bytes.Contains(out, []byte("errorControlText=true"))
	t.Logf("finite_wire_privacy flag=%t debugSelected=true dataText=%t errorControlText=%t", flag, dataVisible, errorVisible)
	if childCtx.Err() != nil {
		t.Fatal("isolated wire privacy probe timed out before completion")
	}
	if e != nil {
		t.Fatal("isolated wire privacy probe failed")
	}
	if !bytes.Contains(out, []byte("finite_wire_privacy flag=false debugSelected=true dataText=false errorControlText=false")) {
		t.Fatal("isolated wire privacy probe omitted its finite negative verdict")
	}
}

type starterPrivateLogCapture struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (c *starterPrivateLogCapture) Write(p []byte) (int, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.buffer.Write(p)
}
func (c *starterPrivateLogCapture) contains(text string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return strings.Contains(c.buffer.String(), text)
}

// Memory-only diagnostic checks. No sockets, cancellation or protocol schedule.
type snapshotStateContext struct {
	context.Context
	state error
}

func (c *snapshotStateContext) Err() error { return c.state }

func TestStarterFailureSnapshotPreservesErrorContracts(t *testing.T) {
	for _, sentinel := range []error{context.Canceled, context.DeadlineExceeded, io.EOF, io.ErrUnexpectedEOF, io.ErrClosedPipe, net.ErrClosed, ErrClosed, ErrProtocol, ErrFrameLimit, ErrBufferLimit, ErrQueueLimit, ErrStreamLimit, ErrCredit} {
		if got := snapshotFailure(sentinel, "stream_read", nil, nil); got != sentinel {
			t.Fatal("raw sentinel identity changed")
		}
	}
	original := &net.OpError{Op: "fixed", Err: context.Canceled}
	got := snapshotFailure(original, "stream_write", nil, nil)
	var network *net.OpError
	if got.Error() != original.Error() || !errors.Is(got, context.Canceled) || !errors.As(got, &network) || network != original || errors.Unwrap(got) != original {
		t.Fatal("error meaning/chain changed")
	}
	details := got.(failureSnapshot)
	op, session, stream, connection := details.TunnelFailureSnapshot()
	if op != "stream_write" || session != "unknown" || stream != "unknown" || connection != "unknown" {
		t.Fatal("absent evidence invented state")
	}
	outer := fmt.Errorf("fixed outer: %w", got)
	if snapshotFailure(outer, "connect_submit", nil, nil) != outer {
		t.Fatal("outer snapshot replaced deeper evidence")
	}
	if snapshotFailure(nil, "stream_read", nil, nil) != nil {
		t.Fatal("successful error path changed")
	}
}

func TestStarterFailureSnapshotFreezesPreCleanupState(t *testing.T) {
	sessionCtx := &snapshotStateContext{Context: context.Background()}
	streamCtx := &snapshotStateContext{Context: context.Background()}
	session := &Session{ctx: sessionCtx}
	conn := &connection{ctx: streamCtx, err: io.EOF}
	original := errors.Join(errors.New("private diagnostic canary"), context.Canceled)
	got := snapshotFailure(original, "stream_read", session, conn)
	// Simulate later state mutation without executing cleanup, timers or workers.
	sessionCtx.state = context.Canceled
	streamCtx.state = context.DeadlineExceeded
	conn.err = io.ErrClosedPipe
	op, s, c, e := got.(failureSnapshot).TunnelFailureSnapshot()
	if op != "stream_read" || s != "active" || c != "active" || e != "eof" {
		t.Fatal("failure snapshot read cleanup-time state")
	}
	later := snapshotFailure(original, "connect_submit", session, conn)
	op, s, c, e = later.(failureSnapshot).TunnelFailureSnapshot()
	if op != "connect_submit" || s != "cancelled" || c != "deadline" || e != "closed_pipe" {
		t.Fatal("current boundary evidence missing")
	}
}

func TestStarterFailureSnapshotFiniteValues(t *testing.T) {
	for _, row := range []struct {
		err  error
		want string
	}{{nil, "none"}, {io.EOF, "eof"}, {errCloseSyncConnections, "sync_removed"}, {io.ErrClosedPipe, "closed_pipe"}, {ErrClosed, "connection_closed"}, {net.ErrClosed, "connection_closed"}, {context.Canceled, "cancelled"}, {context.DeadlineExceeded, "deadline"}, {ErrFrameLimit, "frame_limit"}, {ErrBufferLimit, "buffer_limit"}, {ErrQueueLimit, "queue_limit"}, {ErrStreamLimit, "stream_limit"}, {ErrProtocol, "protocol"}, {ErrCredit, "credit"}, {errors.New("untrusted"), "unknown"}} {
		if connectionFailureClass(row.err) != row.want {
			t.Fatal("finite connection error classification changed")
		}
	}
	ctx := &snapshotStateContext{Context: context.Background(), state: errors.New("untrusted")}
	got := snapshotFailure(errors.New("untrusted"), "untrusted operation", &Session{ctx: ctx}, &connection{ctx: ctx, err: errors.New("untrusted")})
	op, s, c, e := got.(failureSnapshot).TunnelFailureSnapshot()
	if op != "unknown" || s != "unknown" || c != "unknown" || e != "unknown" || failureContextState(nil) != "unknown" {
		t.Fatal("untrusted metadata escaped finite classes")
	}
}

// Preserve the direct net.Error assertion used by HTTP/TLS callers, not only As.
type snapshotTemporaryError struct{}

func (snapshotTemporaryError) Error() string   { return "fixed temporary failure" }
func (snapshotTemporaryError) Timeout() bool   { return true }
func (snapshotTemporaryError) Temporary() bool { return true }
func TestStarterFailureSnapshotPreservesDirectNetworkInterface(t *testing.T) {
	original := &net.OpError{Op: "fixed", Err: snapshotTemporaryError{}}
	got := snapshotFailure(original, "stream_write", nil, nil)
	network, ok := got.(net.Error)
	if !ok || network.Timeout() != original.Timeout() || network.Temporary() != original.Temporary() {
		t.Fatal("direct net.Error semantics changed")
	}
	wrapped := fmt.Errorf("outer: %w", original)
	got = snapshotFailure(wrapped, "stream_write", nil, nil)
	if _, ok := got.(net.Error); ok {
		t.Fatal("generic error acquired direct network semantics")
	}
	var nested net.Error
	if !errors.As(got, &nested) || !nested.Timeout() {
		t.Fatal("nested network semantics lost")
	}
}
