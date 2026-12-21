package remotedialer

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"

	"github.com/sirupsen/logrus"
)

// serveMessage accepts an incoming message from the underlying websocket connection and processes the request based on its messageType
func (s *Session) serveMessage(ctx context.Context, reader io.Reader) error {
	message, err := newServerMessage(reader)
	if err != nil {
		return err
	}

	if PrintTunnelData {
		logrus.Debug("REQUEST ", message)
	}

	switch message.messageType {
	case Connect:
		return s.clientConnect(ctx, message)
	case SyncConnections:
		return s.syncConnections(message.connID, message.body)
	case Data:
		return s.connectionData(message.connID, message.body)
	case Error:
		s.closeConnection(message.connID, message.Err())
	case WindowAck:
		if conn := s.getConnection(message.connID); conn != nil {
			return conn.window.acknowledge(binary.LittleEndian.Uint64(message.bytes))
		}
	default:
		return ErrProtocol
	}
	return nil
}
func (s *Session) clientConnect(ctx context.Context, message *message) error {
	if s.auth == nil || !s.auth(message.proto, message.address) {
		return ErrProtocol
	}
	conn, e := s.addConnection(message.connID, message.proto, message.address, true)
	if e != nil {
		return e
	}
	go clientDial(ctx, s.dialer, conn, message)
	return nil
}

// / addRemoteClient registers a new remote client, making it accessible for requests
func (s *Session) addRemoteClient(address string) error {
	if s.remoteClientKeys == nil {
		return nil
	}

	clientKey, sessionKey, err := parseAddress(address)
	if err != nil {
		return fmt.Errorf("invalid remote Session %s: %v", address, err)
	}
	s.addSessionKey(clientKey, sessionKey)

	if PrintTunnelData {
		logrus.Debugf("ADD REMOTE CLIENT %s, SESSION %d", address, s.sessionKey)
	}

	return nil
}

// / addRemoteClient removes a given client from a session
func (s *Session) removeRemoteClient(address string) error {
	clientKey, sessionKey, err := parseAddress(address)
	if err != nil {
		return fmt.Errorf("invalid remote Session %s: %v", address, err)
	}
	s.removeSessionKey(clientKey, sessionKey)

	if PrintTunnelData {
		logrus.Debugf("REMOVE REMOTE CLIENT %s, SESSION %d", address, s.sessionKey)
	}

	return nil
}

// syncConnections closes any session connection that is not present in the IDs received from the client
func (s *Session) syncConnections(watermark int64, r io.Reader) error {
	payload, err := readControl(r, 8*MaxSessionStreams)
	if err != nil {
		return fmt.Errorf("reading message body: %w", err)
	}
	clientActiveConnections, err := decodeConnectionIDs(payload)
	if err != nil {
		return fmt.Errorf("decoding sync connections payload: %w", err)
	}

	return s.compareAndCloseStaleConnections(watermark, clientActiveConnections)
}

// closeConnection removes a connection for a given ID from the session, sending an error message to communicate the closing to the other end.
// If an error is not provided, io.EOF will be used instead.
func (s *Session) closeConnection(connID int64, err error) {
	if conn := s.removeConnection(connID); conn != nil {
		conn.doTunnelClose(err)
	}
}

// connectionData process incoming data from connection by reading the body into an internal readBuffer
func (s *Session) connectionData(id int64, body io.Reader) error {
	conn := s.getConnection(id)
	if conn == nil {
		if _, e := readDataFrame(body); e != nil {
			return e
		}
		return s.tryControl(newErrorMessage(id, io.ErrClosedPipe))
	}
	if e := conn.OnData(body); e != nil {
		s.removeConnectionIfSame(id, conn)
		conn.doTunnelClose(e)
		if e == ErrFrameLimit || e == ErrProtocol {
			return e
		}
		return s.tryControl(newErrorMessage(id, e))
	}
	return nil
}

// pauseConnection activates backPressure for a given connection ID
func (s *Session) pauseConnection(connID int64) {
	if conn := s.getConnection(connID); conn != nil {
		conn.OnPause()
	}
}

// resumeConnection deactivates backPressure for a given connection ID
func (s *Session) resumeConnection(connID int64) {
	if conn := s.getConnection(connID); conn != nil {
		conn.OnResume()
	}
}
