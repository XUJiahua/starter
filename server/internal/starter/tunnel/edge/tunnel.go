// Adapted from tunnel-mvp commit 405d6e542a67555f04196eacc0b1cab51480a813.
package edge

import (
	"context"
	"net"
	"net/http"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/gorilla/websocket"
	"github.com/rancher/remotedialer"
)

type handshakeFailure struct {
	status int
	cause  error
}

func (e *handshakeFailure) Error() string { return "tunnel handshake rejected" }
func (e *handshakeFailure) Unwrap() error { return e.cause }

// connectTunnel owns shutdown ordering. The upstream convenience client calls
// Session.Close before its Serve goroutine has necessarily initialized pings,
// racing pingCancel/WaitGroup when cancellation follows a successful handshake.
func connectTunnel(ctx context.Context, target string, headers http.Header, dialer *websocket.Dialer, localDialer remotedialer.Dialer, onConnected func()) error {
	return connectTunnelWithHello(ctx, target, headers, dialer, localDialer, onConnected, nil)
}

type handshake struct {
	hello      agentmeta.Hello
	agentID    string
	generation int64
}

// Enforce the controller's scope before local DNS, ACL checks or TCP dial.
// Denying one stream does not end unrelated approved streams on the session.
func scopedDialer(scope agentmeta.TargetScope, local remotedialer.Dialer) remotedialer.Dialer {
	return func(ctx context.Context, network, address string) (net.Conn, error) {
		if !scope.Allows(network, address) || local == nil {
			return nil, ErrDenied
		}
		return local(ctx, network, address)
	}
}

func connectTunnelWithHello(ctx context.Context, target string, headers http.Header, dialer *websocket.Dialer, localDialer remotedialer.Dialer, onConnected func(), binding *handshake) error {
	headers = headers.Clone()
	if headers == nil {
		headers = make(http.Header)
	}
	headers.Set(remotedialer.ProtocolHeader, remotedialer.ProtocolVersion)
	if binding != nil {
		value, err := binding.hello.HeaderValue()
		if err != nil {
			return err
		}
		headers.Set(agentmeta.HelloHeader, value)
	}
	ws, response, err := dialer.DialContext(ctx, target, headers)
	if response != nil && response.Body != nil {
		response.Body.Close()
	}
	if err != nil {
		if response != nil {
			return &handshakeFailure{status: response.StatusCode, cause: err}
		}
		return err
	}
	if response == nil || len(response.Header.Values(remotedialer.ProtocolHeader)) != 1 || response.Header.Get(remotedialer.ProtocolHeader) != remotedialer.ProtocolVersion {
		ws.Close()
		return remotedialer.ErrProtocol
	}
	if binding != nil {
		ack, err := agentmeta.ReadAck(response.Header, binding.hello)
		if err != nil {
			ws.Close()
			return err
		}
		scope, err := agentmeta.ReadScope(response.Header, ack.Nonce, binding.agentID, binding.generation)
		if err != nil {
			ws.Close()
			return err
		}
		localDialer = scopedDialer(scope, localDialer)
	}
	serveCtx, cancel := context.WithCancel(ctx)
	session := remotedialer.NewClientSessionWithDialer(func(proto, address string) bool { return proto == "tcp" || proto == "tcp4" || proto == "tcp6" }, ws, localDialer)
	done := make(chan error, 1)
	go func() { _, err := session.Serve(serveCtx); done <- err }()
	onConnected()
	served := false
	select {
	case <-ctx.Done():
		err = nil
	case err = <-done:
		served = true
	}
	cancel()
	ws.Close() // Interrupt NextReader before joining the receiver.
	if !served {
		<-done
	}
	session.Close() // Serve can no longer race startPings with stopPings.
	// An intentional owner stop can make both select arms ready: Serve may
	// already have returned the socket-close error caused by that same stop.
	// Normalize only after all owned work joins, and only after handshake.
	// Active-root peer/protocol/TLS failures retain their original result.
	if ctx.Err() != nil {
		return nil
	}
	return err
}
