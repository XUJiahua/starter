package tunnel

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
)

type recordedFrame struct {
	kind   int64
	connID int64
}

type recordingTLSConn struct {
	net.Conn
	mu   sync.Mutex
	data []byte
}

func (c *recordingTLSConn) Read(p []byte) (int, error) {
	n, err := c.Conn.Read(p)
	if n > 0 {
		c.mu.Lock()
		c.data = append(c.data, p[:n]...)
		c.mu.Unlock()
	}
	return n, err
}

func (c *recordingTLSConn) NetConn() net.Conn { return c.Conn }

func (c *recordingTLSConn) bytes() []byte {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]byte(nil), c.data...)
}

func recordedMessages(stream []byte) []recordedFrame {
	headerEnd := bytes.Index(stream, []byte("\r\n\r\n"))
	if headerEnd < 0 {
		return nil
	}
	data := stream[headerEnd+4:]
	var frames []recordedFrame
	for len(data) >= 2 {
		opcode := data[0] & 0x0f
		masked := data[1]&0x80 != 0
		length := int64(data[1] & 0x7f)
		offset := 2
		switch length {
		case 126:
			if len(data) < offset+2 {
				return frames
			}
			length = int64(binary.BigEndian.Uint16(data[offset : offset+2]))
			offset += 2
		case 127:
			if len(data) < offset+8 {
				return frames
			}
			length = int64(binary.BigEndian.Uint64(data[offset : offset+8]))
			offset += 8
		}
		if masked {
			if len(data) < offset+4 {
				return frames
			}
			offset += 4
		}
		if length < 0 || int64(len(data)-offset) < length {
			return frames
		}
		payload := data[offset : offset+int(length)]
		data = data[offset+int(length):]
		if opcode != 2 {
			continue
		}
		reader := bytes.NewReader(payload)
		id, err := binary.ReadVarint(reader)
		if err != nil || id <= 0 {
			continue
		}
		connID, err := binary.ReadVarint(reader)
		if err != nil || connID <= 0 {
			continue
		}
		kind, err := binary.ReadVarint(reader)
		if err != nil {
			continue
		}
		frames = append(frames, recordedFrame{kind: kind, connID: connID})
	}
	return frames
}

func waitRecordedMessages(t *testing.T, recorder *recordingTLSConn, condition func([]recordedFrame) bool) []recordedFrame {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for {
		frames := recordedMessages(recorder.bytes())
		if condition(frames) {
			return frames
		}
		if time.Now().After(deadline) {
			t.Fatalf("fixed WSS frame ordering condition not observed; frames=%v", frames)
		}
		time.Sleep(time.Millisecond)
	}
}

// Uses the existing fixed WSS consumer over a real TLS WebSocket connection. It
// observes the actual wire message sequence server->consumer: a Close's Error
// frame must be queued before a later CONNECT. This is queue/FIFO ordering, not
// a remote physical-socket close acknowledgement.
func TestFixedWSSCloseFramePrecedesLaterConnect(t *testing.T) {
	const clientKey = "fixed-wss-order-client"
	const target = "fixed-target:8443"
	broker := remotedialer.New(
		func(*http.Request) (string, bool, error) { return clientKey, true, nil },
		func(w http.ResponseWriter, _ *http.Request, status int, _ error) { http.Error(w, "rejected", status) },
	)
	server := httptest.NewTLSServer(broker)
	t.Cleanup(server.Close)
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	var (
		recorderMu sync.Mutex
		recorder   *recordingTLSConn
	)
	dialer := &websocket.Dialer{
		NetDialTLSContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			raw, err := (&net.Dialer{}).DialContext(ctx, network, address)
			if err != nil {
				return nil, err
			}
			tlsConn := tls.Client(raw, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots, ServerName: "example.com"})
			if err = tlsConn.HandshakeContext(ctx); err != nil {
				raw.Close()
				return nil, err
			}
			recorded := &recordingTLSConn{Conn: tlsConn}
			recorderMu.Lock()
			recorder = recorded
			recorderMu.Unlock()
			return recorded, nil
		},
		HandshakeTimeout: 2 * time.Second,
	}
	ws, response, err := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), http.Header{remotedialer.ProtocolHeader: []string{remotedialer.ProtocolVersion}})
	if err != nil {
		t.Fatal("fixed WSS fixture handshake failed")
	}
	if response != nil && response.Body != nil {
		response.Body.Close()
	}
	recorderMu.Lock()
	wire := recorder
	recorderMu.Unlock()
	if wire == nil {
		t.Fatal("WSS frame recorder was not installed")
	}
	var (
		localMu    sync.Mutex
		localPeers []net.Conn
	)
	localDialer := func(_ context.Context, network, address string) (net.Conn, error) {
		if network != "tcp" || address != target {
			return nil, errors.New("unexpected fixed WSS target")
		}
		local, peer := net.Pipe()
		localMu.Lock()
		localPeers = append(localPeers, peer)
		localMu.Unlock()
		return local, nil
	}
	agent := remotedialer.NewClientSessionWithDialer(func(proto, address string) bool {
		return proto == "tcp" && address == target
	}, ws, localDialer)
	agentRoot, cancelAgent := context.WithCancel(context.Background())
	agentDone := make(chan struct{})
	go func() {
		defer close(agentDone)
		_, _ = agent.Serve(agentRoot)
	}()
	t.Cleanup(func() {
		cancelAgent()
		agent.Close()
		_ = ws.Close()
		localMu.Lock()
		peers := append([]net.Conn(nil), localPeers...)
		localPeers = nil
		localMu.Unlock()
		for _, peer := range peers {
			_ = peer.Close()
		}
		select {
		case <-agentDone:
		case <-time.After(3 * time.Second):
			t.Error("fixed WSS consumer did not join")
		}
	})
	deadline := time.Now().Add(3 * time.Second)
	for !broker.HasSession(clientKey) {
		if time.Now().After(deadline) {
			t.Fatal("fixed WSS consumer did not register")
		}
		time.Sleep(time.Millisecond)
	}
	select {
	case <-agentDone:
		t.Fatal("fixed WSS consumer exited before first Dial")
	default:
	}
	control := broker.Dialer(clientKey)
	ctx, stop := context.WithTimeout(context.Background(), 5*time.Second)
	defer stop()

	// Negative control: two CONNECT frames can arrive without any interleaved
	// Error; the observer then sees Error only after the later CONNECT.
	first, err := control(ctx, "tcp", target)
	if err != nil {
		t.Fatalf("first Dial failed: %v", err)
	}
	later, err := control(ctx, "tcp", target)
	if err != nil {
		t.Fatalf("concurrent Dial failed: %v", err)
	}
	frames := waitRecordedMessages(t, wire, func(frames []recordedFrame) bool {
		connects := 0
		for _, frame := range frames {
			if frame.kind == 2 {
				connects++
			}
		}
		return connects >= 2
	})
	firstConnect := -1
	secondConnect := -1
	for index, frame := range frames {
		if frame.kind == 2 {
			if firstConnect < 0 {
				firstConnect = index
			} else if secondConnect < 0 {
				secondConnect = index
			}
		}
	}
	firstID := frames[firstConnect].connID
	if err = first.Close(); err != nil {
		t.Fatal("first Close failed")
	}
	frames = waitRecordedMessages(t, wire, func(frames []recordedFrame) bool {
		for _, frame := range frames {
			if frame.kind == 3 && frame.connID == firstID {
				return true
			}
		}
		return false
	})
	errorAfterNegative := -1
	for index, frame := range frames {
		if frame.kind == 3 && frame.connID == firstID {
			errorAfterNegative = index
			break
		}
	}
	if errorAfterNegative <= secondConnect {
		t.Fatalf("negative control did not distinguish frame order: error=%d secondConnect=%d frames=%v", errorAfterNegative, secondConnect, frames)
	}
	_ = later.Close()

	// Positive feedback: Close returns only after its Error frame is queued, so
	// the next CONNECT is ordered after that Error on the real WSS wire.
	closed, err := control(ctx, "tcp", target)
	if err != nil {
		t.Fatalf("closing Dial failed: %v", err)
	}
	frames = waitRecordedMessages(t, wire, func(frames []recordedFrame) bool {
		for _, frame := range frames {
			if frame.kind == 2 && frame.connID != frames[firstConnect].connID && frame.connID != frames[secondConnect].connID {
				return true
			}
		}
		return false
	})
	closedID := frames[len(frames)-1].connID
	if err = closed.Close(); err != nil {
		t.Fatal("closing stream Close failed")
	}
	next, err := control(ctx, "tcp", target)
	if err != nil {
		t.Fatalf("later Dial failed: %v", err)
	}
	defer next.Close()
	frames = waitRecordedMessages(t, wire, func(frames []recordedFrame) bool {
		errorSeen, nextSeen := false, false
		for _, frame := range frames {
			if frame.kind == 3 && frame.connID == closedID {
				errorSeen = true
			}
			if frame.kind == 2 && frame.connID != frames[firstConnect].connID && frame.connID != frames[secondConnect].connID && frame.connID != closedID {
				nextSeen = true
			}
		}
		return errorSeen && nextSeen
	})
	errorIndex, nextIndex := -1, -1
	for index, frame := range frames {
		if errorIndex < 0 && frame.kind == 3 && frame.connID == closedID {
			errorIndex = index
		}
		if nextIndex < 0 && frame.kind == 2 && frame.connID != frames[firstConnect].connID && frame.connID != frames[secondConnect].connID && frame.connID != closedID {
			nextIndex = index
		}
	}
	if errorIndex < 0 || nextIndex < 0 || errorIndex > nextIndex {
		t.Fatalf("Close Error frame was not ordered before later CONNECT: error=%d connect=%d frames=%v", errorIndex, nextIndex, frames)
	}
}
