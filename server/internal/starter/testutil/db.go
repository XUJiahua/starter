// Package testutil provides isolated databases for the starter's integration tests.
package testutil

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	starterdb "github.com/XUJiahua/starter/server/internal/starter/dbopen"
	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/stdlib"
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
	var schema string
	if dsn != "" {
		// A cancelled query can retire the only physical connection. Set the
		// search path at startup on every replacement, including cleanup.
		cfg, err := pgx.ParseConfig(dsn)
		if err != nil {
			t.Fatal("invalid disposable PostgreSQL configuration")
		}
		schema = pgx.Identifier{"startertest_" + uuid.NewString()}.Sanitize()
		cfg.RuntimeParams["search_path"] = schema
		pool := stdlib.OpenDB(*cfg)
		t.Cleanup(func() { _ = pool.Close() })
		dialect = postgres.New(postgres.Config{Conn: pool})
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
	if dsn == "" {
		t.Cleanup(func() { _ = conn.Close() })
	} else {
		if err := db.Exec("CREATE SCHEMA " + schema).Error; err != nil {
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
