package edge

import (
	"crypto/tls"
	"crypto/x509"
	"net/http"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/egressproxy"
	"github.com/gorilla/websocket"
)

// Only the control WSS route changes. The original URL, Host, TLS identity,
// bearer, handshake deadline, hello/ack and local target dialer remain intact.
func tunnelDialer(cfg Config, roots *x509.CertPool) (*websocket.Dialer, error) {
	proxy, err := egressproxy.Parse(cfg.TunnelProxy)
	if err != nil {
		return nil, ErrAgentConfig
	}
	d := &websocket.Dialer{TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: roots}, HandshakeTimeout: 5 * time.Second, ReadBufferSize: 4096, WriteBufferSize: 4096}
	if proxy != nil {
		d.Proxy = http.ProxyURL(proxy)
	}
	return d, nil
}
