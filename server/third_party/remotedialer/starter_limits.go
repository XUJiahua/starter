package remotedialer

import (
	"errors"
	"net"
	"time"
)

// Starter's finite protocol profile. Both distributed endpoints must negotiate
// this version; this fork does not silently interoperate with old/HA peers.
const (
	ProtocolHeader    = "X-Starter-Tunnel-Protocol"
	ProtocolVersion   = "2"
	MaxSessionStreams = 8
	MaxDataPayload    = 16 << 10
	MaxFramePayload   = MaxDataPayload + 40
	ReceiveWindow     = 128 << 10
	MaxControlPayload = 512
	MaxWriteQueue     = 32
	FrameTimeout      = 5 * time.Second
	WriteTimeout      = 5 * time.Second
)

var (
	ErrProtocol    = errors.New("unsupported tunnel protocol")
	ErrFrameLimit  = errors.New("tunnel frame limit exceeded")
	ErrBufferLimit = errors.New("tunnel receive window exceeded")
	ErrQueueLimit  = errors.New("tunnel control queue capacity exceeded")
	ErrStreamLimit = errors.New("tunnel stream capacity exceeded")
	ErrClosed      = errors.New("tunnel closed")
	ErrCredit      = errors.New("invalid tunnel window acknowledgement")
)

// BoundSocket applies only to owned tunnel TCP endpoints, never process-global
// sysctls. On Linux the kernel doubles requested32KiB receive/8KiB send buffers; the transport
// budget reserves that accounted space. TLS wrappers retain normal verification.
func BoundSocket(conn net.Conn) error {
	for depth := 0; depth < 8; depth++ {
		if tcp, ok := conn.(*net.TCPConn); ok {
			if e := tcp.SetReadBuffer(32 << 10); e != nil {
				return e
			}
			return tcp.SetWriteBuffer(8 << 10)
		}
		inner, ok := conn.(interface{ NetConn() net.Conn })
		if !ok {
			return ErrProtocol
		}
		conn = inner.NetConn()
	}
	return ErrProtocol
}
