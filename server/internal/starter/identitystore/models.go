// Package identitystore contains the shared persistence boundary for identity
// governance. It does not accept HTTP claims or infer authorization from profiles.
package identitystore

import "time"

type Settings struct {
	Singleton     int `gorm:"primaryKey"`
	InitializedAt *time.Time
	Version       int64
}

func (Settings) TableName() string { return "starter_identity_settings" }

type Account struct {
	// Read-only projection from the latest external profile; no schema column.
	EmailUnverified           bool       `json:"emailUnverified" gorm:"->;-:migration"`
	ID                        string     `json:"id" gorm:"primaryKey"`
	DisplayName               *string    `json:"displayName"`
	Email                     *string    `json:"email"`
	ProfileSeenAt             *time.Time `json:"-"`
	Enabled                   bool       `json:"enabled"`
	DeletedAt                 *time.Time `json:"-"`
	Version                   int64      `json:"version"`
	PlatformAssignmentVersion int64      `json:"platformAssignmentVersion"`
	CreatedAt                 time.Time  `json:"createdAt"`
	UpdatedAt                 time.Time  `json:"updatedAt"`
}

func (Account) TableName() string { return "starter_accounts" }

type PasswordCredential struct {
	AccountID          string `gorm:"primaryKey"`
	Username           *string
	PasswordHash       string
	MustChange         bool
	TemporaryExpiresAt *time.Time
	Version            int64
	ChangedAt          time.Time
}

func (PasswordCredential) TableName() string { return "starter_password_credentials" }

type Tenant struct {
	ID          string    `json:"id" gorm:"primaryKey"`
	DisplayName string    `json:"displayName"`
	Enabled     bool      `json:"enabled"`
	Version     int64     `json:"version"`
	CreatedAt   time.Time `json:"createdAt"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

func (Tenant) TableName() string { return "starter_tenants" }

type Member struct {
	ID                        string     `json:"id" gorm:"primaryKey"`
	TenantID                  string     `json:"tenantId"`
	AccountID                 string     `json:"accountId"`
	Enabled                   bool       `json:"enabled"`
	Version                   int64      `json:"version"`
	AssignmentVersion         int64      `json:"assignmentVersion"`
	PlatformAppointedBy       *string    `json:"platformAppointedBy"`
	PlatformAppointedAt       *time.Time `json:"platformAppointedAt"`
	PlatformAppointmentReason *string    `json:"platformAppointmentReason"`
	CreatedAt                 time.Time  `json:"createdAt"`
	UpdatedAt                 time.Time  `json:"updatedAt"`
}

func (Member) TableName() string { return "starter_tenant_members" }

type Role struct {
	HeldByMe      bool              `json:"heldByMe" gorm:"-"`
	ID            string            `json:"id" gorm:"primaryKey"`
	Kind          string            `json:"kind"`
	TenantID      *string           `json:"tenantId"`
	BuiltinKey    *string           `json:"builtinKey"`
	Name          string            `json:"name"`
	CanonicalName string            `json:"-"`
	Description   string            `json:"description"`
	Enabled       bool              `json:"enabled"`
	Version       int64             `json:"version"`
	CreatedAt     time.Time         `json:"createdAt"`
	UpdatedAt     time.Time         `json:"updatedAt"`
	Permissions   map[string]string `json:"permissions" gorm:"-"`
}

func (Role) TableName() string { return "starter_roles" }

type Permission struct {
	RoleID        string `gorm:"primaryKey"`
	RoleKind      string
	PermissionKey string `gorm:"primaryKey"`
	DataRange     string
}

func (Permission) TableName() string { return "starter_role_permissions" }

type TenantAssignment struct {
	TenantID  string    `json:"tenantId"`
	MemberID  string    `json:"memberId" gorm:"primaryKey"`
	RoleID    string    `json:"roleId" gorm:"primaryKey"`
	Source    string    `json:"source"`
	GrantedBy string    `json:"grantedBy"`
	Reason    string    `json:"reason"`
	GrantedAt time.Time `json:"grantedAt"`
}

func (TenantAssignment) TableName() string { return "starter_tenant_assignments" }

type PlatformAssignment struct {
	AccountID string    `json:"accountId" gorm:"primaryKey"`
	RoleID    string    `json:"roleId" gorm:"primaryKey"`
	RoleKind  string    `json:"-"`
	Source    string    `json:"source"`
	GrantedBy string    `json:"grantedBy"`
	GrantedAt time.Time `json:"grantedAt"`
}

func (PlatformAssignment) TableName() string { return "starter_platform_assignments" }

type Provider struct {
	ID                    string            `json:"id" gorm:"primaryKey"`
	Name                  string            `json:"name"`
	Issuer                string            `json:"issuer"`
	ClientID              string            `json:"clientId"`
	ClientSecretCipher    string            `json:"-"`
	SecretKeyID           string            `json:"-"`
	Enabled               bool              `json:"enabled"`
	AllowJIT              bool              `json:"allowJit"`
	DisplayNameClaim      string            `json:"displayNameClaim"`
	EmailClaim            string            `json:"emailClaim"`
	EmailVerifiedClaim    string            `json:"emailVerifiedClaim"`
	ScopesJSON            string            `json:"-"`
	TokenAuthMethod       string            `json:"tokenAuthMethod"`
	SigningAlgsJSON       string            `json:"-"`
	AuthParamsJSON        string            `json:"-"`
	DiscoveryJSON         string            `json:"-"`
	JWKSJSON              string            `json:"-"`
	IntrospectionEndpoint *string           `json:"-"`
	SessionCheckMode      string            `json:"sessionCheckMode"`
	RenewalStatus         string            `json:"renewalStatus"`
	RenewalObservedAt     *time.Time        `json:"renewalObservedAt"`
	Version               int64             `json:"version"`
	AuthRevision          int64             `json:"authRevision"`
	LastCheckedAt         time.Time         `json:"lastCheckedAt"`
	CreatedBy             string            `json:"createdBy"`
	CreatedAt             time.Time         `json:"createdAt"`
	UpdatedAt             time.Time         `json:"updatedAt"`
	SecretConfigured      bool              `json:"secretConfigured" gorm:"-"`
	Scopes                []string          `json:"scopes" gorm:"-"`
	SigningAlgs           []string          `json:"signingAlgs" gorm:"-"`
	AuthParams            map[string]string `json:"authParams" gorm:"-"`
}

func (Provider) TableName() string { return "starter_oidc_providers" }

type ProviderCheck struct {
	ID                  string `gorm:"primaryKey"`
	ActorAccountID      string
	CandidateProviderID string
	ExpectedVersion     int64
	CandidateHMAC       string
	CandidateCipher     string
	SecretKeyID         string
	SSRFPolicyHash      string
	CheckedAt           time.Time
	ExpiresAt           time.Time
}

func (ProviderCheck) TableName() string { return "starter_oidc_provider_checks" }

type ExternalIdentity struct {
	ID                        string     `json:"id" gorm:"primaryKey"`
	AccountID                 *string    `json:"accountId"`
	ProviderID                string     `json:"providerId"`
	Issuer                    string     `json:"issuer"`
	ExternalSubject           string     `json:"-"`
	LinkState                 string     `json:"linkState"`
	Version                   int64      `json:"version"`
	ExternalDisplayName       *string    `json:"displayName"`
	ExternalEmail             *string    `json:"email"`
	ExternalEmailVerified     *bool      `json:"emailVerified"`
	ProfileSeenAt             *time.Time `json:"profileSeenAt"`
	AuthenticatedAuthRevision *int64     `json:"-"`
	AuthenticatedAt           *time.Time `json:"-"`
	CreatedAt                 time.Time  `json:"createdAt"`
	LinkedAt                  time.Time  `json:"linkedAt"`
	UnlinkedAt                *time.Time `json:"-"`
}

func (ExternalIdentity) TableName() string { return "starter_external_identities" }

type Session struct {
	AuthProfile          string     `json:"-" gorm:"default:standard"`
	TokenHash            string     `json:"-" gorm:"primaryKey"`
	AccountID            string     `json:"-"`
	Kind                 string     `json:"kind"`
	ExternalIdentityID   *string    `json:"-"`
	ProviderID           *string    `json:"-"`
	ProviderAuthRevision *int64     `json:"-"`
	AccessCipher         *string    `json:"-"`
	OIDCCheckMode        *string    `json:"-" gorm:"column:oidc_check_mode"`
	RefreshCipher        *string    `json:"-"`
	OIDCNonce            *string    `json:"-" gorm:"column:oidc_nonce"`
	OriginalAuthTime     *time.Time `json:"-"`
	Version              int64      `json:"-"`
	RefreshOwner         *string    `json:"-"`
	RefreshLeaseUntil    *time.Time `json:"-"`
	CreatedAt            time.Time  `json:"createdAt"`
	ExpiresAt            time.Time  `json:"expiresAt"`
	AbsoluteExpiresAt    time.Time  `json:"absoluteExpiresAt"`
}

func (Session) TableName() string { return "starter_sessions" }

type Flow struct {
	AuthProfile                string `gorm:"default:standard"`
	StateHash                  string `gorm:"primaryKey"`
	ProviderID                 string
	ProviderVersion            int64
	Nonce                      string
	Verifier                   string
	Purpose                    string
	InitiatorAccountID         *string
	InitiatorSessionHash       *string
	InitiatorCredentialVersion *int64
	ReauthenticatedAt          *time.Time
	CallbackVerifiedAt         *time.Time
	LinkProofCipher            *string
	ExpiresAt                  time.Time
}

func (Flow) TableName() string { return "starter_oidc_flows" }

type LogoutState struct {
	StateHash            string `gorm:"primaryKey"`
	AuthProfile          string `gorm:"default:standard"`
	ProviderID           string
	ProviderAuthRevision int64
	AccountID            string
	SessionHash          string
	CreatedAt            time.Time
	ExpiresAt            time.Time
	CompletedAt          *time.Time
	Outcome              *string
	AuditEventID         *string
}

func (LogoutState) TableName() string { return "starter_oidc_logout_states" }
