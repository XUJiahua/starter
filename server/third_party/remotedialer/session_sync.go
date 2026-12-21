package remotedialer

import (
	"encoding/binary"
	"errors"
	"fmt"
	"sort"
	"time"
)

var errCloseSyncConnections = errors.New("sync from client")

// encodeConnectionIDs serializes a slice of connection IDs
func encodeConnectionIDs(ids []int64) []byte {
	payload := make([]byte, 0, 8*len(ids))
	for _, id := range ids {
		payload = binary.LittleEndian.AppendUint64(payload, uint64(id))
	}
	return payload
}

// decodeConnectionIDs deserializes a slice of connection IDs
func decodeConnectionIDs(payload []byte) ([]int64, error) {
	if len(payload)%8 != 0 || len(payload) > 8*MaxSessionStreams {
		return nil, fmt.Errorf("incorrect data format")
	}
	result := make([]int64, 0, len(payload)/8)
	for x := 0; x < len(payload); x += 8 {
		id := binary.LittleEndian.Uint64(payload[x : x+8])
		if id == 0 || id > uint64(1<<63-1) || len(result) > 0 && int64(id) <= result[len(result)-1] {
			return nil, ErrProtocol
		}
		result = append(result, int64(id))
	}
	return result, nil
}

func newSyncConnectionsMessage(watermark int64, connectionIDs []int64) *message {
	return &message{
		id:          nextid(),
		connID:      watermark,
		messageType: SyncConnections,
		bytes:       encodeConnectionIDs(connectionIDs),
	}
}

// sendSyncConnections sends a binary message of type SyncConnections, whose payload is a list of the active connection IDs for this session
func (s *Session) sendSyncConnections() error {
	// Only the client ping loop publishes Sync, serially through the FIFO writer.
	// Do not introduce concurrent producers: receiver watermarks cannot regress.
	if !s.client {
		return ErrProtocol
	}
	watermark, ids := s.connectionSnapshot()
	_, err := s.writeMessage(time.Now().Add(SyncConnectionsTimeout), newSyncConnectionsMessage(watermark, ids))
	return err
}

// compareAndCloseStaleConnections validates the complete snapshot before changing
// any stream. Connections admitted after the peer's snapshot are outside its scope.
func (s *Session) compareAndCloseStaleConnections(watermark int64, clientIDs []int64) error {
	s.Lock()
	defer s.Unlock()
	if s.client || watermark < s.lastSyncConnID || watermark < 0 || watermark > s.lastAdmittedConnID {
		return ErrProtocol
	}
	for i, id := range clientIDs {
		if id <= 0 || id > watermark || i > 0 && id <= clientIDs[i-1] {
			return ErrProtocol
		}
	}
	s.lastSyncConnID = watermark
	for id, conn := range s.conns {
		if id > watermark {
			continue
		}
		i := sort.Search(len(clientIDs), func(i int) bool { return clientIDs[i] >= id })
		if i == len(clientIDs) || clientIDs[i] != id {
			s.removeConnectionLocked(id)
			// No extra Error frame: the peer already removed this old connection.
			conn.doTunnelClose(errCloseSyncConnections)
		}
	}
	return nil
}
