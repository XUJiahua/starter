package remotedialer

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

// Observe the real TLS 101, not a preceding preflight or ResponseRecorder.
func TestControllerOwnedHandshakeHeaders(t *testing.T) {
	const ack = "X-Starter-Edge-Acknowledgment"
	broker := New(func(r *http.Request) (string, bool, error) {
		return "device.nonce", r.Header.Get("X-Test-Authorized") == "yes", nil
	}, DefaultErrorWriter)
	headers := http.Header{ack: []string{"server-nonce"}, ProtocolHeader: []string{"cannot-override-protocol"}}
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { broker.ServeHTTPWithHeaders(w, r, headers) }))
	defer server.Close()
	dialer := websocket.Dialer{TLSClientConfig: server.Client().Transport.(*http.Transport).TLSClientConfig}
	u := "wss" + strings.TrimPrefix(server.URL, "https")
	for _, authorized := range []bool{false, true} {
		h := http.Header{ProtocolHeader: []string{ProtocolVersion}, ack: []string{"forged-request-nonce"}}
		if authorized {
			h.Set("X-Test-Authorized", "yes")
		}
		conn, res, err := dialer.Dial(u, h)
		if !authorized {
			if err == nil || res == nil || res.StatusCode != 401 || res.Header.Get(ack) != "" {
				t.Fatal("unauthenticated handshake leaked or negotiated ACK")
			}
			res.Body.Close()
			continue
		}
		if err != nil {
			t.Fatal("authorized TLS handshake rejected")
		}
		if res.Header.Get(ack) != "server-nonce" || res.Header.Get(ProtocolHeader) != ProtocolVersion {
			t.Fatal("ACK did not originate at controller")
		}
		conn.Close()
	}
	if headers.Get(ProtocolHeader) != "cannot-override-protocol" {
		t.Fatal("caller headers mutated")
	}
}
