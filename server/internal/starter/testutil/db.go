// Package testutil provides isolated databases for the starter's integration tests.
package testutil

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	starterdb "github.com/flipped-aurora/gin-vue-admin/server/internal/starter/dbopen"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func Open(t *testing.T) *gorm.DB {
	t.Helper()
	return open(t, nil)
}

// OpenSQLiteSnapshot copies an immutable, test-owned baseline into a fresh
// database before opening it. Open itself always keeps its empty-DB contract.
func OpenSQLiteSnapshot(t *testing.T, snapshot []byte) *gorm.DB {
	t.Helper()
	if os.Getenv("STARTER_TEST_POSTGRES_DSN") != "" || !bytes.HasPrefix(snapshot, []byte("SQLite format 3\x00")) {
		t.Fatal("owned SQLite snapshot required")
	}
	return open(t, snapshot)
}

func open(t *testing.T, snapshot []byte) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("STARTER_TEST_POSTGRES_DSN")
	path := filepath.Join(t.TempDir(), "starter.sqlite")
	if snapshot != nil {
		if err := os.WriteFile(path, snapshot, 0600); err != nil {
			t.Fatal(err)
		}
	}
	var dialect gorm.Dialector = starterdb.SQLite(path)
	if dsn != "" {
		dialect = postgres.Open(dsn)
	}
	db, err := gorm.Open(dialect, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	conn, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	conn.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = conn.Close() })
	if dsn != "" {
		schema := "startertest_" + uuid.New().String()
		schema = "\"" + schema + "\""
		if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
			t.Fatal(err)
		}
		if err := db.Exec("SET search_path TO " + schema).Error; err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := db.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
				t.Error(err)
			}
		})
	}
	return db
}
