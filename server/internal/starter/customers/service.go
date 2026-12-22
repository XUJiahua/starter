// Package customers is a private tenant/owner-scoped business module.
package customers

import (
	"context"
	"errors"
	authz "github.com/XUJiahua/starter/server/internal/starter/access"
	starteraudit "github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/display"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/XUJiahua/starter/server/internal/starter/listquery"
	"github.com/XUJiahua/starter/server/internal/starter/projects"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

var ErrForbidden = authz.ErrForbidden
var ErrNotFound = errors.New("customer not found")
var ErrInvalid = errors.New("invalid customer request")
var ErrConflict = errors.New("customer changed; refresh and retry")

type Record struct {
	ID        string        `json:"id" gorm:"primaryKey"`
	TenantID  string        `json:"tenantId"`
	OwnerID   string        `json:"ownerId"`
	Owner     display.Owner `json:"owner" gorm:"-"`
	Name      string        `json:"name"`
	Phone     string        `json:"phone"`
	Version   int64         `json:"version"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
	DeletedAt *time.Time    `json:"-"`
}

func (Record) TableName() string { return "starter_customers" }

type Service struct{ db *gorm.DB }

func New(db *gorm.DB) *Service {
	return &Service{db: db.Session(&gorm.Session{Logger: logger.Discard})}
}
func validID(id string) bool {
	u, e := uuid.Parse(id)
	return e == nil && u != uuid.Nil && u.String() == id
}
func ValidSubject(subject string) bool {
	return strings.HasPrefix(subject, "gva:") && validID(strings.TrimPrefix(subject, "gva:"))
}
func validText(s string, min, max int) bool {
	if !utf8.ValidString(s) || s != strings.TrimSpace(s) || utf8.RuneCountInString(s) < min || utf8.RuneCountInString(s) > max {
		return false
	}
	for _, r := range s {
		if unicode.IsControl(r) {
			return false
		}
	}
	return true
}
func ValidData(name, phone string) bool { return validText(name, 1, 200) && validText(phone, 0, 64) }

type FieldError struct{ Field string }

func (e *FieldError) Error() string { return "invalid customer field" }
func (e *FieldError) Unwrap() error { return ErrInvalid }
func validateData(name, phone string) error {
	if !validText(name, 1, 200) {
		return &FieldError{Field: "name"}
	}
	if !validText(phone, 0, 64) {
		return &FieldError{Field: "phone"}
	}
	return nil
}

// ValidateOwner is used only by the offline import; it never grants access.
func ValidateOwner(ctx context.Context, db *gorm.DB, tenant, subject string) error {
	if !projects.ValidTenant(tenant) || !ValidSubject(subject) {
		return ErrInvalid
	}
	_, err := authz.NewGuard(db, authz.CRUDSpec("customers")).AuthorizeAll(identity.WithPrincipal(ctx, identity.Principal{Subject: subject}), tenant, []string{"customers.read"})
	return err
}

func access(ctx context.Context, db *gorm.DB, tenant, action string) (identity.Principal, authz.Decision, error) {
	keys := []string{"customers." + action}
	if action == "update" || action == "delete" {
		keys = []string{"customers.read", "customers." + action}
	}
	decision, err := authz.NewGuard(db, authz.CRUDSpec("customers")).AuthorizeAll(ctx, tenant, keys)
	if errors.Is(err, authz.ErrInvalid) {
		err = ErrInvalid
	}
	return decision.Principal(), decision, err
}
func scoped(db *gorm.DB, tenant string, p identity.Principal, decision authz.Decision) *gorm.DB {
	return decision.Constrain(db).Where("deleted_at IS NULL")
}
func Audit(tx *gorm.DB, tenant, actor, action, id string) error {
	return tx.Create(&starteraudit.Event{ID: uuid.NewString(), TenantID: tenant, Actor: actor, Action: action, ResourceID: id, CreatedAt: time.Now().UTC()}).Error
}

// Query selects only within the single authorized read Decision.
type Query = listquery.Query
type PageMeta = listquery.Meta

var querySpec = listquery.Spec{Search: []string{"name"}, Sort: map[string]string{"id": "id", "name": "name", "createdAt": "created_at", "updatedAt": "updated_at"}}

func (s *Service) List(ctx context.Context, tenant string, limit, offset int) ([]Record, error) {
	rows, _, err := s.Query(ctx, tenant, Query{Limit: limit, Offset: offset})
	return rows, err
}
func (s *Service) Query(ctx context.Context, tenant string, q Query) ([]Record, PageMeta, error) {
	p, scope, err := access(ctx, s.db, tenant, "read")
	if err != nil {
		return nil, PageMeta{}, err
	}
	rows, meta, err := listquery.Page[Record](scoped(s.db.WithContext(ctx), tenant, p, scope), q, querySpec)
	if errors.Is(err, listquery.ErrInvalid) {
		err = ErrInvalid
	}
	if err == nil {
		err = withOwners(ctx, s.db, tenant, rows)
	}
	return rows, meta, err
}
func (s *Service) Get(ctx context.Context, tenant, id string) (Record, error) {
	p, scope, e := access(ctx, s.db, tenant, "read")
	if e != nil {
		return Record{}, e
	}
	if !validID(id) {
		return Record{}, ErrInvalid
	}
	var row Record
	e = scoped(s.db.WithContext(ctx), tenant, p, scope).Where("id=?", id).Take(&row).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		e = ErrNotFound
	}
	if e == nil {
		rows := []Record{row}
		e = withOwners(ctx, s.db, tenant, rows)
		row = rows[0]
	}
	return row, e
}
func (s *Service) Create(ctx context.Context, tenant, name, phone string) (Record, error) {
	var row Record
	e := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, _, e := access(ctx, tx, tenant, "create")
		if e != nil {
			return e
		}
		if e = validateData(name, phone); e != nil {
			return e
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		row = Record{ID: uuid.NewString(), TenantID: tenant, OwnerID: p.Subject, Name: name, Phone: phone, Version: 1, CreatedAt: now, UpdatedAt: now}
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		return Audit(tx, tenant, p.Subject, "customer.create", row.ID)
	})
	if e == nil {
		e = ownerOf(ctx, s.db, tenant, &row)
	}
	return row, e
}
func (s *Service) Update(ctx context.Context, tenant, id, name, phone string, version int64) (Record, error) {
	return s.change(ctx, tenant, id, name, phone, version, false)
}
func (s *Service) Delete(ctx context.Context, tenant, id string, version int64) (Record, error) {
	return s.change(ctx, tenant, id, "", "", version, true)
}
func (s *Service) change(ctx context.Context, tenant, id, name, phone string, version int64, remove bool) (Record, error) {
	var row Record
	e := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		actionKey := "update"
		if remove {
			actionKey = "delete"
		}
		p, scope, e := access(ctx, tx, tenant, actionKey)
		if e != nil {
			return e
		}
		if !validID(id) || version < 1 {
			return ErrInvalid
		}
		if !remove {
			if e = validateData(name, phone); e != nil {
				return e
			}
		}
		e = scoped(tx, tenant, p, scope).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if e != nil {
			return e
		}
		if row.Version != version {
			return ErrConflict
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		changes := map[string]any{"version": version + 1, "updated_at": now}
		action := "customer.update"
		if remove {
			changes["deleted_at"] = now
			row.DeletedAt = &now
			action = "customer.delete"
		} else {
			changes["name"] = name
			changes["phone"] = phone
			row.Name = name
			row.Phone = phone
		}
		result := scope.Constrain(tx).Model(&Record{}).Where("id=? AND tenant_id=? AND version=? AND deleted_at IS NULL", id, tenant, version).Updates(changes)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConflict
		}
		row.Version++
		row.UpdatedAt = now
		return Audit(tx, tenant, p.Subject, action, id)
	})
	if e == nil {
		e = ownerOf(ctx, s.db, tenant, &row)
	}
	return row, e
}

// withOwners attaches tenant-scoped owner display names to rows already read under authorization.
func withOwners(ctx context.Context, db *gorm.DB, tenant string, rows []Record) error {
	subjects := make([]string, len(rows))
	for i := range rows {
		subjects[i] = rows[i].OwnerID
	}
	owners, err := display.Owners(ctx, db, tenant, subjects)
	if err != nil {
		return err
	}
	for i := range rows {
		rows[i].Owner = owners[rows[i].OwnerID]
	}
	return nil
}

// ownerOf attaches the owner display to a row this caller just wrote, so write responses match reads.
func ownerOf(ctx context.Context, db *gorm.DB, tenant string, row *Record) error {
	rows := []Record{*row}
	if err := withOwners(ctx, db, tenant, rows); err != nil {
		return err
	}
	*row = rows[0]
	return nil
}
