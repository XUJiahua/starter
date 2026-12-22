package access_test

import (
	"context"
	"errors"
	. "github.com/XUJiahua/starter/server/internal/starter/access"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Two real PostgreSQL connections; barriers control the exact A/B commit boundary.
// No sleeps and no claim that a READ COMMITTED transaction pins a snapshot.
func TestCompoundSnapshotPostgresBarrier(t *testing.T) {
	if os.Getenv("STARTER_TEST_POSTGRES_DSN") == "" {
		t.Log("PostgreSQL-only barrier is executed by the mandatory postgres job")
		return
	}
	f := setup(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var schema string
	must(t, f.db.Raw("SHOW search_path").Scan(&schema).Error)
	writer, err := gorm.Open(postgres.Open(os.Getenv("STARTER_TEST_POSTGRES_DSN")), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	must(t, err)
	conn, err := writer.DB()
	must(t, err)
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	must(t, writer.Exec("SET search_path TO "+schema).Error)
	setState := func(db *gorm.DB, read, update string) error {
		return db.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
			if err := tx.Model(&identitystore.Permission{}).Where("role_id=? AND permission_key='projects.read'", f.businessRole).Update("data_range", read).Error; err != nil {
				return err
			}
			return tx.Model(&identitystore.Permission{}).Where("role_id=? AND permission_key='projects.update'", f.businessRole).Update("data_range", update).Error
		})
	}
	must(t, setState(writer, "own", "tenant")) // A: intersection own
	id := uuid.NewString()
	now := time.Now().UTC()
	must(t, f.db.Table("starter_projects").Create(map[string]any{"id": id, "tenant_id": "alpha", "owner_id": f.admin, "title": "foreign", "version": 1, "created_at": now, "updated_at": now}).Error)
	captured, committed := make(chan struct{}), make(chan error, 1)
	var once sync.Once
	hook := "access:snapshot-barrier"
	must(t, f.db.Callback().Row().After("gorm:row").Register(hook, func(tx *gorm.DB) {
		if !strings.Contains(tx.Statement.SQL.String(), "SELECT a.live") {
			return
		}
		once.Do(func() {
			close(captured)
			select {
			case e := <-committed:
				if e != nil {
					tx.AddError(e)
				}
			case <-ctx.Done():
				tx.AddError(ctx.Err())
			}
		})
	}))
	defer f.db.Callback().Row().Remove(hook)
	go func() {
		select {
		case <-captured:
			committed <- setState(writer, "tenant", "own")
		case <-ctx.Done():
			committed <- ctx.Err()
		}
	}() // B: intersection own
	principal := identity.WithPrincipal(ctx, identity.Principal{Subject: f.other})
	decision, err := NewGuard(f.db, CRUDSpec("projects")).AuthorizeAll(principal, "alpha", []string{"projects.update", "projects.read"})
	must(t, err)
	if decision.Range() != "own" {
		t.Fatal("A.update and B.read were mixed into a tenant grant")
	}
	var row struct{ Title string }
	err = decision.Constrain(f.db.Table("starter_projects")).Where("id=?", id).Take(&row).Error
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatal("foreign-owner pre-read escaped decision", row, err)
	}
	result := decision.Constrain(f.db.Table("starter_projects")).Where("id=? AND version=1", id).Updates(map[string]any{"title": "leaked", "version": 2})
	must(t, result.Error)
	if result.RowsAffected != 0 {
		t.Fatal("foreign-owner mutation escaped decision")
	}
	var original string
	must(t, f.db.Table("starter_projects").Select("title").Where("id=?", id).Scan(&original).Error)
	if original != "foreign" {
		t.Fatal("foreign row changed")
	}
}
