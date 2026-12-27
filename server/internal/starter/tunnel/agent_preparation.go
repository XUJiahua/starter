package tunnel

import (
	"context"
	"errors"
	"gorm.io/gorm"
	"net/netip"
	"strconv"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentartifact"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/agentmeta"
	"github.com/XUJiahua/starter/server/internal/starter/tunnel/edge"
)

type ACLAdvice struct {
	Origin        string `json:"origin"`
	Host          string `json:"host"`
	Port          int    `json:"port"`
	SuggestedCIDR string `json:"suggestedCIDR"`
	NeedsLocalDNS bool   `json:"needsLocalDNS"`
}

type AgentPreparation struct {
	SetupID               string                    `json:"setupId"`
	AgentID               string                    `json:"agentId"`
	Build                 agentmeta.Info            `json:"build"`
	Artifact              *agentartifact.Descriptor `json:"artifact,omitempty"`
	Config                edge.Config               `json:"config"`
	ACL                   ACLAdvice                 `json:"acl"`
	Stage                 string                    `json:"stage"`
	Code                  string                    `json:"code"`
	RequiresLocalApproval bool                      `json:"requiresLocalApproval"`
}

func (m *Module) prepareAgent(ctx context.Context, tenant, id string) (AgentPreparation, error) {
	keys := append(append([]string{}, setupReadKeys...), "tunnel.agents.artifact")
	d, err := setupDecision(ctx, m.service.db, tenant, keys)
	if err != nil {
		return AgentPreparation{}, err
	}
	var setup Setup
	if err = setupQuery(m.service.db.WithContext(ctx), d).Where("id = ?", id).Take(&setup).Error; err != nil {
		return AgentPreparation{}, notFound(err)
	}
	view, err := m.service.setupView(ctx, m.service.db.WithContext(ctx), d, setup)
	if err != nil {
		return AgentPreparation{}, err
	}
	if !validID(view.Agent.ID) {
		return AgentPreparation{}, ErrInvalid
	}
	target, err := m.service.applicationTarget(ApplicationInput{PublicHost: view.Application.PublicHost, TargetURL: view.Application.TargetURL})
	if err != nil {
		return AgentPreparation{}, err
	}
	u := target.UpstreamURL()
	port := u.Port()
	if port == "" {
		port = "80"
		if u.Scheme == "https" {
			port = "443"
		}
	}
	n, _ := strconv.Atoi(port)
	advice := ACLAdvice{Origin: u.String(), Host: u.Hostname(), Port: n, NeedsLocalDNS: true}
	if ip, err := netip.ParseAddr(u.Hostname()); err == nil {
		ip = ip.Unmap()
		advice.SuggestedCIDR = netip.PrefixFrom(ip, ip.BitLen()).String()
		advice.NeedsLocalDNS = false
	}
	state := "/var/lib/starteredge/" + view.Agent.ID
	config := edge.Config{AgentID: view.Agent.ID, ControlURL: m.options.ConsoleURL, CredentialFile: state + "/credential.json", Rules: []edge.Rule{{CIDR: advice.SuggestedCIDR, Host: advice.Host, Ports: []int{n}}}}
	// An unresolved hostname intentionally has no broad fallback CIDR. The
	// local operator must resolve/approve its network before this config can run.
	if err = m.service.checkCatalog(ctx, m.service.db); err != nil {
		return AgentPreparation{}, err
	}
	out := AgentPreparation{SetupID: id, AgentID: view.Agent.ID, Build: m.options.Build, Config: config, ACL: advice, Stage: "preparation", Code: "local_approval_required", RequiresLocalApproval: true}
	if m.options.AgentBundle != nil {
		descriptor := m.options.AgentBundle.Descriptor()
		out.Artifact = &descriptor
	} else {
		out.Code = "approved_artifact_unavailable"
	}
	return out, nil
}

type RegistrationStatus struct {
	ControlOrigin string     `json:"controlOrigin"`
	State         string     `json:"state"`
	AgentVersion  int64      `json:"agentVersion"`
	Generation    int64      `json:"generation"`
	ExpiresAt     *time.Time `json:"expiresAt,omitempty"`
}

// Read back authoritative state, never the one-time token or runtime secret.
// This is the recovery step after an unknown rotate/register result.
func (s *Service) RegistrationStatus(ctx context.Context, tenant, id string) (RegistrationStatus, error) {
	d, err := permission(ctx, s.db, tenant, "agents", "credential")
	if err != nil {
		return RegistrationStatus{}, err
	}
	var agent Agent
	if err = scopedResource(s.db.WithContext(ctx), d, "agents").Where("id = ?", id).Take(&agent).Error; err != nil {
		return RegistrationStatus{}, notFound(err)
	}
	out := RegistrationStatus{ControlOrigin: s.options.ConsoleURL, State: "not_issued", AgentVersion: agent.Version, Generation: agent.Generation}
	if agent.CredentialHash != "" {
		out.State = "registered"
		return out, nil
	}
	var en enrollment
	err = s.db.WithContext(ctx).Where("agent_id = ? AND generation = ?", id, agent.Generation).Order("created_at DESC").Take(&en).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return out, nil
	}
	if err != nil {
		return RegistrationStatus{}, err
	}
	out.ExpiresAt = &en.ExpiresAt
	if en.Consumed {
		out.State = "consumed"
	} else if !en.ExpiresAt.After(time.Now()) {
		out.State = "expired"
	} else {
		out.State = "issued"
	}
	return out, nil
}
