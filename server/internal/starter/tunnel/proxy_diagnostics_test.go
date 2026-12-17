package tunnel

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/transportevent"
	"github.com/rancher/remotedialer"
)

// Pure state fixture: no cancellation, timers, sockets or workers are started.
type diagnosticStateContext struct {
	context.Context
	err error
}

func (c *diagnosticStateContext) Err() error { return c.err }

func TestPrivateProxyDiagnosticActualFailureKeepsHTTPUnchanged(t *testing.T) {
	const ownedID = "e681f6cd-b825-4abe-95bf-6ac46992c654"
	const canary = "untrusted-raw-error-and-header-value"
	target, err := ValidateTarget("https://edge.example", "http://private.example", "https://console.example", []string{"edge.example"})
	if err != nil {
		t.Fatal(err)
	}
	var original *httptest.ResponseRecorder
	for _, enabled := range []bool{false, true} {
		var events []ModuleEvent
		m := &Module{root: context.Background()}
		if enabled {
			m.options.Observe = func(event ModuleEvent) { events = append(events, event) }
		}
		observe := m.proxyFailureObserver(ownedID, context.Background(), &Lease{ctx: context.Background()})
		if !enabled && observe != nil {
			t.Fatal("disabled observer allocated a failure callback")
		}
		proxy, err := newApplicationProxy(target, func(context.Context, string, string) (net.Conn, error) {
			return nil, errors.New(canary) // immediate local failure, no network dial
		}, nil, observe)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest("GET", "https://edge.example/private-target", nil)
		r.Header.Set("X-Starter-Tunnel-Request-ID", canary)
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, r)
		if w.Code != http.StatusServiceUnavailable || w.Header().Get("X-Starter-Tunnel-Error") != "proxy_transport_unavailable" {
			t.Fatal("original proxy failure response changed")
		}
		if !enabled {
			original = w
			if len(events) != 0 {
				t.Fatal("disabled observation emitted an event")
			}
			continue
		}
		if w.Code != original.Code || !reflect.DeepEqual(w.Header(), original.Header()) || w.Body.String() != original.Body.String() {
			t.Fatal("observation changed HTTP output")
		}
		if len(events) != 1 {
			t.Fatal("actual failed proxy did not emit exactly one event")
		}
		e := events[0]
		if e.Kind != "gateway_proxy_failed" || e.Reason != "transport_failure" || e.RequestID != ownedID || e.ProxyErrorClass != "transport_unavailable" || e.RequestContextState != "active" || e.RootContextState != "active" || e.LeaseState != "active" || e.LeaseReason != "unknown" || e.At.IsZero() {
			t.Fatal("failure event fields lost or invented a termination cause")
		}
		if e.UpstreamDialState != "failed" || e.UpstreamFirstReadErrorClass != "none" || e.UpstreamFirstWriteErrorClass != "none" || e.UpstreamFirstIOOperation != "none" || e.UpstreamLocalCloseState != "unknown" {
			t.Fatal("upstream failure snapshot lost bounded defaults")
		}
		encoded, _ := json.Marshal(e)
		for _, forbidden := range []string{canary, "private.example", "private-target", "transport_ended"} {
			if strings.Contains(string(encoded)+w.Body.String(), forbidden) {
				t.Fatal("private or unbounded detail entered the event/response")
			}
		}
		if e.AgentID != "" || e.Generation != 0 || e.Connection != 0 || w.Header().Get("X-Starter-Tunnel-Lease-Reason") != "" {
			t.Fatal("proxy event added identity or public diagnosis")
		}
		proxy.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "https://unlisted.example/", nil))
		if len(events) != 1 {
			t.Fatal("pre-proxy rejection emitted a proxy failure event")
		}
	}
}

func TestPrivateProxyDiagnosticSnapshotsFailureTime(t *testing.T) {
	request := &diagnosticStateContext{Context: context.Background()}
	root := &diagnosticStateContext{Context: context.Background()}
	lease := &Lease{ctx: context.Background()}
	var event ModuleEvent
	m := &Module{root: root, options: ModuleOptions{Observe: func(e ModuleEvent) { event = e }}}
	observe := m.proxyFailureObserver("owned-correlation", request, lease)
	request.err = context.DeadlineExceeded
	root.err = context.Canceled
	lease.reason = "authorization_deadline"
	observe("deadline", context.DeadlineExceeded, proxyUpstreamDiagnostic{})
	if event.RequestContextState != "deadline" || event.RootContextState != "cancelled" || event.LeaseState != "ended" || event.LeaseReason != "authorization_deadline" {
		t.Fatal("observer used construction-time state or guessed cancellation owner")
	}
}

func TestPrivateProxyDiagnosticFiniteClassesAndStates(t *testing.T) {
	for _, code := range []string{"stream_capacity", "control_queue_capacity", "frame_limit", "receive_window", "window_credit", "protocol", "cancelled", "deadline", "peer_eof", "connection_closed", "websocket_closed", "tls_verification", "io_timeout", "transport_unavailable"} {
		if proxyDiagnosticClass(code) != code {
			t.Fatal("known finite transport classification lost")
		}
	}
	for _, code := range []string{"", "none", "untrusted-error-text", "https://private.example/"} {
		if proxyDiagnosticClass(code) != "unknown" {
			t.Fatal("unbounded classification accepted")
		}
	}
	for _, row := range []struct {
		err  error
		want string
	}{{nil, "active"}, {context.Canceled, "cancelled"}, {context.DeadlineExceeded, "deadline"}, {errors.New("untrusted-error-text"), "unknown"}} {
		if diagnosticContextState(&diagnosticStateContext{Context: context.Background(), err: row.err}) != row.want {
			t.Fatal("context state not finite")
		}
	}
	if diagnosticContextState(nil) != "unknown" {
		t.Fatal("missing context inferred active")
	}
	for _, reason := range []string{"lease_expired", "authorization_failed", "authorization_deadline", "parent_cancelled", "resource_changed", "closed"} {
		state, got := diagnosticLeaseSnapshot(&Lease{ctx: context.Background(), reason: reason})
		if state != "ended" || got != reason {
			t.Fatal("finite lease snapshot changed")
		}
	}
	for _, reason := range []string{"", "untrusted-error-text"} {
		state, got := diagnosticLeaseSnapshot(&Lease{ctx: context.Background(), reason: reason})
		if reason == "" && (state != "active" || got != "unknown") || reason != "" && (state != "unknown" || got != "unknown") {
			t.Fatal("active/unknown lease became a termination claim")
		}
	}
	if state, reason := diagnosticLeaseSnapshot(nil); state != "unknown" || reason != "unknown" {
		t.Fatal("missing lease inferred ended")
	}
}

// Deliberately untrusted structural provider: only finite fields may be observed.
type fixedTransportSnapshot struct {
	cause                                  error
	operation, session, stream, connection string
}

func (e *fixedTransportSnapshot) Error() string { return e.cause.Error() }
func (e *fixedTransportSnapshot) Unwrap() error { return e.cause }
func (e *fixedTransportSnapshot) TunnelFailureSnapshot() (string, string, string, string) {
	return e.operation, e.session, e.stream, e.connection
}

func TestPrivateProxyDiagnosticTransportSnapshotWhitelistsAndPreservesClassification(t *testing.T) {
	for _, operation := range []string{"connect_submit", "stream_write", "stream_read"} {
		for _, state := range []string{"active", "cancelled", "deadline"} {
			for _, connection := range []string{"none", "eof", "sync_removed", "closed_pipe", "connection_closed", "cancelled", "deadline", "frame_limit", "buffer_limit", "queue_limit", "stream_limit", "protocol", "credit"} {
				original := &net.OpError{Op: "fixed", Err: context.Canceled}
				failure := &fixedTransportSnapshot{cause: original, operation: operation, session: state, stream: state, connection: connection}
				before, code := transportevent.Classify(original)
				after, gotCode := transportevent.Classify(failure)
				var typed *net.OpError
				if before != after || code != gotCode || !errors.Is(failure, context.Canceled) || !errors.As(failure, &typed) || typed != original || failure.Error() != original.Error() {
					t.Fatal("diagnostic error changed classification/chain")
				}
				op, s, c, e := diagnosticTransportSnapshot(failure)
				if op != operation || s != state || c != state || e != connection {
					t.Fatal("finite snapshot was lost")
				}
			}
		}
	}
	for _, failure := range []error{nil, errors.New("private canary"), &fixedTransportSnapshot{cause: errors.New("private canary"), operation: "private canary", session: "private canary", stream: "private canary", connection: "private canary"}} {
		op, s, c, e := diagnosticTransportSnapshot(failure)
		if op != "unknown" || s != "unknown" || c != "unknown" || e != "unknown" {
			t.Fatal("missing/untrusted evidence did not remain unknown")
		}
	}
	failure := &fixedTransportSnapshot{cause: context.Canceled, operation: "stream_read", session: "active", stream: "active", connection: "eof"}
	var event ModuleEvent
	m := &Module{root: context.Background(), options: ModuleOptions{Observe: func(e ModuleEvent) { event = e }}}
	m.proxyFailureObserver("owned-correlation", context.Background(), &Lease{ctx: context.Background()})("cancelled", failure, proxyUpstreamDiagnostic{DialState: "connected", FirstReadErrorClass: "eof", FirstWriteErrorClass: "none", FirstIOOperation: "read", LocalCloseState: "not_started"})
	failure.operation = "untrusted later state"
	failure.connection = "closed_pipe"
	if event.TransportOperation != "stream_read" || event.SessionContextState != "active" || event.StreamContextState != "active" || event.ConnectionErrorClass != "eof" || event.UpstreamDialState != "connected" || event.UpstreamFirstReadErrorClass != "eof" || event.UpstreamFirstIOOperation != "read" || event.UpstreamLocalCloseState != "not_started" {
		t.Fatal("observer retained mutable diagnostic state")
	}
	encoded, _ := json.Marshal(event)
	if strings.Contains(string(encoded), "untrusted") {
		t.Fatal("unbounded diagnostic metadata escaped")
	}
}

type diagnosticIOAddr struct{}

func (diagnosticIOAddr) Network() string { return "tcp" }
func (diagnosticIOAddr) String() string  { return "owned-diagnostic" }

type diagnosticIOConn struct {
	readFn  func([]byte) (int, error)
	writeFn func([]byte) (int, error)
	closeFn func() error
}

func (c *diagnosticIOConn) Read(p []byte) (int, error)  { return c.readFn(p) }
func (c *diagnosticIOConn) Write(p []byte) (int, error) { return c.writeFn(p) }
func (c *diagnosticIOConn) Close() error {
	if c.closeFn != nil {
		return c.closeFn()
	}
	return nil
}
func (c *diagnosticIOConn) LocalAddr() net.Addr              { return diagnosticIOAddr{} }
func (c *diagnosticIOConn) RemoteAddr() net.Addr             { return diagnosticIOAddr{} }
func (c *diagnosticIOConn) SetDeadline(time.Time) error      { return nil }
func (c *diagnosticIOConn) SetReadDeadline(time.Time) error  { return nil }
func (c *diagnosticIOConn) SetWriteDeadline(time.Time) error { return nil }

func TestPrivateProxyDiagnosticUpstreamIOFieldsDistinguishRemoteEOFAndLocalClose(t *testing.T) {
	// Remote EOF first: requestConn preserves the original error and records the
	// observed first terminal I/O boundary; later local Close must not rewrite it.
	remote := bindRequestConn(context.Background(), &diagnosticIOConn{
		readFn:  func([]byte) (int, error) { return 0, io.EOF },
		writeFn: func(p []byte) (int, error) { return len(p), nil },
	})
	if _, err := remote.Read(make([]byte, 1)); err != io.EOF || !errors.Is(err, io.EOF) {
		t.Fatal("requestConn replaced remote EOF error")
	}
	remoteSnapshot := remote.diagnosticSnapshot()
	if remoteSnapshot.FirstReadErrorClass != "eof" || remoteSnapshot.FirstWriteErrorClass != "none" || remoteSnapshot.FirstIOOperation != "read" || remoteSnapshot.LocalCloseState != "not_started" {
		t.Fatal("remote EOF snapshot changed")
	}
	if err := remote.Close(); err != nil {
		t.Fatal("remote conn local close failed")
	}
	afterClose := remote.diagnosticSnapshot()
	if afterClose.FirstReadErrorClass != "eof" || afterClose.FirstIOOperation != "read" || afterClose.LocalCloseState != "not_started" {
		t.Fatal("local close after terminal I/O rewrote observed first terminal I/O boundary")
	}
	typed := &net.OpError{Op: "read", Net: "tcp", Err: context.DeadlineExceeded}
	typedConn := bindRequestConn(context.Background(), &diagnosticIOConn{readFn: func([]byte) (int, error) { return 0, typed }, writeFn: func(p []byte) (int, error) { return len(p), nil }})
	if _, err := typedConn.Read(make([]byte, 1)); err != typed || !errors.Is(err, context.DeadlineExceeded) {
		t.Fatal("requestConn replaced typed deadline error")
	}
	var actualTyped *net.OpError
	if _, err := typedConn.Read(make([]byte, 1)); !errors.As(err, &actualTyped) || actualTyped != typed {
		t.Fatal("requestConn changed errors.As chain")
	}

	// Local close first: local Close starts before the blocked read observes
	// closed_pipe, so the boundary marks local close started without changing
	// the returned error sentinel.
	readEntered := make(chan struct{})
	unblockRead := make(chan struct{})
	var enteredOnce, closeOnce sync.Once
	var closeErr error
	localRaw := &diagnosticIOConn{
		readFn: func([]byte) (int, error) {
			enteredOnce.Do(func() { close(readEntered) })
			<-unblockRead
			return 0, io.ErrClosedPipe
		},
		writeFn: func(p []byte) (int, error) { return len(p), nil },
		closeFn: func() error {
			closeOnce.Do(func() { close(unblockRead) })
			return closeErr
		},
	}
	local := bindRequestConn(context.Background(), localRaw)
	readErrCh := make(chan error, 1)
	go func() {
		_, err := local.Read(make([]byte, 1))
		readErrCh <- err
	}()
	<-readEntered
	if err := local.Close(); err != nil {
		t.Fatal("local Close failed")
	}
	if err := <-readErrCh; err != io.ErrClosedPipe || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatal("requestConn replaced local close error")
	}
	localSnapshot := local.diagnosticSnapshot()
	if localSnapshot.FirstReadErrorClass != "closed_pipe" || localSnapshot.FirstWriteErrorClass != "none" || localSnapshot.FirstIOOperation != "read" || localSnapshot.LocalCloseState != "started" {
		t.Fatal("local close boundary snapshot changed")
	}

	var events []ModuleEvent
	m := &Module{root: context.Background(), options: ModuleOptions{Observe: func(e ModuleEvent) { events = append(events, e) }}}
	observer := m.proxyFailureObserver("owned-correlation", context.Background(), &Lease{ctx: context.Background()})
	observer("connection_closed", io.EOF, proxyUpstreamDiagnostic{DialState: "connected", FirstReadErrorClass: remoteSnapshot.FirstReadErrorClass, FirstWriteErrorClass: remoteSnapshot.FirstWriteErrorClass, FirstIOOperation: remoteSnapshot.FirstIOOperation, LocalCloseState: remoteSnapshot.LocalCloseState})
	observer("connection_closed", io.ErrClosedPipe, proxyUpstreamDiagnostic{DialState: "connected", FirstReadErrorClass: localSnapshot.FirstReadErrorClass, FirstWriteErrorClass: localSnapshot.FirstWriteErrorClass, FirstIOOperation: localSnapshot.FirstIOOperation, LocalCloseState: localSnapshot.LocalCloseState})
	if len(events) != 2 || events[0].UpstreamFirstReadErrorClass != "eof" || events[0].UpstreamLocalCloseState != "not_started" || events[1].UpstreamFirstReadErrorClass != "closed_pipe" || events[1].UpstreamLocalCloseState != "started" {
		t.Fatal("upstream finite fields do not distinguish remote EOF from local close")
	}
}

func TestPrivateProxyDiagnosticNormalResponseEmitsNoFailureEvent(t *testing.T) {
	target, err := ValidateTarget("https://edge.example", "http://private.example", "https://console.example", []string{"edge.example"})
	if err != nil {
		t.Fatal(err)
	}
	var events []ModuleEvent
	m := &Module{root: context.Background(), options: ModuleOptions{Observe: func(e ModuleEvent) { events = append(events, e) }}}
	proxy, err := newApplicationProxy(target, func(context.Context, string, string) (net.Conn, error) {
		requestWritten := make(chan struct{})
		var writeOnce sync.Once
		reader := bytes.NewReader([]byte("HTTP/1.1 200 OK\r\nContent-Length: 2\r\nConnection: close\r\n\r\nok"))
		return &diagnosticIOConn{
			readFn: func(p []byte) (int, error) {
				<-requestWritten
				return reader.Read(p)
			},
			writeFn: func(p []byte) (int, error) {
				writeOnce.Do(func() { close(requestWritten) })
				return len(p), nil
			},
		}, nil
	}, nil, m.proxyFailureObserver("owned-correlation", context.Background(), &Lease{ctx: context.Background()}))
	if err != nil {
		t.Fatal(err)
	}
	w := httptest.NewRecorder()
	proxy.ServeHTTP(w, httptest.NewRequest("GET", "https://edge.example/ok", nil))
	if w.Code != http.StatusOK || w.Body.String() != "ok" || len(events) != 0 {
		t.Fatal("normal response emitted failure evidence or changed HTTP output")
	}
}

func TestPrivateProxyDiagnosticUpstreamSnapshotWhitelistsFiniteValues(t *testing.T) {
	for _, value := range []string{"not_started", "in_flight", "failed", "connected", "unknown"} {
		if proxyUpstreamDialState(value) != value {
			t.Fatal("known dial state lost")
		}
	}
	for _, value := range []string{"PRIVATE_ASCII_CANARY", ""} {
		if proxyUpstreamDialState(value) != "unknown" {
			t.Fatal("dial state accepted unbounded value")
		}
	}
	for _, value := range []string{"none", "eof", "cancelled", "deadline", "connection_closed", "closed_pipe", "stream_limit", "frame_limit", "buffer_limit", "queue_limit", "protocol", "credit", "websocket_closed", "tls_verification", "timeout", "unknown", "PRIVATE_ASCII_CANARY", ""} {
		got := proxyIOErrorClass(value)
		if strings.Contains(got, "PRIVATE") || (value == "PRIVATE_ASCII_CANARY" || value == "") && got != "unknown" {
			t.Fatal("I/O error class accepted unbounded value")
		}
	}
	for _, value := range []string{"none", "read", "write", "unknown", "PRIVATE_ASCII_CANARY", ""} {
		got := proxyFirstIOOperation(value)
		if strings.Contains(got, "PRIVATE") || (value == "PRIVATE_ASCII_CANARY" || value == "") && got != "unknown" {
			t.Fatal("I/O operation accepted unbounded value")
		}
	}
	for _, value := range []string{"not_started", "started", "unknown", "PRIVATE_ASCII_CANARY", ""} {
		got := proxyLocalCloseState(value)
		if strings.Contains(got, "PRIVATE") || (value == "PRIVATE_ASCII_CANARY" || value == "") && got != "unknown" {
			t.Fatal("local close state accepted unbounded value")
		}
	}
	bad := proxyUpstreamSnapshot(proxyUpstreamDiagnostic{DialState: "PRIVATE_ASCII_CANARY", FirstReadErrorClass: "PRIVATE_ASCII_CANARY", FirstWriteErrorClass: "PRIVATE_ASCII_CANARY", FirstIOOperation: "PRIVATE_ASCII_CANARY", LocalCloseState: "PRIVATE_ASCII_CANARY"})
	if bad.DialState != "unknown" || bad.FirstReadErrorClass != "unknown" || bad.FirstWriteErrorClass != "unknown" || bad.FirstIOOperation != "unknown" || bad.LocalCloseState != "unknown" {
		t.Fatal("upstream snapshot whitelist failed")
	}
	var event ModuleEvent
	m := &Module{root: context.Background(), options: ModuleOptions{Observe: func(e ModuleEvent) { event = e }}}
	m.proxyFailureObserver("owned-correlation", context.Background(), &Lease{ctx: context.Background()})("cancelled", context.Canceled, proxyUpstreamDiagnostic{DialState: "PRIVATE_ASCII_CANARY", FirstReadErrorClass: "PRIVATE_ASCII_CANARY", FirstWriteErrorClass: "PRIVATE_ASCII_CANARY", FirstIOOperation: "PRIVATE_ASCII_CANARY", LocalCloseState: "PRIVATE_ASCII_CANARY"})
	if event.UpstreamDialState != "unknown" || event.UpstreamFirstReadErrorClass != "unknown" || event.UpstreamFirstWriteErrorClass != "unknown" || event.UpstreamFirstIOOperation != "unknown" || event.UpstreamLocalCloseState != "unknown" {
		t.Fatal("event accepted unbounded upstream snapshot value")
	}
	encoded, _ := json.Marshal(event)
	if strings.Contains(string(encoded), "PRIVATE_ASCII_CANARY") {
		t.Fatal("unbounded upstream snapshot canary escaped event")
	}
}

func TestPrivateProxyDiagnosticUpstreamFailuresPreserveHTTPValues(t *testing.T) {
	var baseline *httptest.ResponseRecorder
	for _, enabled := range []bool{false, true} {
		var events []ModuleEvent
		m := &Module{root: context.Background()}
		if enabled {
			m.options.Observe = func(e ModuleEvent) { events = append(events, e) }
		}
		target, err := ValidateTarget("https://edge.example", "http://private.example", "https://console.example", []string{"edge.example"})
		if err != nil {
			t.Fatal(err)
		}
		proxy, err := newApplicationProxy(target, func(context.Context, string, string) (net.Conn, error) {
			return &diagnosticIOConn{readFn: func([]byte) (int, error) { return 0, io.EOF }, writeFn: func(p []byte) (int, error) { return len(p), nil }}, nil
		}, nil, m.proxyFailureObserver("owned-correlation", context.Background(), &Lease{ctx: context.Background()}))
		if err != nil {
			t.Fatal(err)
		}
		w := httptest.NewRecorder()
		proxy.ServeHTTP(w, httptest.NewRequest("GET", "https://edge.example/upstream", nil))
		if !enabled {
			baseline = w
			if len(events) != 0 {
				t.Fatal("disabled observer emitted event")
			}
			continue
		}
		if baseline == nil || w.Code != baseline.Code || !reflect.DeepEqual(w.Header(), baseline.Header()) || w.Body.String() != baseline.Body.String() {
			t.Fatal("observation changed HTTP failure output")
		}
		if len(events) != 1 {
			t.Fatal("upstream failure did not emit exactly one event")
		}
		e := events[0]
		if e.UpstreamDialState != "connected" || e.UpstreamFirstReadErrorClass != "eof" || e.UpstreamFirstWriteErrorClass != "none" || e.UpstreamFirstIOOperation != "read" || e.UpstreamLocalCloseState != "not_started" {
			t.Fatal("remote EOF boundary fields changed")
		}
	}
}

func TestPrivateProxyDiagnosticUpstreamDialStates(t *testing.T) {
	lifecycle := newUpstreamLifecycle()
	if got := lifecycle.diagnosticSnapshot().DialState; got != "not_started" {
		t.Fatal("untried dial state changed")
	}
	_, finish, admitted := lifecycle.beginDial(context.Background())
	if !admitted {
		t.Fatal("dial admission failed")
	}
	if got := lifecycle.diagnosticSnapshot().DialState; got != "in_flight" {
		t.Fatal("in-flight dial state lost")
	}
	lifecycle.recordDialResult(true)
	finish()
	if got := lifecycle.diagnosticSnapshot().DialState; got != "connected" {
		t.Fatal("connected dial state lost")
	}
	failed := newUpstreamLifecycle()
	_, failedFinish, admitted := failed.beginDial(context.Background())
	if !admitted {
		t.Fatal("failed dial admission failed")
	}
	failed.recordDialResult(false)
	failedFinish()
	if got := failed.diagnosticSnapshot().DialState; got != "failed" {
		t.Fatal("failed dial state lost")
	}
}

func TestPrivateProxyDiagnosticCreditClassPreservedThroughEvent(t *testing.T) {
	if diagnosticIOErrorClass(remotedialer.ErrCredit) != "credit" {
		t.Fatal("actual ErrCredit did not classify as credit")
	}
	conn := bindRequestConn(context.Background(), &diagnosticIOConn{
		readFn:  func([]byte) (int, error) { return 0, remotedialer.ErrCredit },
		writeFn: func(p []byte) (int, error) { return len(p), nil },
	})
	if _, err := conn.Read(make([]byte, 1)); err != remotedialer.ErrCredit || !errors.Is(err, remotedialer.ErrCredit) {
		t.Fatal("requestConn replaced ErrCredit sentinel")
	}
	snapshot := conn.diagnosticSnapshot()
	if snapshot.FirstReadErrorClass != "credit" || snapshot.FirstWriteErrorClass != "none" || snapshot.FirstIOOperation != "read" {
		t.Fatal("credit snapshot lost classification")
	}
	var event ModuleEvent
	m := &Module{root: context.Background(), options: ModuleOptions{Observe: func(e ModuleEvent) { event = e }}}
	m.proxyFailureObserver("owned-correlation", context.Background(), &Lease{ctx: context.Background()})("window_credit", remotedialer.ErrCredit, proxyUpstreamDiagnostic{
		DialState: "connected", FirstReadErrorClass: snapshot.FirstReadErrorClass, FirstWriteErrorClass: snapshot.FirstWriteErrorClass, FirstIOOperation: snapshot.FirstIOOperation, LocalCloseState: snapshot.LocalCloseState,
	})
	if event.UpstreamFirstReadErrorClass != "credit" || proxyIOErrorClass(event.UpstreamFirstReadErrorClass) != "credit" {
		t.Fatal("ErrCredit ModuleEvent lost credit enum")
	}
}
