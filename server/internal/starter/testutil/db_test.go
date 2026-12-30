package testutil

import (
	"os"
	"testing"

	"gorm.io/gorm"
)

func TestPostgresFixtureReconnect(t *testing.T) {
	if os.Getenv("STARTER_TEST_POSTGRES_DSN") == "" {
		t.Skip("disposable PostgreSQL required")
	}
	first, second := Open(t), Open(t)
	type session struct {
		PID       int `gorm:"column:pid"`
		Namespace string
		Marker    int
	}
	for i, db := range []*gorm.DB{first, second} {
		if err := db.Exec("CREATE TABLE reconnect_probe AS SELECT ?::int AS marker", i+1).Error; err != nil {
			t.Fatal(err)
		}
	}
	read := func(db *gorm.DB) session {
		t.Helper()
		var s session
		if err := db.Raw("SELECT pg_backend_pid() AS pid, current_schema() AS namespace, marker FROM reconnect_probe").Scan(&s).Error; err != nil {
			t.Fatal(err)
		}
		return s
	}
	before := read(first)
	pool, err := first.DB()
	if err != nil {
		t.Fatal(err)
	}
	// Force the idle connection to close without changing the single-connection limit.
	pool.SetMaxIdleConns(0)
	pool.SetMaxIdleConns(1)
	after, peer := read(first), read(second)
	if before.PID <= 0 || after.PID <= 0 || before.PID == after.PID || before.Namespace != after.Namespace || after.Namespace == peer.Namespace || after.Marker != 1 || peer.Marker != 2 {
		t.Fatalf("unexpected fixture identities: before=%+v after=%+v peer=%+v", before, after, peer)
	}
}
