package edge

import (
	"bufio"
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
	"github.com/gorilla/websocket"
)

// Diagnose is a single local preflight, not a remote scanner or evidence of
// enrollment, admission, business health or a working authenticated WSS channel.
// It reads no runtime credential and never sends cookies or follows redirects.
type DiagnoseInput struct {
	TargetURL    string
	TargetCAFile string
	Details      bool
}

type Diagnosis struct {
	Format     string    `json:"format"`
	RequestID  string    `json:"requestId"`
	At         time.Time `json:"at"`
	Scope      string    `json:"scope"`
	Stage      string    `json:"stage"`
	Code       string    `json:"code"`
	NextAction string    `json:"nextAction"`
	Advice     string    `json:"advice"`
	Reachable  bool      `json:"reachable"`
	Online     *bool     `json:"online"`
	Healthy    *bool     `json:"healthy"`
	HTTPStatus int       `json:"httpStatus,omitempty"`
	// Only the local operator's explicit --details includes bounded DNS answers.
	// An online API must separately authorize diagnostics before exposing details.
	Resolved []string `json:"resolved,omitempty"`
}

var ErrDiagnosis = errors.New("preflight did not confirm reachability; follow the finite nextAction and rerun explicitly")

func Diagnose(ctx context.Context, cfg Config, input DiagnoseInput) Diagnosis {
	report := diagnose(ctx, cfg, input, nil)
	report.Advice = diagnosticAdvice(report.NextAction)
	return report
}

func diagnose(ctx context.Context, cfg Config, input DiagnoseInput, lookup func(context.Context, string, string) ([]netip.Addr, error)) Diagnosis {
	r := Diagnosis{Format: "starter-edge-diagnostic/v1", RequestID: uuid.NewString(), At: time.Now().UTC(), Scope: "local-target"}
	fail := func(stage, code, action string) Diagnosis {
		r.Stage, r.Code, r.NextAction = stage, code, action
		return r
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	control, policy, err := cfg.validate()
	if err != nil || input.TargetURL == "" && input.TargetCAFile != "" {
		return fail("configuration", "invalid_configuration", "check_local_config")
	}
	if input.TargetURL == "" {
		return diagnoseControl(ctx, cfg, control, r)
	}
	u, err := diagnosticOrigin(input.TargetURL)
	if err != nil {
		return fail("configuration", "invalid_configuration", "check_registered_target_origin")
	}
	if lookup != nil {
		policy.resolve = lookup
	}
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	ips, code := policy.approvedAddresses(ctx, u.Hostname(), port)
	if ctx.Err() != nil {
		return fail("dns", diagnosticNetworkCode(ctx, ctx.Err()), "check_target_dns_on_agent")
	}
	if len(ips) > 8 {
		return fail("dns", "dns_answer_limit", "review_local_dns_answers")
	}
	if input.Details {
		for _, ip := range ips {
			r.Resolved = append(r.Resolved, ip.Unmap().String())
		}
	}
	if code == "dns_failed" {
		return fail("dns", code, "check_target_dns_on_agent")
	}
	if code != "" {
		return fail("acl", code, "confirm_exact_local_host_cidr_port")
	}
	var conn net.Conn
	for _, ip := range ips {
		conn, err = (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(ip.Unmap().String(), port))
		if err == nil {
			break
		}
	}
	if err != nil || conn == nil {
		return fail("tcp", diagnosticNetworkCode(ctx, err), "check_target_listener_and_route")
	}
	defer conn.Close()
	deadline, _ := ctx.Deadline()
	if err = conn.SetDeadline(deadline); err != nil {
		return fail("tcp", "network_unreachable", "check_target_listener_and_route")
	}
	// Cancel only this owned socket and join the callback before returning.
	owned := conn
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); _ = owned.Close() })
	defer func() {
		if stop() {
			close(done)
		}
		<-done
	}()
	if u.Scheme == "https" {
		pool, err := roots(input.TargetCAFile)
		if err != nil {
			return fail("tls", "invalid_configuration", "check_target_ca_file")
		}
		secured := tls.Client(conn, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool, ServerName: u.Hostname()})
		if err = secured.HandshakeContext(ctx); err != nil {
			if ctx.Err() != nil {
				return fail("tls", diagnosticNetworkCode(ctx, err), "check_target_certificate_name_and_ca")
			}
			return fail("tls", "target_tls_rejected", "check_target_certificate_name_and_ca")
		}
		conn = secured
	}
	// No environment proxy, URL redirect, authorization, cookie, request body or
	// business-path selection. Even HTTP401/503 demonstrates reachability only.
	req := &http.Request{Method: http.MethodHead, URL: u, Host: u.Host, Header: make(http.Header), Close: true}
	if err = req.Write(conn); err != nil {
		return fail("http", diagnosticNetworkCode(ctx, err), "check_target_http_service")
	}
	response, err := http.ReadResponse(bufio.NewReader(io.LimitReader(conn, 8193)), req)
	if err != nil {
		code := "target_http_unavailable"
		if ctx.Err() != nil {
			code = diagnosticNetworkCode(ctx, err)
		}
		return fail("http", code, "check_target_http_service")
	}
	response.Body.Close()
	if response.StatusCode < 100 || response.StatusCode > 599 {
		return fail("http", "target_http_unavailable", "check_target_http_service")
	}
	r.Stage, r.Code, r.NextAction = "complete", "target_reachable", "verify_through_control_console"
	r.Reachable, r.HTTPStatus = true, response.StatusCode
	return r
}

func diagnosticOrigin(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || len(raw) > 2048 || u.Opaque != "" || u.User != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.Hostname() != strings.ToLower(u.Hostname()) || u.Path != "" || u.RawPath != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || strings.Contains(raw, "#") || strings.ContainsAny(u.Host, "%\\ \t\r\n") || strings.HasSuffix(u.Host, ":") {
		return nil, ErrAgentConfig
	}
	if port := u.Port(); port != "" {
		n, err := strconv.Atoi(port)
		if err != nil || n < 1 || n > 65535 {
			return nil, ErrAgentConfig
		}
	}
	return u, nil
}

func diagnosticNetworkCode(ctx context.Context, err error) string {
	switch {
	case errors.Is(ctx.Err(), context.Canceled):
		return "cancelled"
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, syscall.ECONNREFUSED):
		return "connection_refused"
	}
	var timeout net.Error
	if errors.As(err, &timeout) && timeout.Timeout() {
		return "timeout"
	}
	return "network_unreachable"
}

func diagnoseControl(ctx context.Context, cfg Config, u *url.URL, r Diagnosis) Diagnosis {
	r.Scope, r.Stage, r.Code, r.NextAction = "local-control", "configuration", "invalid_configuration", "check_control_ca_file"
	pool, err := roots(cfg.CAFile)
	if err != nil {
		return r
	}
	u.Scheme, u.Path = "wss", "/api/starter/tunnel/agent/connect"
	stage := "control_tcp"
	d := websocket.Dialer{Proxy: nil, HandshakeTimeout: 5 * time.Second, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool, ServerName: u.Hostname()}, ReadBufferSize: 4096, WriteBufferSize: 4096}
	d.NetDialTLSContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		plain, err := (&net.Dialer{}).DialContext(ctx, network, address)
		if err != nil {
			return nil, err
		}
		stage = "control_tls"
		conn := tls.Client(plain, d.TLSClientConfig)
		if err := conn.HandshakeContext(ctx); err != nil {
			plain.Close()
			return nil, err
		}
		stage = "control_wss"
		return &diagnosticReadConn{Conn: conn, reader: io.LimitReader(conn, 8193)}, nil
	}
	conn, response, err := d.DialContext(ctx, u.String(), nil)
	if conn != nil {
		conn.Close()
	}
	if response != nil {
		response.Body.Close()
		if response.StatusCode >= 100 && response.StatusCode <= 599 {
			r.HTTPStatus = response.StatusCode
		}
	}
	r.Stage, r.Code, r.NextAction = "control_wss", "control_route_unconfirmed", "check_control_route_then_registration"
	if response != nil && response.StatusCode == http.StatusUnauthorized {
		r.Reachable, r.Code, r.NextAction = true, "control_authentication_required", "register_then_check_agent_status"
		return r
	}
	if err != nil && response == nil {
		var dns *net.DNSError
		if ctx.Err() != nil {
			r.Stage, r.Code, r.NextAction = stage, diagnosticNetworkCode(ctx, err), "check_control_route_then_registration"
		} else if errors.As(err, &dns) {
			r.Stage, r.Code, r.NextAction = "control_dns", "dns_failed", "check_control_dns_on_agent"
		} else if stage == "control_tls" {
			r.Stage, r.Code, r.NextAction = "control_tls", "control_tls_rejected", "check_control_certificate_name_and_ca"
		} else if stage == "control_tcp" {
			r.Stage, r.Code, r.NextAction = "control_tcp", diagnosticNetworkCode(ctx, err), "check_control_listener_and_route"
		}
	}
	return r
}

type diagnosticReadConn struct {
	net.Conn
	reader io.Reader
}

func (c *diagnosticReadConn) Read(p []byte) (int, error) { return c.reader.Read(p) }

func diagnosticAdvice(action string) string {
	switch action {
	case "check_local_config", "check_registered_target_origin":
		return "Check the local configuration and one registered HTTP/HTTPS origin. Do not include credentials, a path or query."
	case "check_target_dns_on_agent", "review_local_dns_answers":
		return "Resolve the target on the Agent host and confirm its bounded DNS answers with the local operator."
	case "confirm_exact_local_host_cidr_port":
		return "Ask the local operator to confirm each target IP and the exact host/port rule. Prefer /32 or /128; do not broaden the ACL automatically."
	case "check_target_listener_and_route":
		return "Check the target listener and local route. A refused connection is not fixed by expanding the ACL."
	case "check_target_ca_file", "check_target_certificate_name_and_ca":
		return "Check the target certificate name and approved target CA, separately from the control CA. Keep TLS verification enabled."
	case "check_target_http_service":
		return "Check that the target returns bounded HTTP response headers to HEAD. No application login or health check was performed."
	case "verify_through_control_console":
		return "HTTP responded; this does not prove business health or Agent admission. Return to the control console for verification."
	case "check_control_ca_file", "check_control_certificate_name_and_ca":
		return "Check the control certificate name and approved control CA. Keep CA and hostname verification enabled."
	case "check_control_dns_on_agent", "check_control_listener_and_route":
		return "Check control DNS, outbound routing and its HTTPS listener from this Agent host."
	case "register_then_check_agent_status":
		return "The control route requires authentication. Register once if needed, run the Agent service and check its authenticated online status in the console."
	default:
		return "Check the control WSS route and configuration, then explicitly retry this preflight. It has not registered or connected an Agent."
	}
}
