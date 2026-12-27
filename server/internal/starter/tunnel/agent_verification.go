package tunnel

import (
	"bufio"
	"context"
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/requestmeta"
	"github.com/google/uuid"
)

type VerificationResult struct {
	State                string `json:"state"`
	Code                 string `json:"code"`
	Stage                string `json:"stage"`
	RequestID            string `json:"requestId"`
	NextAction           string `json:"nextAction"`
	AgentVersion         int64  `json:"agentVersion"`
	ApprovalVersion      int64  `json:"approvalVersion"`
	FailureApplicationID string `json:"failureApplicationId,omitempty"`
}

func (m *Module) approvedConnection(ctx context.Context, app Application) (connectionSnapshot, error) {
	id, err := m.currentAgent(ctx, app)
	if err != nil {
		return connectionSnapshot{}, err
	}
	current, ok := m.devices.snapshot(id.AgentID)
	if !ok || current.Binding.Identity != id || !m.acceptsBinding(current.Binding) || !m.broker.HasSession(current.Binding.brokerKey()) {
		return connectionSnapshot{}, ErrAdmissionChanged
	}
	approved, err := m.service.approvedConfig(ctx, id, current.Binding.Hello)
	if err != nil {
		return connectionSnapshot{}, err
	}
	if current.Proof != approvalProof(approved) {
		return connectionSnapshot{}, ErrAdmissionChanged
	}
	return current, nil
}

// Reserves one of the original global16/site8 slots. Management adds no queue
// and shares one finite admission gate with reconnect recovery.
func (m *Module) reserveVerification(site string) (func(), error) {
	select {
	case m.verification <- struct{}{}:
	default:
		return nil, ErrCapacity
	}
	select {
	case m.streams <- struct{}{}:
	default:
		<-m.verification
		return nil, ErrCapacity
	}
	m.mu.Lock()
	if m.draining || m.perSite[site] >= 8 {
		m.mu.Unlock()
		<-m.streams
		<-m.verification
		return nil, ErrCapacity
	}
	m.perSite[site]++
	m.mu.Unlock()
	return func() {
		m.mu.Lock()
		m.perSite[site]--
		if m.perSite[site] == 0 {
			delete(m.perSite, site)
		}
		if m.capacityChanged != nil {
			close(m.capacityChanged)
			m.capacityChanged = nil
		}
		m.mu.Unlock()
		<-m.streams
		<-m.verification
	}, nil
}

func (m *Module) verifyAgent(parent context.Context, tenant, id string, input VerifyInput) (VerificationResult, error) {
	rid := requestmeta.From(parent).RequestID
	if rid == "" {
		rid = uuid.NewString()
	}
	result := VerificationResult{State: "pending", Code: "agent_offline", Stage: "connection", RequestID: rid, NextAction: "check_agent_status", AgentVersion: input.AgentVersion, ApprovalVersion: input.ApprovalVersion}
	ctx, finish, err := m.begin(parent)
	if err != nil {
		return result, err
	}
	defer finish()
	check, cancel := context.WithTimeout(ctx, admissionWindow)
	defer cancel()
	start, err := m.service.captureApproval(check, tenant, id, input)
	if err != nil {
		return result, err
	}
	binding, ok := m.devices.snapshot(id)
	expected := AgentIdentity{TenantID: tenant, SiteID: start.Agent.SiteID, AgentID: id, Generation: start.Agent.Generation}
	if !ok || binding.Binding.Identity != expected || binding.Binding.SiteRevision != start.SiteRevision || !m.acceptsBinding(binding.Binding) || !m.broker.HasSession(binding.Binding.brokerKey()) {
		return result, nil
	}
	release, err := m.reserveVerification(start.Agent.SiteID)
	if err != nil {
		return result, err
	}
	defer release()
	stillCurrent := func() bool {
		now, present := m.devices.snapshot(id)
		return present && now == binding && m.broker.HasSession(binding.Binding.brokerKey())
	}
	for _, app := range start.Targets {
		if !stillCurrent() {
			return result, ErrAdmissionChanged
		}
		code, stage, _ := m.checkFixedTarget(check, binding.Binding, app)
		if code != "target_reachable" {
			result.Code = code
			result.Stage = stage
			result.NextAction = "diagnose_failed_application"
			result.FailureApplicationID = app.ID
			return result, nil
		}
	}
	if check.Err() != nil {
		return result, check.Err()
	}
	approval, err := m.service.commitApproval(check, start, binding.Binding.Hello, stillCurrent)
	if err != nil {
		return result, err
	}
	if !m.publishApproval(check, binding, approval) {
		return result, ErrAdmissionChanged
	}
	result.State = "admitted"
	result.Code = "verified"
	result.Stage = "complete"
	result.NextAction = "open_application"
	result.ApprovalVersion = approval.Version
	return result, nil
}

func (m *Module) unapproveAgent(ctx context.Context, tenant, id string, version int64) error {
	return m.service.revokeApproval(ctx, tenant, id, version)
}

// Only an authorized, fixed DB target may reach this method. No request-supplied
// URL, redirect, cookie or identity header is sent. HTTP401/503 are reachable;
// this is deliberately not business health or an authentication check.
func (m *Module) checkFixedTarget(ctx context.Context, binding connectionBinding, app Application) (string, string, int) {
	target, err := m.service.applicationTarget(ApplicationInput{PublicHost: app.PublicHost, TargetURL: app.TargetURL})
	if err != nil {
		return "target_configuration_invalid", "configuration", 0
	}
	u := target.UpstreamURL()
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	conn, err := m.broker.Dialer(binding.brokerKey())(ctx, "tcp", net.JoinHostPort(u.Hostname(), port))
	if err != nil {
		return "target_unreachable", "target_dial", 0
	}
	defer conn.Close()
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(admissionWindow)
	}
	if err = conn.SetDeadline(deadline); err != nil {
		return "target_unreachable", "target_dial", 0
	}
	done := make(chan struct{})
	stop := context.AfterFunc(ctx, func() { defer close(done); conn.Close() })
	defer func() {
		if stop() {
			close(done)
		}
		<-done
	}()
	var socket net.Conn = conn
	if u.Scheme == "https" {
		secured := tls.Client(conn, &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: testUpstreamRoots, ServerName: u.Hostname()})
		if secured.HandshakeContext(ctx) != nil {
			return "target_tls_rejected", "target_tls", 0
		}
		socket = secured
	}
	if _, err = io.WriteString(socket, "HEAD / HTTP/1.1\r\nHost: "+app.PublicHost+"\r\nConnection: close\r\n\r\n"); err != nil {
		return "target_unreachable", "target_http", 0
	}
	response, err := http.ReadResponse(bufio.NewReader(io.LimitReader(socket, 8193)), &http.Request{Method: http.MethodHead})
	if err != nil {
		return "target_http_unavailable", "target_http", 0
	}
	response.Body.Close()
	profile := m.sharedProfiles[app.PublicHost]
	if app.Shared && (response.StatusCode != 200 || len(response.Header.Values("X-Issues-Tenant")) != 1 || response.Header.Get("X-Issues-Tenant") != app.TenantID || len(response.Header.Values("X-Issues-Build")) != 1 || profile.Build == "" || response.Header.Get("X-Issues-Build") != profile.Build || !sharedAuthenticationMode(response.Header, profile.OIDCIssuer != "")) {
		return "target_http_unavailable", "target_http", 0
	}
	if response.StatusCode < 100 || response.StatusCode > 599 {
		return "target_http_unavailable", "target_http", 0
	}
	return "target_reachable", "target_http", response.StatusCode
}
