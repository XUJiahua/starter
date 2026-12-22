//go:build starter_e2e

package main

import (
	"context"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"gorm.io/gorm"
	"path/filepath"
	"testing"
	"time"
)

func TestRealEntryCurrentSchemaForeignKeys(t *testing.T) {
	db, err := openFixtureDatabase(filepath.Join(t.TempDir(), "entry.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if err = migrate.Install(context.Background(), db); err != nil {
		t.Fatal(err)
	}
	pool.SetConnMaxLifetime(time.Nanosecond)
	for i := 0; i < 3; i++ {
		var enabled int
		if err = db.Raw("PRAGMA foreign_keys").Scan(&enabled).Error; err != nil || enabled != 1 {
			t.Fatal(enabled, err)
		}
		err = db.Transaction(func(tx *gorm.DB) error {
			return tx.Exec("INSERT INTO starter_role_permissions(role_id,role_kind,permission_key,data_range) VALUES('missing-role','tenant','projects.read','own')").Error
		})
		if err == nil {
			t.Fatal("real entry accepted orphan in transaction after recycling")
		}
	}
	if err = migrate.Check(context.Background(), db); err != nil {
		t.Fatal(err)
	}
}
