package remotedialer

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"
)

type controlFrameOrder struct {
	kind   messageType
	connID int64
	id     int64
}

type controlFrameOrderObservation struct {
	wsConn
	mu     sync.Mutex
	frames []controlFrameOrder
}

func (w *controlFrameOrderObservation) NextReader() (int, io.Reader, error) {
	kind, reader, err := w.wsConn.NextReader()
	if err != nil {
		return kind, reader, err
	}
	data, err := io.ReadAll(io.LimitReader(reader, MaxFramePayload+1))
	if err != nil {
		return kind, nil, err
	}
	if len(data) > MaxFramePayload {
		return kind, nil, ErrFrameLimit
	}
	if message, parseErr := newServerMessage(bytes.NewReader(data)); parseErr == nil {
		w.mu.Lock()
		w.frames = append(w.frames, controlFrameOrder{kind: message.messageType, connID: message.connID, id: message.id})
		w.mu.Unlock()
	}
	return kind, bytes.NewReader(data), nil
}

func (w *controlFrameOrderObservation) snapshot() []controlFrameOrder {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]controlFrameOrder(nil), w.frames...)
}

// This observes the existing fixed-WSS consumer's inbound frame order. It proves
// queue ordering (Close's Error frame is enqueued before the later CONNECT), not
// a remote physical-socket close acknowledgement.
func TestStarterActualWSSCloseFramePrecedesLaterConnect(t *testing.T) {
	broker, server, dialer := testBroker(t)
	headers := http.Header{ProtocolHeader: []string{ProtocolVersion}}
	ws, response, err := dialer.Dial("wss"+strings.TrimPrefix(server.URL, "https"), headers)
	if err != nil {
		t.Fatal("WSS fixture handshake failed")
	}
	if response != nil && response.Body != nil {
		response.Body.Close()
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	var (
		targetMu    sync.Mutex
		targetConns []net.Conn
	)
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			targetMu.Lock()
			targetConns = append(targetConns, conn)
			targetMu.Unlock()
		}
	}()
	address := listener.Addr().String()
	agent := NewClientSessionWithDialer(func(proto, peer string) bool {
		return proto == "tcp" && peer == address
	}, ws, (&net.Dialer{}).DialContext)
	observed := &controlFrameOrderObservation{wsConn: agent.conn}
	agent.conn = observed
	root, cancel := context.WithCancel(context.Background())
	agentDone := make(chan struct{})
	go func() {
		defer close(agentDone)
		_, _ = agent.Serve(root)
	}()
	t.Cleanup(func() {
		cancel()
		agent.Close()
		_ = listener.Close()
		targetMu.Lock()
		conns := append([]net.Conn(nil), targetConns...)
		targetConns = nil
		targetMu.Unlock()
		for _, conn := range conns {
			_ = conn.Close()
		}
		if response != nil && response.Body != nil {
			_ = response.Body.Close()
		}
		select {
		case <-agentDone:
		case <-time.After(3 * time.Second):
			t.Error("owned fixed WSS consumer did not join")
		}
	})
	waitUntil(t, func() bool { return broker.HasSession("bounded-test") })
	broker.sessions.Lock()
	sender := broker.sessions.clients["bounded-test"][0]
	broker.sessions.Unlock()
	ctx, stop := context.WithTimeout(root, 3*time.Second)
	defer stop()
	first, err := sender.Dial(ctx, "tcp", address)
	if err != nil {
		t.Fatal("first legal Dial failed")
	}
	firstID := first.(*connection).connID
	waitUntil(t, func() bool { return agent.getConnection(firstID) != nil })
	if err = first.Close(); err != nil {
		t.Fatal("first stream close failed")
	}
	second, err := sender.Dial(ctx, "tcp", address)
	if err != nil {
		t.Fatal("second legal Dial failed")
	}
	defer second.Close()
	secondID := second.(*connection).connID
	waitUntil(t, func() bool {
		seenError, seenConnect := false, false
		for _, frame := range observed.snapshot() {
			if frame.kind == Error && frame.connID == firstID {
				seenError = true
			}
			if frame.kind == Connect && frame.connID == secondID {
				seenConnect = true
			}
		}
		return seenError && seenConnect
	})
	frames := observed.snapshot()
	errorIndex, connectIndex := -1, -1
	for index, frame := range frames {
		if errorIndex < 0 && frame.kind == Error && frame.connID == firstID {
			errorIndex = index
		}
		if connectIndex < 0 && frame.kind == Connect && frame.connID == secondID {
			connectIndex = index
		}
	}
	if errorIndex < 0 || connectIndex < 0 || errorIndex > connectIndex {
		t.Fatalf("actual WSS Close Error frame was not queued before later CONNECT: errorIndex=%d connectIndex=%d frames=%v", errorIndex, connectIndex, frames)
	}
}
