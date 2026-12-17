package tunnel

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
)

const (
	drTargetAddress = "ordinary-target.invalid:80"
	drPath          = "/eof-after-complete-response"
	drBody          = "STARTER-FIXED-WSS-EOF-COMPLETE-200-BODY"
)

type drWSFrame struct {
	fin     bool
	opcode  byte
	payload []byte
}

func parseDRWSFrame(data []byte) (drWSFrame, int, bool) {
	var frame drWSFrame
	if len(data) < 2 {
		return frame, 0, false
	}
	frame.fin = data[0]&0x80 != 0
	frame.opcode = data[0] & 0x0f
	masked := data[1]&0x80 != 0
	length := uint64(data[1] & 0x7f)
	offset := 2
	switch length {
	case 126:
		if len(data) < offset+2 {
			return frame, 0, false
		}
		length = uint64(binary.BigEndian.Uint16(data[offset : offset+2]))
		offset += 2
	case 127:
		if len(data) < offset+8 {
			return frame, 0, false
		}
		length = binary.BigEndian.Uint64(data[offset : offset+8])
		offset += 8
	}
	if length > 1<<20 {
		return frame, 0, false
	}
	var maskKey [4]byte
	if masked {
		if len(data) < offset+4 {
			return frame, 0, false
		}
		copy(maskKey[:], data[offset:offset+4])
		offset += 4
	}
	if uint64(len(data)-offset) < length {
		return frame, 0, false
	}
	frame.payload = append([]byte(nil), data[offset:offset+int(length)]...)
	if masked {
		for index := range frame.payload {
			frame.payload[index] ^= maskKey[index%4]
		}
	}
	return frame, offset + int(length), true
}

func readDRVarint(reader *bytes.Reader) (int64, bool) {
	value, err := binary.ReadVarint(reader)
	if err != nil {
		return 0, false
	}
	return value, true
}

func parseDRMessage(payload []byte) (connID int64, kind int64, body []byte, ok bool) {
	reader := bytes.NewReader(payload)
	if _, ok = readDRVarint(reader); !ok {
		return 0, 0, nil, false
	}
	if connID, ok = readDRVarint(reader); !ok {
		return 0, 0, nil, false
	}
	if kind, ok = readDRVarint(reader); !ok {
		return 0, 0, nil, false
	}
	if kind == 1 || kind == 2 {
		if _, ok = readDRVarint(reader); !ok {
			return 0, 0, nil, false
		}
	}
	remaining, err := io.ReadAll(reader)
	if err != nil {
		return 0, 0, nil, false
	}
	return connID, kind, remaining, true
}

type drValidity struct {
	RequestDataFrameParsed       bool `json:"requestDataFrameParsed"`
	RequestDataConnMatches       bool `json:"requestDataConnMatches"`
	RequestDataCompleteGET       bool `json:"requestDataCompleteGET"`
	PhysicalWriteSuccess         bool `json:"physicalWriteSuccess"`
	RequestWriteReturnHeld       bool `json:"requestWriteReturnHeld"`
	TargetReceivedCompleteGET    bool `json:"targetReceivedCompleteGET"`
	TargetWroteComplete200       bool `json:"targetWroteComplete200Response"`
	ResponseDataObserved         bool `json:"responseDataObserved"`
	ResponseBodyObserved         bool `json:"responseBodyObserved"`
	EOFFrameParsed               bool `json:"eofFrameParsed"`
	EOFFrameConnMatches          bool `json:"eofFrameConnMatches"`
	EOFProcessedNextReadBoundary bool `json:"eofProcessedNextReadBoundary"`
}

type drStage struct {
	Stage                        string     `json:"stage"`
	Validity                     drValidity `json:"validity"`
	ProxyContext                 string     `json:"proxyContext"`
	SessionActive                bool       `json:"sessionActive"`
	WritePendingAtEOF            bool       `json:"writePendingAtEOF"`
	ResponseReadSuccessHeld      bool       `json:"responseReadSuccessHeld"`
	ReadDeliveryHeld             bool       `json:"readDeliveryHeld"`
	ReadDeliveryReleased         bool       `json:"readDeliveryReleased"`
	WriteReturnObserved          bool       `json:"writeReturnObserved"`
	WriteReturnClass             string     `json:"writeReturnClass"`
	WriteReturnBeforeReadRelease bool       `json:"writeReturnBeforeReadRelease"`
	HTTPStatus                   int        `json:"httpStatus,omitempty"`
	ExactBodyMatch               bool       `json:"exactBodyMatch"`
}

type drWriteConn struct {
	net.Conn
	outMu                  sync.Mutex
	outHeaderBytes         []byte
	outHeaderDone          bool
	outWSBytes             []byte
	outFragment            []byte
	outFragmentActive      bool
	targetConnID           int64
	outConnectParsed       bool
	outData                []byte
	outRequestFrame        bool
	outRequestConnMatches  bool
	outRequestComplete     bool
	outPhysicalSuccess     bool
	outWriteReturnHeld     bool
	outWriteReturned       bool
	writeReturnHeldCh      chan struct{}
	releaseWriteReturn     chan struct{}
	releaseWriteOnce       sync.Once
	inMu                   sync.Mutex
	inHeaderBytes          []byte
	inHeaderDone           bool
	inWSBytes              []byte
	inFragment             []byte
	inFragmentActive       bool
	inResponseData         []byte
	inResponseDataObserved bool
	inResponseBodyObserved bool
	inEOFFrameParsed       bool
	inEOFConnMatches       bool
	inEOFDelivery          bool
	inPostEOFReadBoundary  bool
	eofFrameCh             chan struct{}
	postEOFReadBoundaryCh  chan struct{}
}

func newDRWriteConn(conn net.Conn) *drWriteConn {
	return &drWriteConn{
		Conn:                  conn,
		writeReturnHeldCh:     make(chan struct{}),
		releaseWriteReturn:    make(chan struct{}),
		eofFrameCh:            make(chan struct{}),
		postEOFReadBoundaryCh: make(chan struct{}),
	}
}

func (c *drWriteConn) NetConn() net.Conn { return c.Conn }

func (c *drWriteConn) releaseRequestWriteReturn() {
	c.releaseWriteOnce.Do(func() { close(c.releaseWriteReturn) })
}

func (c *drWriteConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	hold := false
	c.outMu.Lock()
	c.consumeOutboundLocked(p, &hold)
	if hold && err == nil && n == len(p) {
		c.outPhysicalSuccess = true
		c.outWriteReturnHeld = true
		close(c.writeReturnHeldCh)
		release := c.releaseWriteReturn
		c.outMu.Unlock()
		<-release
		c.outMu.Lock()
		c.outWriteReturned = true
		c.outMu.Unlock()
		return n, err
	}
	c.outMu.Unlock()
	return n, err
}

func (c *drWriteConn) consumeOutboundLocked(data []byte, hold *bool) {
	frameData := data
	if !c.outHeaderDone {
		c.outHeaderBytes = append(c.outHeaderBytes, data...)
		index := bytes.Index(c.outHeaderBytes, []byte("\r\n\r\n"))
		if index < 0 {
			return
		}
		frameData = append([]byte(nil), c.outHeaderBytes[index+4:]...)
		c.outHeaderBytes = nil
		c.outHeaderDone = true
		if len(frameData) == 0 {
			return
		}
	}
	c.outWSBytes = append(c.outWSBytes, frameData...)
	for {
		frame, consumed, ok := parseDRWSFrame(c.outWSBytes)
		if !ok {
			return
		}
		c.outWSBytes = c.outWSBytes[consumed:]
		var message []byte
		switch frame.opcode {
		case websocket.BinaryMessage:
			if frame.fin {
				message = frame.payload
			} else {
				c.outFragment = append([]byte(nil), frame.payload...)
				c.outFragmentActive = true
				continue
			}
		case 0:
			if !c.outFragmentActive {
				continue
			}
			c.outFragment = append(c.outFragment, frame.payload...)
			if !frame.fin {
				continue
			}
			message = append([]byte(nil), c.outFragment...)
			c.outFragment = nil
			c.outFragmentActive = false
		default:
			continue
		}
		connID, kind, body, valid := parseDRMessage(message)
		if !valid {
			continue
		}
		switch kind {
		case 2:
			if bytes.Equal(body, []byte("tcp/"+drTargetAddress)) {
				c.targetConnID = connID
				c.outConnectParsed = true
			}
		case 1:
			if !c.outConnectParsed || connID != c.targetConnID {
				continue
			}
			c.outData = append(c.outData, body...)
			end := bytes.Index(c.outData, []byte("\r\n\r\n"))
			if end >= 0 && end+4 == len(c.outData) {
				requestLine := []byte("GET " + drPath + " HTTP/1.1\r\n")
				hostHeader := []byte("\r\nHost: edge.example\r\n")
				if bytes.HasPrefix(c.outData, requestLine) && bytes.Contains(c.outData, hostHeader) && !c.outRequestComplete {
					c.outRequestFrame = true
					c.outRequestConnMatches = true
					c.outRequestComplete = true
					if hold != nil {
						*hold = true
					}
				}
			}
		}
	}
}

func (c *drWriteConn) Read(p []byte) (int, error) {
	c.inMu.Lock()
	if c.inEOFDelivery && !c.inPostEOFReadBoundary {
		c.inPostEOFReadBoundary = true
		close(c.postEOFReadBoundaryCh)
	}
	c.inMu.Unlock()
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.consumeInbound(p[:n])
	}
	return n, err
}

func (c *drWriteConn) consumeInbound(data []byte) {
	c.inMu.Lock()
	defer c.inMu.Unlock()
	frameData := data
	if !c.inHeaderDone {
		c.inHeaderBytes = append(c.inHeaderBytes, data...)
		index := bytes.Index(c.inHeaderBytes, []byte("\r\n\r\n"))
		if index < 0 {
			return
		}
		frameData = append([]byte(nil), c.inHeaderBytes[index+4:]...)
		c.inHeaderBytes = nil
		c.inHeaderDone = true
		if len(frameData) == 0 {
			return
		}
	}
	c.inWSBytes = append(c.inWSBytes, frameData...)
	for {
		frame, consumed, ok := parseDRWSFrame(c.inWSBytes)
		if !ok {
			return
		}
		c.inWSBytes = c.inWSBytes[consumed:]
		var message []byte
		switch frame.opcode {
		case websocket.BinaryMessage:
			if frame.fin {
				message = frame.payload
			} else {
				c.inFragment = append([]byte(nil), frame.payload...)
				c.inFragmentActive = true
				continue
			}
		case 0:
			if !c.inFragmentActive {
				continue
			}
			c.inFragment = append(c.inFragment, frame.payload...)
			if !frame.fin {
				continue
			}
			message = append([]byte(nil), c.inFragment...)
			c.inFragment = nil
			c.inFragmentActive = false
		default:
			continue
		}
		connID, kind, body, valid := parseDRMessage(message)
		if !valid || c.targetConnID == 0 || connID != c.targetConnID {
			continue
		}
		switch kind {
		case 1:
			c.inResponseDataObserved = true
			c.inResponseData = append(c.inResponseData, body...)
			if bytes.Contains(c.inResponseData, []byte(drBody)) {
				c.inResponseBodyObserved = true
			}
		case 3:
			if bytes.Equal(body, []byte("EOF")) && !c.inEOFFrameParsed {
				c.inEOFFrameParsed = true
				c.inEOFConnMatches = true
				c.inEOFDelivery = true
				close(c.eofFrameCh)
			}
		}
	}
}

func (c *drWriteConn) validity() (drValidity, bool) {
	c.outMu.Lock()
	v := drValidity{
		RequestDataFrameParsed: c.outRequestFrame,
		RequestDataConnMatches: c.outRequestConnMatches,
		RequestDataCompleteGET: c.outRequestComplete,
		PhysicalWriteSuccess:   c.outPhysicalSuccess,
		RequestWriteReturnHeld: c.outWriteReturnHeld,
	}
	pending := c.outWriteReturnHeld && !c.outWriteReturned
	c.outMu.Unlock()
	c.inMu.Lock()
	v.ResponseDataObserved = c.inResponseDataObserved
	v.ResponseBodyObserved = c.inResponseBodyObserved
	v.EOFFrameParsed = c.inEOFFrameParsed
	v.EOFFrameConnMatches = c.inEOFConnMatches
	v.EOFProcessedNextReadBoundary = c.inPostEOFReadBoundary
	c.inMu.Unlock()
	return v, pending
}

func drErrorClass(err error) string {
	if err == nil {
		return "none"
	}
	switch {
	case errors.Is(err, io.EOF):
		return "eof"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	case errors.Is(err, net.ErrClosed), errors.Is(err, io.ErrClosedPipe), errors.Is(err, remotedialer.ErrClosed):
		return "connection_closed"
	default:
		return "unknown"
	}
}

type drUpstreamConn struct {
	net.Conn
	mu               sync.Mutex
	readHeld         bool
	readSuccess      bool
	readReleased     bool
	writeReturned    bool
	writeReturnClass string
	readHeldCh       chan struct{}
	writeReturnedCh  chan struct{}
	readHeldOnce     sync.Once
	writeReturnOnce  sync.Once
	releaseReadCh    <-chan struct{}
}

func newDRUpstreamConn(conn net.Conn, releaseReadCh <-chan struct{}) *drUpstreamConn {
	return &drUpstreamConn{Conn: conn, readHeldCh: make(chan struct{}), writeReturnedCh: make(chan struct{}), releaseReadCh: releaseReadCh}
}

func (c *drUpstreamConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.mu.Lock()
		hold := !c.readHeld
		if hold {
			c.readHeld = true
			c.readSuccess = true
		}
		c.mu.Unlock()
		if hold {
			c.readHeldOnce.Do(func() { close(c.readHeldCh) })
			<-c.releaseReadCh
		}
	}
	return n, err
}

func (c *drUpstreamConn) Write(p []byte) (int, error) {
	n, err := c.Conn.Write(p)
	class := drErrorClass(err)
	c.mu.Lock()
	first := !c.writeReturned
	if first {
		c.writeReturned = true
		c.writeReturnClass = class
	}
	c.mu.Unlock()
	if first {
		c.writeReturnOnce.Do(func() { close(c.writeReturnedCh) })
	}
	return n, err
}

func (c *drUpstreamConn) markReadReleased() {
	c.mu.Lock()
	c.readReleased = true
	c.mu.Unlock()
}

func (c *drUpstreamConn) snapshot() (readSuccess, readHeld, readReleased, writeReturned bool, writeClass string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.readSuccess, c.readHeld && !c.readReleased, c.readReleased, c.writeReturned, c.writeReturnClass
}

func drContextState(ctx context.Context) string {
	if ctx == nil || ctx.Err() == nil {
		return "active"
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return "deadline"
	}
	return "cancelled"
}

func TestFixedWSSCompleteResponseWithDelayedReadDelivery(t *testing.T) {
	target, err := ValidateTarget("https://edge.example", "http://private.test", "https://console.example", []string{"edge.example"})
	if err != nil {
		t.Fatal("delayed-read target validation failed")
	}
	var (
		targetMu        sync.Mutex
		targetReceived  bool
		targetResponded bool
	)
	targetRequestCh := make(chan struct{})
	targetResponseCh := make(chan struct{})
	var targetRequestOnce, targetResponseOnce sync.Once
	targetServer := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		bodyBytes, readErr := io.ReadAll(r.Body)
		valid := readErr == nil && r.Method == "GET" && r.URL.Path == drPath && r.Host == "edge.example" && r.ContentLength == 0 && len(bodyBytes) == 0
		targetMu.Lock()
		targetReceived = valid
		targetMu.Unlock()
		targetRequestOnce.Do(func() { close(targetRequestCh) })
		w.Header().Set("Content-Type", "text/plain")
		w.Header().Set("Content-Length", strconv.Itoa(len(drBody)))
		w.Header().Set("Connection", "close")
		w.WriteHeader(http.StatusOK)
		n, writeErr := w.Write([]byte(drBody))
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		targetMu.Lock()
		targetResponded = valid && writeErr == nil && n == len(drBody)
		targetMu.Unlock()
		targetResponseOnce.Do(func() { close(targetResponseCh) })
	}))
	targetServer.Config.SetKeepAlivesEnabled(false)
	targetServer.Start()
	t.Cleanup(targetServer.Close)
	serverWSCh := make(chan *websocket.Conn, 1)
	serverErrCh := make(chan error, 1)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, upgradeErr := upgrader.Upgrade(w, r, nil)
		if upgradeErr != nil {
			serverErrCh <- upgradeErr
			return
		}
		serverWSCh <- conn
	}))
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	var controlNet *drWriteConn
	dialer := &websocket.Dialer{
		NetDialTLSContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			raw, dialErr := (&net.Dialer{}).DialContext(ctx, network, address)
			if dialErr != nil {
				return nil, dialErr
			}
			tlsConn := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: "example.com"})
			if handshakeErr := tlsConn.HandshakeContext(ctx); handshakeErr != nil {
				raw.Close()
				return nil, handshakeErr
			}
			controlNet = newDRWriteConn(tlsConn)
			return controlNet, nil
		},
		HandshakeTimeout: 2 * time.Second,
	}
	clientWS, response, err := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), nil)
	if err != nil {
		t.Fatal("delayed-read fixed-WSS pair handshake failed")
	}
	if response != nil && response.Body != nil {
		response.Body.Close()
	}
	var serverWS *websocket.Conn
	select {
	case serverWS = <-serverWSCh:
	case <-serverErrCh:
		t.Fatal("delayed-read fixed-WSS pair upgrade failed")
	case <-time.After(3 * time.Second):
		t.Fatal("delayed-read fixed-WSS pair server endpoint not reached")
	}
	if controlNet == nil {
		t.Fatal("delayed-read fixed-WSS wrapper not installed")
	}
	targetAddr := targetServer.Listener.Addr().String()
	peerAuth := func(proto, address string) bool { return proto == "tcp" && address == drTargetAddress }
	controlAuth := func(string, string) bool { return true }
	peerLocalDialer := func(_ context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != drTargetAddress {
			return nil, errors.New("unexpected delayed-read target")
		}
		return net.Dial("tcp", targetAddr)
	}
	controlSession := remotedialer.NewClientSessionWithDialer(controlAuth, clientWS, nil)
	peerSession := remotedialer.NewClientSessionWithDialer(peerAuth, serverWS, peerLocalDialer)
	serveCtx, cancelServe := context.WithCancel(context.Background())
	controlServeDone := make(chan struct{})
	peerServeDone := make(chan struct{})
	go func() {
		defer close(controlServeDone)
		_, _ = controlSession.Serve(serveCtx)
	}()
	go func() {
		defer close(peerServeDone)
		_, _ = peerSession.Serve(serveCtx)
	}()
	var serveWG sync.WaitGroup
	serveWG.Add(2)
	go func() { defer serveWG.Done(); <-controlServeDone }()
	go func() { defer serveWG.Done(); <-peerServeDone }()
	reqCtx, cancelReq := context.WithCancel(context.Background())
	readReleaseCh := make(chan struct{})
	var releaseReadOnce sync.Once
	releaseRead := func() { releaseReadOnce.Do(func() { close(readReleaseCh) }) }
	var (
		delayedMu   sync.Mutex
		delayedConn *drUpstreamConn
		dialedCh    = make(chan struct{})
		dialedOnce  sync.Once
	)
	delayed := func() *drUpstreamConn {
		delayedMu.Lock()
		defer delayedMu.Unlock()
		return delayedConn
	}
	stopDial := make(chan struct{})
	var stopDialOnce sync.Once
	proxyDone := make(chan struct{})
	t.Cleanup(func() {
		if conn := delayed(); conn != nil {
			conn.markReadReleased()
		}
		releaseRead()
		controlNet.releaseRequestWriteReturn()
		stopDialOnce.Do(func() { close(stopDial) })
		cancelReq()
		cancelServe()
		controlSession.Close()
		peerSession.Close()
		_ = clientWS.Close()
		_ = serverWS.Close()
		done := make(chan struct{})
		go func() {
			serveWG.Wait()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			t.Error("delayed-read diagnostic sessions did not join")
		}
		select {
		case <-proxyDone:
		case <-time.After(3 * time.Second):
			t.Error("delayed-read proxy request did not join")
		}
	})
	dialFn := func(ctx context.Context, _, _ string) (net.Conn, error) {
		conn, dialErr := controlSession.Dial(ctx, "tcp", drTargetAddress)
		if dialErr != nil {
			return nil, dialErr
		}
		select {
		case <-stopDial:
			_ = conn.Close()
			return nil, context.Canceled
		default:
		}
		wrapped := newDRUpstreamConn(conn, readReleaseCh)
		delayedMu.Lock()
		delayedConn = wrapped
		delayedMu.Unlock()
		dialedOnce.Do(func() { close(dialedCh) })
		return wrapped, nil
	}
	proxy, err := newApplicationProxy(target, dialFn, nil, nil)
	if err != nil {
		t.Fatal("delayed-read proxy construction failed")
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest("GET", "http://edge.example"+drPath, nil).WithContext(reqCtx)
	go func() {
		defer close(proxyDone)
		proxy.ServeHTTP(recorder, request)
	}()
	var stages []drStage
	record := func(stage string, status *int, exact *bool) drStage {
		validity, pending := controlNet.validity()
		targetMu.Lock()
		validity.TargetReceivedCompleteGET = targetReceived
		validity.TargetWroteComplete200 = targetResponded
		targetMu.Unlock()
		var readSuccess, readHeld, readReleased, writeReturned bool
		var writeClass string
		if conn := delayed(); conn != nil {
			readSuccess, readHeld, readReleased, writeReturned, writeClass = conn.snapshot()
		}
		active := false
		select {
		case <-controlServeDone:
		default:
			select {
			case <-peerServeDone:
			default:
				active = true
			}
		}
		s := drStage{
			Stage:                        stage,
			Validity:                     validity,
			ProxyContext:                 drContextState(reqCtx),
			SessionActive:                active,
			WritePendingAtEOF:            pending,
			ResponseReadSuccessHeld:      readSuccess,
			ReadDeliveryHeld:             readHeld,
			ReadDeliveryReleased:         readReleased,
			WriteReturnObserved:          writeReturned,
			WriteReturnClass:             writeClass,
			WriteReturnBeforeReadRelease: writeReturned && !readReleased,
		}
		if status != nil {
			s.HTTPStatus = *status
		}
		if exact != nil {
			s.ExactBodyMatch = *exact
		}
		stages = append(stages, s)
		return s
	}
	inconclusive := func(stage string) {
		record("inconclusive_"+stage, nil, nil)
		t.Fatalf("delayed-read regression inconclusive at %s: %+v", stage, stages)
	}
	waitChannel := func(ch <-chan struct{}, stage string) {
		select {
		case <-ch:
		case <-time.After(5 * time.Second):
			inconclusive(stage)
		}
	}
	waitChannel(dialedCh, "dialed_connection")
	conn := delayed()
	if conn == nil {
		inconclusive("delayed_connection_missing")
	}
	waitChannel(controlNet.writeReturnHeldCh, "request_write_return_held")
	waitChannel(targetRequestCh, "target_received_request")
	waitChannel(targetResponseCh, "target_wrote_response")
	waitChannel(controlNet.eofFrameCh, "eof_frame_parsed")
	waitChannel(controlNet.postEOFReadBoundaryCh, "eof_processed_next_read_boundary")
	waitChannel(conn.readHeldCh, "response_read_held_before_delivery")
	window := record("read_held_after_eof_processed", nil, nil)
	v := window.Validity
	if !(v.RequestDataFrameParsed && v.RequestDataConnMatches && v.RequestDataCompleteGET && v.PhysicalWriteSuccess && v.RequestWriteReturnHeld) {
		inconclusive("request_frame_validity")
	}
	if !(v.EOFFrameParsed && v.EOFFrameConnMatches && v.EOFProcessedNextReadBoundary) {
		inconclusive("eof_validity")
	}
	if !(v.TargetReceivedCompleteGET && v.TargetWroteComplete200 && v.ResponseDataObserved && v.ResponseBodyObserved) {
		inconclusive("response_validity")
	}
	if !window.ResponseReadSuccessHeld || !window.ReadDeliveryHeld || window.ReadDeliveryReleased {
		inconclusive("response_read_hold_validity")
	}
	if !window.WritePendingAtEOF {
		inconclusive("write_return_not_pending_at_eof")
	}
	if window.ProxyContext != "active" || !window.SessionActive {
		t.Fatalf("delayed-read regression proxy or session not active at ordering point: %+v", stages)
	}
	controlNet.releaseRequestWriteReturn()
	waitChannel(conn.writeReturnedCh, "write_return_observed_before_read_release")
	writeStage := record("write_return_observed_before_read_release", nil, nil)
	if !writeStage.WriteReturnObserved || !writeStage.ReadDeliveryHeld || writeStage.ReadDeliveryReleased || !writeStage.WriteReturnBeforeReadRelease {
		inconclusive("write_return_boundary_validity")
	}
	conn.markReadReleased()
	releaseRead()
	select {
	case <-proxyDone:
	case <-time.After(5 * time.Second):
		inconclusive("proxy_not_finished_after_read_release")
	}
	resultResponse := recorder.Result()
	responseBody, _ := io.ReadAll(resultResponse.Body)
	httpStatus := resultResponse.StatusCode
	exactBody := string(responseBody) == drBody
	final := record("completed", &httpStatus, &exactBody)
	if final.HTTPStatus != http.StatusOK || !final.ExactBodyMatch {
		t.Fatalf("fixed WSS delayed read delivery produced httpStatus=%d exactBodyMatch=%v stages=%+v", final.HTTPStatus, final.ExactBodyMatch, stages)
	}
	if final.WriteReturnClass != "none" {
		t.Fatalf("completed frame write returned class=%s stages=%+v", final.WriteReturnClass, stages)
	}
}
