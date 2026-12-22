// Package projects is the reference business module. Every data operation requires
// a verified Principal and live tenant membership; authorization precedes pagination.
package projects

import (
	"context"
	"errors"
	authz "github.com/XUJiahua/starter/server/internal/starter/access"
	starteraudit "github.com/XUJiahua/starter/server/internal/starter/audit"
	"github.com/XUJiahua/starter/server/internal/starter/display"
	"github.com/XUJiahua/starter/server/internal/starter/listquery"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

var (
	ErrForbidden  = authz.ErrForbidden
	ErrNotFound   = errors.New("project not found")
	ErrInvalid    = errors.New("invalid request")
	ErrConflict   = errors.New("project changed; reload and retry")
	tenantPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_-]{0,99}$`)
)

type Project struct {
	ID        string        `json:"id" gorm:"primaryKey"`
	TenantID  string        `json:"tenantId"`
	OwnerID   string        `json:"ownerId"`
	Owner     display.Owner `json:"owner" gorm:"-"`
	Title     string        `json:"title"`
	Version   int64         `json:"version"`
	CreatedAt time.Time     `json:"createdAt"`
	UpdatedAt time.Time     `json:"updatedAt"`
}

func (Project) TableName() string { return "starter_projects" }

type Service struct{ db *gorm.DB }

func New(db *gorm.DB) *Service { return &Service{db: db} }

func ValidTenant(s string) bool { return tenantPattern.MatchString(s) }
func ValidScope(s string) bool  { return s == "none" || s == "own" || s == "tenant" }

func access(ctx context.Context, db *gorm.DB, tenant, action string) (identity.Principal, authz.Decision, error) {
	keys := []string{"projects." + action}
	if action == "update" || action == "delete" {
		keys = []string{"projects.read", "projects." + action}
	}
	decision, err := authz.NewGuard(db, authz.CRUDSpec("projects")).AuthorizeAll(ctx, tenant, keys)
	if errors.Is(err, authz.ErrInvalid) {
		err = ErrInvalid
	}
	return decision.Principal(), decision, err
}

func scoped(db *gorm.DB, tenant string, p identity.Principal, decision authz.Decision) *gorm.DB {
	return decision.Constrain(db)
}

type Query = listquery.Query
type PageMeta = listquery.Meta

var querySpec = listquery.Spec{Search: []string{"title"}, Sort: map[string]string{"id": "id", "title": "title", "createdAt": "created_at", "updatedAt": "updated_at"}}

func (s *Service) List(ctx context.Context, tenant string, limit, offset int) ([]Project, error) {
	rows, _, err := s.Query(ctx, tenant, Query{Limit: limit, Offset: offset})
	return rows, err
}
func (s *Service) Query(ctx context.Context, tenant string, query Query) ([]Project, PageMeta, error) {
	p, scope, err := access(ctx, s.db, tenant, "read")
	if err != nil {
		return nil, PageMeta{}, err
	}
	rows, meta, err := listquery.Page[Project](scoped(s.db.WithContext(ctx).Model(&Project{}), tenant, p, scope), query, querySpec)
	if errors.Is(err, listquery.ErrInvalid) {
		err = ErrInvalid
	}
	if err == nil {
		err = withOwners(ctx, s.db, tenant, rows)
	}
	return rows, meta, err
}

func (s *Service) Get(ctx context.Context, tenant, id string) (Project, error) {
	p, scope, err := access(ctx, s.db, tenant, "read")
	if err != nil {
		return Project{}, err
	}
	if !validID(id) {
		return Project{}, ErrInvalid
	}
	var row Project
	err = scoped(s.db.WithContext(ctx), tenant, p, scope).Where("id = ?", id).Take(&row).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return row, ErrNotFound
	}
	if err == nil {
		rows := []Project{row}
		err = withOwners(ctx, s.db, tenant, rows)
		row = rows[0]
	}
	return row, err
}

type FieldError struct{ Field string }

func (e *FieldError) Error() string { return "invalid project field" }
func (e *FieldError) Unwrap() error { return ErrInvalid }

func titleValue(title string) (string, error) {
	title = strings.TrimSpace(title)
	if !utf8.ValidString(title) || utf8.RuneCountInString(title) < 1 || utf8.RuneCountInString(title) > 200 {
		return "", &FieldError{Field: "title"}
	}
	for _, r := range title {
		if unicode.IsControl(r) {
			return "", &FieldError{Field: "title"}
		}
	}
	return title, nil
}

func audit(db *gorm.DB, tenant, actor, action, resource string) error {
	return db.Create(&starteraudit.Event{ID: uuid.NewString(), TenantID: tenant, Actor: actor, Action: action, ResourceID: resource, CreatedAt: time.Now().UTC()}).Error
}

func (s *Service) Create(ctx context.Context, tenant, title string) (Project, error) {
	var row Project
	err := s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, _, err := access(ctx, tx, tenant, "create")
		if err != nil {
			return err
		}
		title, err = titleValue(title)
		if err != nil {
			return err
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		row = Project{ID: uuid.NewString(), TenantID: tenant, OwnerID: p.Subject, Title: title, Version: 1, CreatedAt: now, UpdatedAt: now}
		if err := tx.Create(&row).Error; err != nil {
			return err
		}
		return audit(tx, tenant, p.Subject, "project.create", row.ID)
	})
	if err == nil {
		err = ownerOf(ctx, s.db, tenant, &row)
	}
	return row, err
}

func (s *Service) Update(ctx context.Context, tenant, id, title string, version int64) (Project, error) {
	var row Project
	err := s.mutate(ctx, tenant, id, version, "update", func(tx *gorm.DB, current Project, decision authz.Decision) error {
		clean, err := titleValue(title)
		if err != nil {
			return err
		}
		result := decision.Constrain(tx).Model(&Project{}).Where("id = ? AND tenant_id = ? AND version = ?", id, tenant, version).Updates(map[string]interface{}{"title": clean, "version": version + 1, "updated_at": time.Now().UTC().Truncate(time.Microsecond)})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConflict
		}
		if err := decision.Constrain(tx).Where("id = ? AND tenant_id = ?", id, tenant).Take(&row).Error; err != nil {
			return err
		}
		return audit(tx, tenant, currentActor(ctx), "project.update", id)
	})
	if err == nil {
		err = ownerOf(ctx, s.db, tenant, &row)
	}
	return row, err
}

func currentActor(ctx context.Context) string { p, _ := identity.FromContext(ctx); return p.Subject }

func (s *Service) Delete(ctx context.Context, tenant, id string, version int64) error {
	return s.mutate(ctx, tenant, id, version, "delete", func(tx *gorm.DB, _ Project, decision authz.Decision) error {
		result := decision.Constrain(tx).Where("id = ? AND tenant_id = ? AND version = ?", id, tenant, version).Delete(&Project{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return ErrConflict
		}
		return audit(tx, tenant, currentActor(ctx), "project.delete", id)
	})
}

func (s *Service) mutate(ctx context.Context, tenant, id string, version int64, action string, run func(*gorm.DB, Project, authz.Decision) error) error {
	return s.db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		p, scope, err := access(ctx, tx, tenant, action)
		if err != nil {
			return err
		}
		if version < 1 {
			return ErrInvalid
		}
		var row Project
		err = scoped(tx, tenant, p, scope).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id = ?", id).Take(&row).Error
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if row.Version != version {
			return ErrConflict
		}
		return run(tx, row, scope)
	})
}

// withOwners attaches tenant-scoped owner display names to rows already read under authorization.
func withOwners(ctx context.Context, db *gorm.DB, tenant string, rows []Project) error {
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
func ownerOf(ctx context.Context, db *gorm.DB, tenant string, row *Project) error {
	rows := []Project{*row}
	if err := withOwners(ctx, db, tenant, rows); err != nil {
		return err
	}
	*row = rows[0]
	return nil
}
