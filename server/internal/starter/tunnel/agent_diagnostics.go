package tunnel

import (
	"context"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/requestmeta"
	"github.com/google/uuid"
)

type ApplicationDiagnosis struct {
	Scope      string `json:"scope"`
	Online     bool   `json:"online"`
	Reachable  bool   `json:"reachable"`
	Healthy    *bool  `json:"healthy"`
	Code       string `json:"code"`
	Stage      string `json:"stage"`
	RequestID  string `json:"requestId"`
	NextAction string `json:"nextAction"`
	HTTPStatus int    `json:"httpStatus,omitempty"`
}

// Diagnostic detail is independently authorized by diagnostics + app/site read,
// without requiring write, credential or the separate probe permission. It does
// not grant business admission, infer business health or return raw errors.
func (m *Module) diagnoseApplication(parent context.Context, tenant, id string) (ApplicationDiagnosis, error) {
	app, err := m.service.ApplicationAccess(parent, tenant, id, "diagnostics")
	if err != nil {
		return ApplicationDiagnosis{}, err
	}
	rid := requestmeta.From(parent).RequestID
	if rid == "" {
		rid = uuid.NewString()
	}
	result := ApplicationDiagnosis{Scope: "approved-application", Code: "agent_offline", Stage: "agent_connection", RequestID: rid, NextAction: "run_control_diagnose"}
	ctx, finish, err := m.begin(parent)
	if err != nil {
		return result, err
	}
	defer finish()
	agent, err := m.currentAgent(ctx, app)
	if err != nil {
		return result, nil
	}
	binding, present := m.devices.snapshot(agent.AgentID)
	if !present || binding.Binding.Identity != agent || !m.acceptsBinding(binding.Binding) || !m.broker.HasSession(binding.Binding.brokerKey()) {
		return result, nil
	}
	if err := m.service.checkCatalog(ctx, m.service.db); err != nil {
		return result, err
	}
	result.Online = true
	release, err := m.reserveVerification(app.SiteID)
	if err != nil {
		return result, err
	}
	defer release()
	check, cancel := context.WithTimeout(ctx, admissionWindow)
	defer cancel()
	result.Code, result.Stage, result.HTTPStatus = m.checkFixedTarget(check, binding.Binding, app)
	if err := m.service.checkCatalog(check, m.service.db); err != nil {
		return result, err
	}
	result.Reachable = result.Code == "target_reachable"
	result.NextAction = "run_local_target_diagnose"
	if result.Reachable {
		result.NextAction = "inspect_business_health_separately"
	}
	return result, nil
}
