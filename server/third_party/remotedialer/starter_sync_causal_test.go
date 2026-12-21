package remotedialer

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestSyncSnapshotBeforeNewWSSStream(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(release) }) }
	defer finish()
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(entered)
		select {
		case <-release:
			io.WriteString(w, "complete-response-after-delayed-sync")
		case <-r.Context().Done():
		}
	}))
	defer func() { finish(); target.Close() }()
	h := startBoundedHarness(t, strings.TrimPrefix(target.URL, "http://"))
	oldIDs := h.agent.activeConnectionIDs()
	if len(oldIDs) != 0 {
		t.Fatal("inconclusive: client snapshot was not empty before CONNECT")
	}
	frame := newSyncConnectionsMessage(0, oldIDs).Bytes()
	type response struct {
		status int
		body   string
		err    error
	}
	done := make(chan response, 1)
	go func() {
		r, err := h.client.Get(target.URL)
		if err != nil {
			done <- response{err: err}
			return
		}
		defer r.Body.Close()
		body, err := io.ReadAll(r.Body)
		done <- response{status: r.StatusCode, body: string(body), err: err}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("inconclusive: target did not receive real WSS GET")
	}
	conn := <-h.connections
	if conn.ctx.Err() != nil || len(h.agent.activeConnectionIDs()) != 1 {
		t.Fatal("inconclusive: newer stream not live on both sides")
	}
	// Dispatch the exact legally delayed client frame through the real decoder
	// and Session handler. All HTTP/DATA traffic uses the actual WSS fixture.
	if err := h.serverSession.serveMessage(context.Background(), bytes.NewReader(frame)); err != nil {
		t.Fatal("inconclusive: valid Sync frame refused")
	}
	class := connectionFailureClass(conn.Err())
	finish()
	select {
	case r := <-done:
		t.Logf("targetGET=true clientSnapshotBeforeCONNECT=true newerStreamLiveBeforeSync=true postSyncClass=%s status=%d exactBody=%t", class, r.status, r.body == "complete-response-after-delayed-sync")
		if r.err != nil || r.status != 200 || r.body != "complete-response-after-delayed-sync" {
			t.Fatal("legally delayed Sync removed a newer real WSS HTTP stream")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("response did not finish after release")
	}
}

// This variant delivers the captured frame over the real shared WSS writer and
// waits for receiver application before releasing the newer target response.
func TestSyncDelayedSnapshotDeliveredOverWSS(t *testing.T) {
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	finish := func() { once.Do(func() { close(release) }) }
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/warm" {
			io.WriteString(w, "warm")
			return
		}
		close(entered)
		select {
		case <-release:
			io.WriteString(w, "new-stream-complete")
		case <-r.Context().Done():
		}
	}))
	defer func() { finish(); target.Close() }()
	h := startBoundedHarness(t, strings.TrimPrefix(target.URL, "http://"))
	warm, err := h.client.Get(target.URL + "/warm")
	if err != nil {
		t.Fatal(err)
	}
	_, err = io.Copy(io.Discard, warm.Body)
	warm.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	<-h.connections
	waitUntil(t, func() bool {
		return len(h.agent.activeConnectionIDs()) == 0 && len(h.serverSession.activeConnectionIDs()) == 0
	})
	watermark, ids := h.agent.connectionSnapshot()
	if watermark == 0 || len(ids) != 0 {
		t.Fatal("missing retained watermark after actual CONNECT/EOF")
	}
	frame := newSyncConnectionsMessage(watermark, ids)
	type result struct {
		status int
		body   string
		err    error
	}
	done := make(chan result, 1)
	go func() {
		r, e := h.client.Get(target.URL + "/held")
		if e != nil {
			done <- result{err: e}
			return
		}
		defer r.Body.Close()
		b, e := io.ReadAll(r.Body)
		done <- result{r.StatusCode, string(b), e}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("real target GET missing")
	}
	conn := <-h.connections
	if conn.connID <= watermark {
		t.Fatal("newer CONNECT did not advance")
	}
	if _, err := h.agent.writeMessage(time.Now().Add(time.Second), frame); err != nil {
		t.Fatal(err)
	}
	waitUntil(t, func() bool {
		h.serverSession.RLock()
		defer h.serverSession.RUnlock()
		return h.serverSession.lastSyncConnID == watermark
	})
	if conn.ctx.Err() != nil {
		t.Fatal("socket-delivered old snapshot canceled newer stream")
	}
	finish()
	select {
	case r := <-done:
		if r.err != nil || r.status != 200 || r.body != "new-stream-complete" {
			t.Fatal("socket Sync broke HTTP response")
		}
	case <-time.After(5 * time.Second):
		t.Fatal("response did not finish")
	}
}

func causalTestSession(t *testing.T, ids ...int64) *Session {
	t.Helper()
	s := newSession(1, "causal-sync-test", nil)
	t.Cleanup(func() {
		s.cancel()
		for _, c := range s.conns {
			c.doTunnelClose(ErrClosed)
		}
	})
	for _, id := range ids {
		if _, err := s.addConnection(id, "tcp", "target", false); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

func TestSyncWatermarkAtomicValidationAndCleanup(t *testing.T) {
	for _, tc := range []struct {
		name      string
		watermark int64
		ids       []int64
		payload   []byte
	}{
		{name: "negative", watermark: -1},
		{name: "future", watermark: 9},
		{name: "id-above-watermark", watermark: 2, ids: []int64{3}},
		{name: "duplicate", watermark: 4, ids: []int64{2, 2}},
		{name: "unsorted", watermark: 4, ids: []int64{4, 2}},
		{name: "zero-id", watermark: 4, ids: []int64{0}},
		{name: "truncated", watermark: 4, payload: []byte{1}},
		{name: "overflow-id", watermark: 4, ids: []int64{-1}},
		{name: "too-many", watermark: 4, payload: make([]byte, 8*MaxSessionStreams+8)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := causalTestSession(t, 2, 4)
			payload := tc.payload
			if payload == nil {
				payload = encodeConnectionIDs(tc.ids)
			}
			frame := newSyncConnectionsMessage(tc.watermark, nil)
			frame.bytes = payload
			if err := s.serveMessage(context.Background(), bytes.NewReader(frame.Bytes())); err == nil {
				t.Fatal("invalid snapshot accepted")
			}
			if len(s.activeConnectionIDs()) != 2 || s.lastSyncConnID != 0 {
				t.Fatal("invalid snapshot partially changed session")
			}
			for _, c := range s.conns {
				if c.ctx.Err() != nil {
					t.Fatal("invalid snapshot canceled stream")
				}
			}
		})
	}
	s := causalTestSession(t, 2, 4, 6)
	old, sibling, newer := s.getConnection(2), s.getConnection(4), s.getConnection(6)
	if err := s.syncConnections(4, bytes.NewReader(encodeConnectionIDs([]int64{4}))); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(old.Err(), errCloseSyncConnections) || sibling.ctx.Err() != nil || newer.ctx.Err() != nil {
		t.Fatal("causal removal or sibling isolation failed")
	}
	if err := s.syncConnections(2, bytes.NewReader(nil)); !errors.Is(err, ErrProtocol) {
		t.Fatal("regressing snapshot accepted")
	}
	if len(s.activeConnectionIDs()) != 2 {
		t.Fatal("regressing snapshot removed a stream")
	}
	// The same watermark may legitimately report a later closure.
	if err := s.syncConnections(4, bytes.NewReader(nil)); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(sibling.Err(), errCloseSyncConnections) || newer.ctx.Err() != nil {
		t.Fatal("equal watermark did not reconcile old closure")
	}
	if err := s.syncConnections(6, bytes.NewReader(nil)); err != nil {
		t.Fatal(err)
	}
	watermark, ids := s.connectionSnapshot()
	if watermark != 6 || len(ids) != 0 {
		t.Fatal("empty snapshot lost causal watermark")
	}
}

func TestSyncAdmissionAndDirection(t *testing.T) {
	s := causalTestSession(t)
	if watermark, ids := s.connectionSnapshot(); watermark != 0 || len(ids) != 0 {
		t.Fatal("allocator sentinel leaked into watermark")
	}
	if err := s.syncConnections(0, bytes.NewReader(nil)); err != nil {
		t.Fatal(err)
	}
	for i := int64(2); i < int64(MaxSessionStreams+2); i++ {
		if _, e := s.addConnection(i, "tcp", "target", false); e != nil {
			t.Fatal(e)
		}
	}
	if _, err := s.addConnection(100, "tcp", "target", false); !errors.Is(err, ErrStreamLimit) {
		t.Fatal("failed admission not exercised")
	}
	if watermark, _ := s.connectionSnapshot(); watermark != int64(MaxSessionStreams+1) {
		t.Fatal("failed admission advanced watermark")
	}
	s.removeConnection(2).doTunnelClose(io.EOF)
	if _, err := s.addConnection(101, "tcp", "target", false); err != nil {
		t.Fatal(err)
	}
	if err := s.syncConnections(100, bytes.NewReader(nil)); err != nil {
		t.Fatal(err)
	}
	if s.getConnection(101) == nil {
		t.Fatal("skipped ID removed newer stream")
	}
	s.client = true
	if err := s.syncConnections(101, bytes.NewReader(nil)); !errors.Is(err, ErrProtocol) {
		t.Fatal("Agent accepted reverse Sync")
	}
	if s.getConnection(101) == nil {
		t.Fatal("reverse Sync mutated Agent state")
	}
	s.client = false
	if err := s.sendSyncConnections(); !errors.Is(err, ErrProtocol) {
		t.Fatal("controller emitted reverse Sync")
	}
}
