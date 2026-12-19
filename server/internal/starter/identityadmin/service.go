// Package identityadmin owns the five identity concepts and their transaction
// invariants. HTTP adapters and offline initialization use the same service.
package identityadmin

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"sort"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/access"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identity"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/requestmeta"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

type Service struct {
	db             *gorm.DB
	catalog        access.Catalog
	localProvision bool
	localLogin     bool
	externalLogin  bool
}

func New(db *gorm.DB, catalog access.Catalog, mode string, allowLocal bool) *Service {
	return &Service{identitystore.Quiet(db), catalog, mode != "oidc", allowLocal, mode != "local"}
}
func (s *Service) DB() *gorm.DB            { return s.db }
func (s *Service) Catalog() access.Catalog { return s.catalog }

func text(value string, min, max int) bool {
	if !utf8.ValidString(value) || utf8.RuneCountInString(value) < min || utf8.RuneCountInString(value) > max || strings.TrimSpace(value) != value {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func reasonOK(v string) bool { return text(v, 1, 500) }
func accountID(ctx context.Context) (string, error) {
	p, e := identity.FromContext(ctx)
	if e != nil {
		return "", e
	}
	return access.SubjectUUID(p.Subject)
}
func isUUID(id string) bool {
	u, e := uuid.Parse(id)
	return e == nil && u != uuid.Nil && u.String() == id
}
func (s *Service) keys(tenant string) []string {
	out := []string{}
	for _, m := range s.catalog.Modules {
		for _, p := range m.Permissions {
			if (tenant == "") == strings.HasPrefix(p.Key, "platform.") {
				out = append(out, p.Key)
			}
		}
	}
	return out
}
func (s *Service) effective(ctx context.Context, db *gorm.DB, tenant string) (map[string]string, error) {
	id, err := accountID(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := identitystore.Snapshot(ctx, db, id, tenant, s.keys(tenant))
	if err != nil {
		return nil, access.ErrUnavailable
	}
	if len(rows) == 0 || rows[0].Live != 1 {
		return nil, identity.ErrUnauthenticated
	}
	out := map[string]string{}
	for _, r := range rows {
		p, ok := s.catalog.Permission(r.PermissionKey)
		if !ok {
			continue
		}
		valid := false
		for _, v := range p.Ranges {
			valid = valid || v == r.DataRange
		}
		if valid && access.Rank(r.DataRange) > access.Rank(out[r.PermissionKey]) {
			out[r.PermissionKey] = r.DataRange
		}
	}
	return out, nil
}
func (s *Service) require(ctx context.Context, db *gorm.DB, tenant string, keys ...string) (map[string]string, error) {
	e, err := s.effective(ctx, db, tenant)
	if err != nil {
		return nil, err
	}
	for _, k := range keys {
		if access.Rank(e[k]) == 0 {
			return nil, access.ErrForbidden
		}
	}
	return e, nil
}

// Require is for adapters of provider governance; it never trusts capabilities.
func (s *Service) Require(ctx context.Context, tx *gorm.DB, tenant string, keys ...string) error {
	_, err := s.require(ctx, tx, tenant, keys...)
	return err
}
func (s *Service) bounded(permissions, effective map[string]string, tenant string) error {
	for k, v := range permissions {
		p, ok := s.catalog.Permission(k)
		valid := false
		for _, r := range p.Ranges {
			valid = valid || r == v
		}
		if !ok || !valid || (tenant == "") != strings.HasPrefix(k, "platform.") {
			return access.Because("range_invalid", access.ErrInvalid)
		}
		if access.Rank(v) > access.Rank(effective[k]) {
			return access.ErrForbidden
		}
	}
	return nil
}
func (s *Service) role(db *gorm.DB, tenant, id string) (identitystore.Role, error) {
	var r identitystore.Role
	q := db.Where("id=? AND kind='tenant' AND tenant_id=?", id, tenant)
	if tenant == "" {
		q = db.Where("id=? AND kind='platform'", id)
	}
	if err := q.Take(&r).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return r, access.ErrNotFound
		}
		return r, err
	}
	r.Permissions = map[string]string{}
	var ps []identitystore.Permission
	if err := db.Where("role_id=?", r.ID).Find(&ps).Error; err != nil {
		return r, err
	}
	for _, p := range ps {
		r.Permissions[p.PermissionKey] = p.DataRange
	}
	return r, nil
}
func (s *Service) writePermissions(tx *gorm.DB, r identitystore.Role) error {
	if err := tx.Where("role_id=?", r.ID).Delete(&identitystore.Permission{}).Error; err != nil {
		return err
	}
	keys := make([]string, 0, len(r.Permissions))
	for k := range r.Permissions {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if err := tx.Create(&identitystore.Permission{RoleID: r.ID, RoleKind: r.Kind, PermissionKey: k, DataRange: r.Permissions[k]}).Error; err != nil {
			return err
		}
	}
	return nil
}

type auditEvent struct {
	ID         string `gorm:"primaryKey"`
	TenantID   *string
	Actor      string
	AuthMethod string
	Action     string
	ResourceID string
	Source     string
	Reason     string
	BeforeJSON string
	AfterJSON  string
	RequestID  string
	TraceID    string
	SpanID     string
	CreatedAt  time.Time
}

func (auditEvent) TableName() string { return "starter_identity_audit_events" }

// Audit accepts explicit scrubbed summaries ONLY, never request DTOs, credentials
// or provider/session models. A failed insert aborts the caller's transaction.
func Audit(ctx context.Context, tx *gorm.DB, tenant, action, resource, source, reason string, before, after any) error {
	return AuditEventWithID(ctx, tx, "", tenant, action, resource, source, reason, before, after)
}

// AuditEventWithID is Audit with a caller-selected ID so a transactional row
// (such as a consumed logout state) can bind exactly to the audit event it
// committed with. An empty id allocates a fresh UUID.
func AuditEventWithID(ctx context.Context, tx *gorm.DB, id, tenant, action, resource, source, reason string, before, after any) error {
	p, err := identity.FromContext(ctx)
	actor := "operator"
	if err == nil {
		actor = p.Subject
	}
	method := identity.Authentication(ctx).Kind
	if method == "" {
		method = "operator"
	}
	ids := requestmeta.From(ctx)
	b, err := json.Marshal(before)
	if err != nil {
		return err
	}
	a, err := json.Marshal(after)
	if err != nil {
		return err
	}
	var tid *string
	if tenant != "" {
		tid = &tenant
	}
	if id == "" {
		id = uuid.NewString()
	}
	return tx.Create(&auditEvent{ID: id, TenantID: tid, Actor: actor, AuthMethod: method, Action: action, ResourceID: resource, Source: source, Reason: reason, BeforeJSON: string(b), AfterJSON: string(a), RequestID: ids.RequestID, TraceID: ids.TraceID, SpanID: ids.SpanID, CreatedAt: identitystore.Now()}).Error
}

var usernamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{4,63}$`)

func PasswordHash(password string) (string, error) {
	if len(password) < 12 || len(password) > 72 || !utf8.ValidString(password) {
		return "", access.Because("password_policy", access.ErrInvalid)
	}
	for _, r := range password {
		if unicode.IsControl(r) {
			return "", access.Because("password_policy", access.ErrInvalid)
		}
	}
	hash, e := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
	return string(hash), e
}

// AccountInput is the HTTP DTO for local account creation. TemporaryPassword is
// never decoded from clients: online creation generates it, and only the offline
// first-administrator Init (and in-process fixtures) supply one.
type AccountInput struct {
	Username          string `json:"username"`
	DisplayName       string `json:"displayName"`
	Email             string `json:"email"`
	TemporaryPassword string `json:"-"`
	Reason            string `json:"reason"`
}

// CreatedAccount carries the generated temporary password exactly once, in the
// creation response. It is not persisted in clear, logged or audited.
type CreatedAccount struct {
	identitystore.Account
	TemporaryPassword string `json:"temporaryPassword"`
}

func (s *Service) newAccount(tx *gorm.DB, in AccountInput, hash string) (identitystore.Account, error) {
	now := identitystore.Now()
	a := identitystore.Account{ID: uuid.NewString(), Enabled: true, Version: 1, PlatformAssignmentVersion: 1, CreatedAt: now, UpdatedAt: now}
	if in.DisplayName != "" {
		a.DisplayName = &in.DisplayName
	}
	if in.Email != "" {
		a.Email = &in.Email
	}
	if err := tx.Create(&a).Error; err != nil {
		return a, err
	}
	expiry := now.Add(24 * time.Hour)
	c := identitystore.PasswordCredential{AccountID: a.ID, Username: &in.Username, PasswordHash: hash, MustChange: true, TemporaryExpiresAt: &expiry, Version: 1, ChangedAt: now}
	if err := tx.Create(&c).Error; err != nil {
		return a, access.ErrConflict
	}
	return a, nil
}
func validateAccount(in AccountInput) bool {
	return usernamePattern.MatchString(in.Username) && text(in.DisplayName, 0, 100) && text(in.Email, 0, 320) && reasonOK(in.Reason)
}
func (s *Service) CreateAccount(ctx context.Context, tenant string, in AccountInput) (CreatedAccount, error) {
	var out CreatedAccount
	if !s.localProvision || !validateAccount(in) {
		return out, access.ErrInvalid
	}
	if in.TemporaryPassword == "" {
		generated, err := TemporaryPassword()
		if err != nil {
			return out, err
		}
		in.TemporaryPassword = generated
	}
	keys := []string{"accounts.create", "members.read", "members.manage"}
	if tenant == "" {
		keys = []string{"platform.accounts.read", "platform.accounts.create"}
	}
	if _, err := s.require(ctx, s.db, tenant, keys...); err != nil {
		return out, err
	}
	hash, err := PasswordHash(in.TemporaryPassword)
	if err != nil {
		return out, err
	}
	err = identitystore.Locked(ctx, s.db, func(tx *gorm.DB) error {
		keys := []string{"accounts.create", "members.read", "members.manage"}
		if tenant == "" {
			keys = []string{"platform.accounts.read", "platform.accounts.create"}
		}
		if _, e := s.require(ctx, tx, tenant, keys...); e != nil {
			return e
		}
		a, e := s.newAccount(tx, in, hash)
		if e != nil {
			return e
		}
		out = CreatedAccount{Account: a, TemporaryPassword: in.TemporaryPassword}
		return Audit(ctx, tx, tenant, "account.create", a.ID, scopeSource(tenant), in.Reason, nil, map[string]any{"accountId": a.ID, "localCredential": true})
	})
	if err != nil {
		return CreatedAccount{}, err
	}
	return out, nil
}
func scopeSource(tenant string) string {
	if tenant == "" {
		return "platform"
	}
	return "tenant"
}
