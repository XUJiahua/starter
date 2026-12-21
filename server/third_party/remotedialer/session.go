package remotedialer

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
	"github.com/sirupsen/logrus"
)

type Session struct {
	ctx                context.Context
	cancel             context.CancelFunc
	closeOnce          sync.Once
	lifecycleMu        sync.Mutex
	serving            atomic.Bool
	closed             bool
	lastAdmittedConnID int64
	lastSyncConnID     int64
	connectGate        chan struct{}
	sync.RWMutex

	nextConnID       int64
	clientKey        string
	sessionKey       int64
	conn             wsConn
	conns            map[int64]*connection
	remoteClientKeys map[string]map[int]bool
	auth             ConnectAuthorizer
	pingCancel       context.CancelFunc
	pingWait         sync.WaitGroup
	pipeWait         sync.WaitGroup
	rootCallback     *ownedCallback
	dialer           Dialer
	client           bool
}

// Use this defined type so we can share context between remotedialer and its clients
type ContextKey struct{}

var ContextKeyCaller = ContextKey{}

func ValueFromContext(ctx context.Context) string {
	v := ctx.Value(ContextKeyCaller)
	if v == nil {
		return ""
	}
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// PrintTunnelData is retained for source compatibility and is never enabled by
// the environment. Starter exposes no payload logging setting.
var PrintTunnelData bool

func NewClientSession(auth ConnectAuthorizer, conn *websocket.Conn) *Session {
	return NewClientSessionWithDialer(auth, conn, nil)
}

func NewClientSessionWithDialer(auth ConnectAuthorizer, conn *websocket.Conn, dialer Dialer) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	return &Session{ctx: ctx, cancel: cancel,
		connectGate: make(chan struct{}, 1),
		clientKey:   "client",
		conn:        newWSConn(conn),
		conns:       map[int64]*connection{},
		auth:        auth,
		client:      true,
		dialer:      dialer,
	}
}

func newSession(sessionKey int64, clientKey string, conn wsConn) *Session {
	ctx, cancel := context.WithCancel(context.Background())
	return &Session{ctx: ctx, cancel: cancel,
		connectGate:      make(chan struct{}, 1),
		nextConnID:       1,
		clientKey:        clientKey,
		sessionKey:       sessionKey,
		conn:             conn,
		conns:            map[int64]*connection{},
		remoteClientKeys: map[string]map[int]bool{},
	}
}

// Admission checks precede receive-ring allocation. This profile has no peers.
func (s *Session) addConnection(id int64, proto, address string, remote bool) (*connection, error) {
	s.Lock()
	defer s.Unlock()
	if s.closed || s.ctx.Err() != nil {
		return nil, ErrClosed
	}
	if id <= 0 || s.conns[id] != nil || remote && id <= s.lastAdmittedConnID {
		return nil, ErrProtocol
	}
	if len(s.conns) >= MaxSessionStreams {
		return nil, ErrStreamLimit
	}
	conn := newConnection(id, s, proto, address)
	s.conns[id] = conn
	// Retained after removal: an empty snapshot still describes known old IDs.
	if id > s.lastAdmittedConnID {
		s.lastAdmittedConnID = id
	}
	if remote {
		// Admission and Close share this lock: no Add can race a zero-count Wait.
		s.pipeWait.Add(1)
	}
	return conn, nil
}
func (s *Session) removeConnectionIfSame(id int64, conn *connection) bool {
	s.Lock()
	defer s.Unlock()
	if s.conns[id] != conn {
		return false
	}
	delete(s.conns, id)
	return true
}

// removeConnection safely removes a connection by ID, returning the connection object
func (s *Session) removeConnection(connID int64) *connection {
	s.Lock()
	defer s.Unlock()

	conn := s.removeConnectionLocked(connID)
	if PrintTunnelData {
		defer logrus.Debugf("CONNECTIONS %d %d", s.sessionKey, len(s.conns))
	}
	return conn
}

// removeConnectionLocked removes a given connection from the session.
// The session lock must be held by the caller when calling this method
func (s *Session) removeConnectionLocked(connID int64) *connection {
	conn := s.conns[connID]
	delete(s.conns, connID)
	return conn
}

// getConnection retrieves a connection by ID
func (s *Session) getConnection(connID int64) *connection {
	s.RLock()
	defer s.RUnlock()

	return s.conns[connID]
}

// activeConnectionIDs returns an ordered list of IDs for the currently active connections
func (s *Session) activeConnectionIDs() []int64 {
	_, ids := s.connectionSnapshot()
	return ids
}

// connectionSnapshot captures the causal watermark and its active set atomically.
func (s *Session) connectionSnapshot() (int64, []int64) {
	s.RLock()
	defer s.RUnlock()

	res := make([]int64, 0, len(s.conns))
	for id := range s.conns {
		res = append(res, id)
	}
	sort.Slice(res, func(i, j int) bool { return res[i] < res[j] })
	return s.lastAdmittedConnID, res
}

// addSessionKey registers a new session key for a given client key
func (s *Session) addSessionKey(clientKey string, sessionKey int) {
	s.Lock()
	defer s.Unlock()

	keys := s.remoteClientKeys[clientKey]
	if keys == nil {
		keys = map[int]bool{}
		s.remoteClientKeys[clientKey] = keys
	}
	keys[sessionKey] = true
}

// removeSessionKey removes a specific session key for a client key
func (s *Session) removeSessionKey(clientKey string, sessionKey int) {
	s.Lock()
	defer s.Unlock()

	keys := s.remoteClientKeys[clientKey]
	delete(keys, sessionKey)
	if len(keys) == 0 {
		delete(s.remoteClientKeys, clientKey)
	}
}

// getSessionKeys retrieves all session keys for a given client key
func (s *Session) getSessionKeys(clientKey string) map[int]bool {
	s.RLock()
	defer s.RUnlock()
	return s.remoteClientKeys[clientKey]
}

func (s *Session) startPings(rootCtx context.Context) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.ctx.Err() != nil || rootCtx.Err() != nil {
		return
	}
	ctx, cancel := context.WithCancel(rootCtx)
	s.pingCancel = cancel
	s.pingWait.Add(1)

	go func() {
		defer s.pingWait.Done()

		t := time.NewTicker(PingWriteInterval)
		defer t.Stop()

		syncConnections := time.NewTicker(SyncConnectionsInterval)
		defer syncConnections.Stop()

		for {
			select {
			case <-ctx.Done():
				return
			case <-syncConnections.C:
				if err := s.sendSyncConnections(); err != nil {
					s.conn.Abort()
					return
				}
			case <-t.C:
				if err := s.sendPing(); err != nil {
					s.conn.Abort()
					return
				}
				s := ValueFromContext(ctx)
				if s == "" {
					s = "<unknown context>"
				}
				logrus.Tracef("[%s] Wrote ping", s)
			}
		}
	}()
}

// sendPing sends a Ping control message to the peer
func (s *Session) sendPing() error {
	return s.conn.WriteControl(websocket.PingMessage, time.Now().Add(PingWaitDuration), []byte(""))
}

func (s *Session) stopPings() {
	s.lifecycleMu.Lock()
	if s.pingCancel != nil {
		s.pingCancel()
	}
	s.lifecycleMu.Unlock()
	s.pingWait.Wait()
}
func (s *Session) Serve(ctx context.Context) (int, error) {
	if !s.serving.CompareAndSwap(false, true) {
		return 400, ErrProtocol
	}
	defer s.Close()
	s.lifecycleMu.Lock()
	if s.ctx.Err() != nil {
		s.lifecycleMu.Unlock()
		return 400, ErrClosed
	}
	owner := &ownedCallback{done: make(chan struct{})}
	owner.stop = context.AfterFunc(ctx, func() { defer close(owner.done); s.conn.Abort() })
	s.rootCallback = owner
	s.lifecycleMu.Unlock()
	defer owner.join()
	if s.client {
		s.startPings(ctx)
	}
	for {
		kind, reader, e := s.conn.NextReader()
		if e != nil {
			return 400, e
		}
		if kind != websocket.BinaryMessage {
			return 400, errWrongMessageType
		}
		if e = s.serveMessage(ctx, reader); e != nil {
			return 400, e
		}
	}
}

func defaultDeadline() time.Time {
	return time.Now().Add(time.Minute)
}

func parseAddress(address string) (string, int, error) {
	parts := strings.SplitN(address, "/", 2)
	if len(parts) != 2 {
		return "", 0, errors.New("not / separated")
	}
	v, err := strconv.Atoi(parts[1])
	return parts[0], v, err
}

type connResult struct {
	conn net.Conn
	err  error
}

func (s *Session) Dial(ctx context.Context, proto, address string) (net.Conn, error) {
	return s.serverConnectContext(ctx, proto, address)
}

func (s *Session) serverConnectContext(ctx context.Context, proto, address string) (net.Conn, error) {
	// The peer requires increasing CONNECT IDs. Allocation and submission are
	// one sequence even when already-admitted callers Dial concurrently. This
	// gate has no worker and never participates in the shared receive loop.
	select {
	case <-ctx.Done():
		return nil, snapshotFailure(ctx.Err(), "connect_submit", s, nil)
	case <-s.ctx.Done():
		return nil, ErrClosed
	case s.connectGate <- struct{}{}:
	}
	defer func() { <-s.connectGate }()
	if e := ctx.Err(); e != nil {
		return nil, snapshotFailure(e, "connect_submit", s, nil)
	}
	if s.ctx.Err() != nil {
		return nil, ErrClosed
	}
	id := atomic.AddInt64(&s.nextConnID, 1)
	conn, e := s.addConnection(id, proto, address, false)
	if e != nil {
		return nil, e
	}
	msg := newConnect(id, proto, address)
	if len(msg.bytes) > 266 {
		conn.Close()
		return nil, ErrFrameLimit
	}
	deadline, _ := ctx.Deadline()
	if e = s.conn.WriteMessageContext(ctx, websocket.BinaryMessage, deadline, msg.Bytes()); e != nil {
		failure := snapshotFailure(e, "connect_submit", s, conn)
		conn.Close()
		return nil, failure
	}
	return conn, nil
}
func (s *Session) writeData(ctx context.Context, deadline time.Time, msg *message) error {
	if msg.messageType != Data || len(msg.bytes) > MaxDataPayload {
		return ErrFrameLimit
	}
	return s.conn.WriteMessageContext(ctx, websocket.BinaryMessage, deadline, msg.Bytes())
}
func (s *Session) tryControl(msg *message) error {
	if len(msg.bytes) > MaxControlPayload {
		return ErrFrameLimit
	}
	return s.conn.TryMessage(s.ctx, func() ([]byte, error) { return msg.Bytes(), nil })
}

func (s *Session) writeMessage(deadline time.Time, message *message) (int, error) {
	if PrintTunnelData {
		logrus.Debug("WRITE ", message)
	}
	return message.WriteTo(deadline, s.conn)
}

func (s *Session) Close() {
	s.closeOnce.Do(func() {
		s.Lock()
		s.closed = true
		conns := s.conns
		s.conns = map[int64]*connection{}
		s.Unlock()
		s.cancel()
		s.conn.Abort()
		s.stopPings()
		s.lifecycleMu.Lock()
		root := s.rootCallback
		s.lifecycleMu.Unlock()
		if root != nil {
			root.join()
		}
		for _, conn := range conns {
			conn.doTunnelClose(ErrClosed)
		}
		// Includes workers whose stream has already left the connection map.
		// clientDial calls connection.Close only, so this cannot join itself.
		s.pipeWait.Wait()
		_ = s.conn.Close()
	})
}

func (s *Session) sessionAdded(clientKey string, sessionKey int64) {
	client := fmt.Sprintf("%s/%d", clientKey, sessionKey)
	_, err := s.writeMessage(time.Time{}, newAddClient(client))
	if err != nil {
		s.conn.Close()
	}
}

func (s *Session) sessionRemoved(clientKey string, sessionKey int64) {
	client := fmt.Sprintf("%s/%d", clientKey, sessionKey)
	_, err := s.writeMessage(time.Time{}, newRemoveClient(client))
	if err != nil {
		s.conn.Close()
	}
}

// ownedCallback is joined only by Serve/Close, never from its own callback.
// Multiple lifecycle callers may stop/join concurrently without double-closing.
type ownedCallback struct {
	stop func() bool
	done chan struct{}
	once sync.Once
}

func (c *ownedCallback) join() {
	c.once.Do(func() {
		if c.stop() {
			close(c.done)
		}
	})
	<-c.done
}
