package edge

import (
	"crypto/tls"
	"net/http"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/egressproxy"
	"github.com/gorilla/websocket"
)

// Only the control WSS route changes. The original URL, Host, TLS identity,
// bearer, handshake deadline, hello/ack and local target dialer remain intact.
func tunnelDialer(cfg Config) (*websocket.Dialer, error) {
	proxy, err := egressproxy.Parse(cfg.TunnelProxy)
	if err != nil {
		return nil, ErrAgentConfig
	}
	d := &websocket.Dialer{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: testRootCAs}, HandshakeTimeout: 5 * time.Second, ReadBufferSize: 4096, WriteBufferSize: 4096}
	if proxy != nil {
		d.Proxy = http.ProxyURL(proxy)
	}
	return d, nil
}
