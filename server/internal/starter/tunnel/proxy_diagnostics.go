package tunnel

import (
	"context"
	"errors"
	"io"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/transportevent"
)

func diagnosticContextState(ctx context.Context) string {
	if ctx == nil {
		return "unknown"
	}
	switch err := ctx.Err(); {
	case err == nil:
		return "active"
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "deadline"
	default:
		return "unknown"
	}
}

func proxyDiagnosticClass(code string) string {
	switch code {
	case "stream_capacity", "control_queue_capacity", "frame_limit", "receive_window", "window_credit", "protocol", "cancelled", "deadline", "peer_eof", "connection_closed", "websocket_closed", "tls_verification", "io_timeout", "transport_unavailable":
		return code
	default:
		return "unknown"
	}
}

func diagnosticLeaseSnapshot(lease *Lease) (state, reason string) {
	if lease == nil {
		return "unknown", "unknown"
	}
	switch reason = lease.Reason(); reason {
	case "transport_ended":
		// Reason uses this fallback while the lease is still active. A proxy
		// failure is not evidence that the lease has ended or caused it.
		return "active", "unknown"
	case "lease_expired", "authorization_failed", "authorization_deadline", "parent_cancelled", "resource_changed", "closed":
		return "ended", reason
	default:
		return "unknown", "unknown"
	}
}

type proxyUpstreamDiagnostic struct {
	DialState            string
	FirstReadErrorClass  string
	FirstWriteErrorClass string
	FirstIOOperation     string
	LocalCloseState      string
}

func mergeDiagnosticClass(first, next string) string {
	if first == next {
		return first
	}
	if first == "none" {
		return next
	}
	if next == "none" {
		return first
	}
	return "unknown"
}

func diagnosticIOErrorClass(err error) string {
	if err == nil {
		return "none"
	}
	if errors.Is(err, io.ErrClosedPipe) {
		return "closed_pipe"
	}
	code, _ := transportevent.Classify(err)
	switch code {
	case "peer_eof":
		return "eof"
	case "stream_capacity":
		return "stream_limit"
	case "control_queue_capacity":
		return "queue_limit"
	case "receive_window":
		return "buffer_limit"
	case "io_timeout":
		return "timeout"
	case "frame_limit", "protocol", "cancelled", "deadline", "connection_closed", "websocket_closed", "tls_verification":
		return code
	case "window_credit":
		return "credit"
	default:
		return "unknown"
	}
}

func proxyUpstreamDialState(value string) string {
	switch value {
	case "not_started", "in_flight", "failed", "connected", "unknown":
		return value
	default:
		return "unknown"
	}
}

func proxyIOErrorClass(value string) string {
	switch value {
	case "none", "eof", "cancelled", "deadline", "connection_closed", "closed_pipe", "stream_limit", "frame_limit", "buffer_limit", "queue_limit", "protocol", "credit", "websocket_closed", "tls_verification", "timeout", "unknown":
		return value
	default:
		return "unknown"
	}
}

func proxyFirstIOOperation(value string) string {
	switch value {
	case "none", "read", "write", "unknown":
		return value
	default:
		return "unknown"
	}
}

func proxyLocalCloseState(value string) string {
	switch value {
	case "not_started", "started", "unknown":
		return value
	default:
		return "unknown"
	}
}

func proxyUpstreamSnapshot(snapshot proxyUpstreamDiagnostic) proxyUpstreamDiagnostic {
	return proxyUpstreamDiagnostic{
		DialState:            proxyUpstreamDialState(snapshot.DialState),
		FirstReadErrorClass:  proxyIOErrorClass(snapshot.FirstReadErrorClass),
		FirstWriteErrorClass: proxyIOErrorClass(snapshot.FirstWriteErrorClass),
		FirstIOOperation:     proxyFirstIOOperation(snapshot.FirstIOOperation),
		LocalCloseState:      proxyLocalCloseState(snapshot.LocalCloseState),
	}
}

// Only gateway supplies requestID (its own generated correlation), not a header
// or upstream. The proxy passes finite classes and bounded upstream state, never
// the original error or raw I/O data.
func (m *Module) proxyFailureObserver(requestID string, request context.Context, lease *Lease) func(string, error, proxyUpstreamDiagnostic) {
	if m.options.Observe == nil {
		return nil
	}
	return func(code string, err error, upstream proxyUpstreamDiagnostic) {
		state, reason := diagnosticLeaseSnapshot(lease)
		operation, session, stream, connection := diagnosticTransportSnapshot(err)
		finiteUpstream := proxyUpstreamSnapshot(upstream)
		m.options.Observe(ModuleEvent{
			At:                           time.Now().UTC(),
			Kind:                         "gateway_proxy_failed",
			Reason:                       "transport_failure",
			RequestID:                    requestID,
			ProxyErrorClass:              proxyDiagnosticClass(code),
			RequestContextState:          diagnosticContextState(request),
			RootContextState:             diagnosticContextState(m.root),
			LeaseState:                   state,
			LeaseReason:                  reason,
			TransportOperation:           operation,
			SessionContextState:          session,
			StreamContextState:           stream,
			ConnectionErrorClass:         connection,
			UpstreamDialState:            finiteUpstream.DialState,
			UpstreamFirstReadErrorClass:  finiteUpstream.FirstReadErrorClass,
			UpstreamFirstWriteErrorClass: finiteUpstream.FirstWriteErrorClass,
			UpstreamFirstIOOperation:     finiteUpstream.FirstIOOperation,
			UpstreamLocalCloseState:      finiteUpstream.LocalCloseState,
		})
	}
}

type transportFailureSnapshot interface {
	TunnelFailureSnapshot() (operation, session, stream, connection string)
}

func diagnosticTransportSnapshot(err error) (operation, session, stream, connection string) {
	var details transportFailureSnapshot
	if !errors.As(err, &details) {
		return "unknown", "unknown", "unknown", "unknown"
	}
	operation, session, stream, connection = details.TunnelFailureSnapshot()
	switch operation {
	case "connect_submit", "stream_write", "stream_read":
	default:
		operation = "unknown"
	}
	contextState := func(state string) string {
		switch state {
		case "active", "cancelled", "deadline":
			return state
		default:
			return "unknown"
		}
	}
	session, stream = contextState(session), contextState(stream)
	switch connection {
	case "none", "eof", "sync_removed", "closed_pipe", "connection_closed", "cancelled", "deadline", "frame_limit", "buffer_limit", "queue_limit", "stream_limit", "protocol", "credit":
	default:
		connection = "unknown"
	}
	return
}
