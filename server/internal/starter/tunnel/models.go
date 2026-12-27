package tunnel

import "time"

type Record struct {
	ID        string    `json:"id" gorm:"primaryKey"`
	TenantID  string    `json:"tenantId"`
	OwnerID   string    `json:"ownerId"`
	Title     string    `json:"title"`
	Enabled   bool      `json:"enabled"`
	Deleted   bool      `json:"-"`
	Version   int64     `json:"version"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}
type Site struct {
	Record
	SafetyRevision int64 `json:"safetyRevision" gorm:"default:1"`
}

func (Site) TableName() string { return "starter_tunnel_sites" }

type Agent struct {
	Record
	SiteID         string `json:"siteId"`
	Generation     int64  `json:"generation"`
	CredentialHash string `json:"-"`
}

func (Agent) TableName() string { return "starter_tunnel_agents" }

type Application struct {
	Slug    string  `json:"slug,omitempty"`
	Shared  bool    `json:"shared,omitempty"`
	EntryID *string `json:"entryId,omitempty"`
	Record
	RoutingRevision int64  `json:"routingRevision" gorm:"default:1"`
	SiteID          string `json:"siteId"`
	PublicHost      string `json:"publicHost"`
	PublicHostname  string `json:"-"`
	TargetURL       string `json:"targetURL"`
}

func (Application) TableName() string { return "starter_tunnel_applications" }

// agentApproval persists a reviewed safety configuration, never an active
// connection proof. AuthorityVersion fences its creation only; it is not a
// permanent dependency on the verifier's employment or browser session.
type agentApproval struct {
	AgentID                                         string `gorm:"primaryKey"`
	TenantID, OwnerID, SiteID                       string
	Generation, SiteRevision, CatalogRevision       int64
	ConfigHash, TargetsHash                         string
	BuildID, SourceHash, SourceRevision, Capability string
	Approved                                        bool
	ApprovedBy, AuthorityVersion                    string
	Version                                         int64
	ApprovedAt, UpdatedAt                           time.Time
}

func (agentApproval) TableName() string { return "starter_tunnel_agent_approvals" }

type enrollment struct {
	TokenHash                          string `gorm:"primaryKey"`
	TenantID, OwnerID, SiteID, AgentID string
	Generation                         int64
	Consumed                           bool
	ExpiresAt, CreatedAt               time.Time
}

func (enrollment) TableName() string { return "starter_tunnel_enrollments" }

// AgentIdentity is a machine binding loaded from the credential DB. It has no
// legacy subject and cannot be used as a human management Principal.
type AgentIdentity struct {
	TenantID   string
	SiteID     string
	AgentID    string
	Generation int64
}

// SessionReference is provided only by trusted runtime authentication adapters.
// OIDC references a live encrypted auth session; JWT uses AEAD ciphertext, never
// a raw browser credential. The gateway verifier independently reconstructs and
// validates identity; the owner string alone is never authentication evidence.
type SessionReference struct {
	Kind      string    `json:"-"`
	Reference string    `json:"-"`
	Cipher    string    `json:"-"`
	ExpiresAt time.Time `json:"-"`
}
type ticket struct {
	PageRevision                                 string
	TokenHash                                    string `gorm:"primaryKey"`
	TenantID, OwnerID, ApplicationID             string
	ApplicationVersion                           int64
	PublicHost                                   string
	SessionKind, SessionReference, SessionCipher string
	SessionExpiresAt                             time.Time
	Consumed                                     bool
	ExpiresAt, CreatedAt                         time.Time
}

func (ticket) TableName() string { return "starter_tunnel_tickets" }

type gatewaySession struct {
	TokenHash                                    string `gorm:"primaryKey"`
	TenantID, OwnerID, ApplicationID             string
	ApplicationVersion                           int64
	PublicHost                                   string
	SessionKind, SessionReference, SessionCipher string
	SessionExpiresAt                             time.Time
	ExpiresAt, CreatedAt                         time.Time
}

func (gatewaySession) TableName() string { return "starter_tunnel_sessions" }

// OwnerID pins the Application resource owner; GatewaySessionHash separately
// pins the authorized launcher session, whose owner may differ under tenant connect.
type gatewayLogoutPending struct {
	StateHash                      string `gorm:"primaryKey"`
	GatewaySessionHash             string
	ApplicationID                  string
	ApplicationVersion             int64
	PublicHost                     string
	TenantID, OwnerID              string
	CreatedAt, IssuedAt, ExpiresAt time.Time
	ConsumedAt                     *time.Time
	ConsumedToken                  *string
}

func (gatewayLogoutPending) TableName() string { return "starter_tunnel_logout_pending" }
