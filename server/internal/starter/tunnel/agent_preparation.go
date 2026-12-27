package tunnel

import (
	"context"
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
	SiteEnabled   bool       `json:"siteEnabled"`
	AgentEnabled  bool       `json:"agentEnabled"`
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
	// Keep the device version, generation and token state in one snapshot.
	// A registration or rotation can commit while the operator checks a code.
	db := s.db.WithContext(ctx)
	visible := scopedResource(db, d, "agents").Where("id = ?", id).
		Select("id, tenant_id, site_id, enabled, version, generation, credential_hash <> '' AS registered")
	var row struct {
		Version, Generation                   int64
		Registered, AgentEnabled, SiteEnabled bool
		Consumed                              *bool
		ExpiresAt                             *time.Time
	}
	err = db.Table("(?) AS device", visible).
		Select("device.version, device.generation, device.registered, device.enabled AS agent_enabled, site.enabled AS site_enabled, en.consumed, en.expires_at").
		Joins("JOIN starter_tunnel_sites site ON site.id = device.site_id AND site.tenant_id = device.tenant_id AND site.deleted = FALSE").
		Joins("LEFT JOIN starter_tunnel_enrollments en ON en.agent_id = device.id AND en.tenant_id = device.tenant_id AND en.site_id = device.site_id AND en.generation = device.generation").
		Order("en.created_at DESC").Take(&row).Error
	if err != nil {
		return RegistrationStatus{}, notFound(err)
	}
	out := RegistrationStatus{
		ControlOrigin: s.options.ConsoleURL, State: "not_issued", AgentVersion: row.Version, Generation: row.Generation,
		SiteEnabled: row.SiteEnabled, AgentEnabled: row.AgentEnabled,
	}
	if row.Registered {
		out.State = "registered"
		return out, nil
	}
	if row.ExpiresAt == nil || row.Consumed == nil {
		return out, nil
	}
	out.ExpiresAt = row.ExpiresAt
	if *row.Consumed {
		out.State = "consumed"
	} else if !row.ExpiresAt.After(time.Now()) {
		out.State = "expired"
	} else {
		out.State = "issued"
	}
	return out, nil
}
