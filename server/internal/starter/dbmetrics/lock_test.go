package dbmetrics_test

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/dbmetrics"
	"github.com/XUJiahua/starter/server/internal/starter/identitystore"
	"github.com/XUJiahua/starter/server/internal/starter/migrate"
	"github.com/XUJiahua/starter/server/internal/starter/testutil"
	"gorm.io/gorm"
)

func TestPoolWaitIsNotGovernanceContention(t *testing.T) {
	parent := testutil.Open(t)
	if err := migrate.Install(t.Context(), parent); err != nil {
		t.Fatal(err)
	}
	db, m, err := dbmetrics.Instrument(parent)
	if err != nil {
		t.Fatal(err)
	}
	// A separate service created with the parent DB is outside this observer.
	if err := identitystore.Locked(t.Context(), parent, func(*gorm.DB) error { return nil }); err != nil {
		t.Fatal(err)
	}
	reject := errors.New("rollback")
	err = identitystore.Locked(t.Context(), identitystore.Quiet(db), func(tx *gorm.DB) error {
		ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
		defer cancel()
		done := make(chan error, 1)
		go func() {
			done <- identitystore.Locked(ctx, db, func(*gorm.DB) error { return errors.New("unexpected lock") })
		}()
		for {
			pool, locks := m.Stats()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if pool.WaitCount > 0 && locks.Attempts == 2 {
				if pool.InUse != 1 || locks.Held != 1 || locks.Waiting != 0 || locks.Acquired != 1 {
					return errors.New("unexpected lock accounting")
				}
				break
			}
			runtime.Gosched()
		}
		cancel()
		if !errors.Is(<-done, context.Canceled) {
			return errors.New("pool waiter did not return cancellation")
		}
		return reject
	})
	if !errors.Is(err, reject) {
		t.Fatal(err)
	}
	pool, locks := m.Stats()
	if locks.Attempts != 2 || locks.Acquired != 1 || locks.Failures != 1 || locks.Held != 0 || locks.Waiting != 0 ||
		locks.WaitTime <= 0 || locks.HoldTime <= 0 || pool.WaitDuration <= 0 || pool.InUse != 0 {
		t.Fatalf("after rollback pool=%+v locks=%+v", pool, locks)
	}
}

func TestPostgresWaitingForSingleton(t *testing.T) {
	parent := testutil.Open(t)
	if parent.Dialector.Name() != "postgres" {
		t.Skip("PostgreSQL row lock")
	}
	if err := migrate.Install(t.Context(), parent); err != nil {
		t.Fatal(err)
	}
	db, m, err := dbmetrics.Instrument(parent)
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(2)
	pool.SetMaxIdleConns(2)
	var schema string
	if err := db.Raw("SELECT quote_ident(current_schema())").Scan(&schema).Error; err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	err = identitystore.Locked(ctx, db, func(*gorm.DB) error {
		// The fixture scopes its first connection to a unique schema. Install
		// that same scope on the second connection before contending.
		if err := db.WithContext(ctx).Exec("SET search_path TO " + schema).Error; err != nil {
			return err
		}
		go func() { done <- identitystore.Locked(ctx, db, func(*gorm.DB) error { return nil }) }()
		for {
			pool, locks := m.Stats()
			if ctx.Err() != nil {
				return ctx.Err()
			}
			if locks.Waiting == 1 && locks.Held == 1 && pool.InUse == 2 {
				return nil
			}
			runtime.Gosched()
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	_, locks := m.Stats()
	if locks.Acquired != 2 || locks.Waiting != 0 || locks.Held != 0 || locks.Failures != 0 || locks.WaitTime <= 0 {
		t.Fatalf("lock counters %+v", locks)
	}
}
