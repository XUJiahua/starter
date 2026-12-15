package tunnel

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/requestmeta"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/tunnel/healthprofile"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type HealthCheckResult struct {
	HealthSample
	State         string `json:"state"`
	HistoryStored bool   `json:"historyStored"`
	HistoryCode   string `json:"historyCode"`
}

func (m *Module) checkApplicationHealth(parent context.Context, tenant, id string, input HealthCheckInput) (HealthCheckResult, error) {
	ctx, finish, err := m.begin(parent)
	if err != nil {
		return HealthCheckResult{}, err
	}
	defer finish()
	ctx, cancel := context.WithTimeout(ctx, admissionWindow)
	defer cancel()
	start, err := m.service.captureManualHealth(ctx, tenant, id, input)
	if err != nil {
		return HealthCheckResult{}, err
	}
	return m.runHealthCheck(ctx, start.app, start.profile, func(pinned connectionSnapshot, row HealthSample, current func() bool) (bool, bool, error) {
		return m.service.commitManualHealth(ctx, start, pinned, row, current)
	})
}

// Only manual and persisted-delegation callers construct this private commit
// closure; it never accepts external URLs, identity or an authorization hook.
type healthCommit func(connectionSnapshot, HealthSample, func() bool) (bool, bool, error)

func (m *Module) runHealthCheck(ctx context.Context, app Application, profile HealthProfile, commit healthCommit) (HealthCheckResult, error) {
	rid := requestmeta.From(ctx).RequestID
	if !healthUUID(rid) {
		rid = uuid.NewString()
	}
	result := HealthCheckResult{HealthSample: HealthSample{ID: uuid.NewString(), ApplicationID: app.ID, ProfileVersion: profile.Version, RoutingRevision: app.RoutingRevision, RequestID: rid, Code: "agent_offline", Stage: "agent_connection"}, State: "deferred", HistoryCode: "not-recorded"}
	pinned, online, err := m.healthConnection(ctx, app)
	if err != nil {
		if !errors.Is(err, ErrAdmissionChanged) && !errors.Is(err, ErrDeviceAuthentication) {
			return HealthCheckResult{}, err
		}
		result.Online = online
		if online {
			result.Code = "admission_required"
			result.Stage = "admission"
		}
		return result, nil
	}
	result.Online = true
	release, err := m.reserveVerification(app.SiteID)
	if err != nil {
		if errors.Is(err, ErrCapacity) {
			result.Code = "capacity"
			result.Stage = "admission"
			return result, nil
		}
		return result, err
	}
	defer release()
	deadline, _ := ctx.Deadline()
	stillCurrent := func() bool {
		now, ok := m.devices.snapshot(pinned.Binding.Identity.AgentID)
		return ctx.Err() == nil && time.Now().Before(deadline) && ok && now == pinned && m.broker.HasSession(pinned.Binding.brokerKey())
	}
	if !stillCurrent() {
		return HealthCheckResult{}, ErrAdmissionChanged
	}
	began := time.Now()
	result.Code, result.Stage, result.HTTPStatus = m.checkHealthTarget(ctx, pinned.Binding, app, profile)
	result.ObservedAt = time.Now().UTC()
	result.LatencyMS = int(time.Since(began).Milliseconds())
	result.Reachable = result.HTTPStatus >= 200 && result.HTTPStatus <= 599
	result.State = "complete"
	if result.Reachable {
		healthy := (healthprofile.Profile{Method: profile.Method, Path: profile.Path, ExpectedStatus: profile.ExpectedStatus}).Accepts(result.HTTPStatus)
		result.Healthy = &healthy
		result.Code = "health_failed"
		if healthy {
			result.Code = "health_passed"
		}
	}
	stored, storageFailed, err := commit(pinned, result.HealthSample, stillCurrent)
	if !stillCurrent() {
		return HealthCheckResult{}, ErrAdmissionChanged
	}
	if err != nil && !storageFailed {
		return HealthCheckResult{}, err
	}
	result.HistoryStored = stored
	result.HistoryCode = "stored"
	if storageFailed {
		result.HistoryCode = "unavailable"
	} else if !stored {
		result.HistoryCode = "capacity"
	}
	return result, nil
}

// Unlike the legacy generic currentAgent helper, retain DB-read failure as
// unknown/unavailable. It must never become an invented offline observation.
func (m *Module) healthConnection(ctx context.Context, app Application) (connectionSnapshot, bool, error) {
	var agent Agent
	err := m.service.db.WithContext(ctx).Where("tenant_id=? AND site_id=? AND enabled=TRUE AND deleted=FALSE AND credential_hash<>''", app.TenantID, app.SiteID).Take(&agent).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return connectionSnapshot{}, false, ErrDeviceAuthentication
	}
	if err != nil {
		return connectionSnapshot{}, false, identitystore.ErrUnavailable
	}
	id := AgentIdentity{TenantID: agent.TenantID, SiteID: agent.SiteID, AgentID: agent.ID, Generation: agent.Generation}
	current, ok := m.devices.snapshot(agent.ID)
	if !ok || current.Binding.Identity != id || !current.Binding.Hello.Compatible(m.options.Build) || !m.broker.HasSession(current.Binding.brokerKey()) {
		return connectionSnapshot{}, false, ErrDeviceAuthentication
	}
	approval, err := m.service.approvedConfig(ctx, id, current.Binding.Hello)
	if err != nil {
		return connectionSnapshot{}, true, err
	}
	if current.Proof != approvalProof(approval) {
		return connectionSnapshot{}, true, ErrAdmissionChanged
	}
	return current, true, nil
}

// Exactly one new transport/connection, no ambient proxy, identity headers,
// cookies, request body, redirect or response-body read. Same Agent ACL dialer,
// fixed target CA/SNI and original two-second operation deadline.
func (m *Module) checkHealthTarget(ctx context.Context, binding connectionBinding, app Application, profile HealthProfile) (string, string, int) {
	p, err := healthprofile.Normalize(healthprofile.Profile{Method: profile.Method, Path: profile.Path, ExpectedStatus: profile.ExpectedStatus})
	if err != nil {
		return "target_configuration_invalid", "configuration", 0
	}
	target, err := ValidateTarget("https://"+app.PublicHost, app.TargetURL, m.options.ConsoleURL, m.options.ApplicationHosts)
	if err != nil {
		return "target_configuration_invalid", "configuration", 0
	}
	u := target.UpstreamURL()
	u.Path = p.Path
	request, err := http.NewRequestWithContext(ctx, p.Method, u.String(), nil)
	if err != nil {
		return "target_configuration_invalid", "configuration", 0
	}
	request.Host = app.PublicHost
	transport := &http.Transport{Proxy: nil, DisableKeepAlives: true, DisableCompression: true, ForceAttemptHTTP2: false, MaxResponseHeaderBytes: 8192, TLSHandshakeTimeout: admissionWindow, ResponseHeaderTimeout: admissionWindow, TLSClientConfig: &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: m.options.UpstreamRoots, ServerName: target.TLSServerName()}, DialContext: m.broker.Dialer(binding.brokerKey())}
	defer transport.CloseIdleConnections()
	response, err := transport.RoundTrip(request)
	if err != nil {
		var verification *tls.CertificateVerificationError
		var unknown x509.UnknownAuthorityError
		if errors.As(err, &verification) || errors.As(err, &unknown) {
			return "target_tls_rejected", "target_tls", 0
		}
		return "target_http_unavailable", "target_http", 0
	}
	response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode > 599 {
		return "target_http_unavailable", "target_http", 0
	}
	return "target_reachable", "target_http", response.StatusCode
}
