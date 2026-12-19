package tunnel

import (
	"context"
	"errors"
	"os"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// TestGatewayLogoutPendingPostgresLockWaitExpiry holds the existing
// starter_identity_settings namespace row lock in a real PostgreSQL transaction,
// waits until the pending operation is observed waiting in pg_locks, advances
// the deterministic clock across session/pending expiry, releases the lock, and
// requires rejection with no consumed pending. No broker/dial is reachable from
// the service path; the gateway pre-dial test covers response-stage 0-dial.
func TestGatewayLogoutPendingPostgresLockWaitExpiry(t *testing.T) {
	if os.Getenv("STARTER_TEST_POSTGRES_DSN") == "" {
		t.Skip("STARTER_TEST_POSTGRES_DSN required for real PostgreSQL namespace lock barrier")
	}
	for _, kind := range []string{"record", "verify", "consume"} {
		t.Run(kind, func(t *testing.T) {
			f := setupService(t)
			site := createSite(t, f, f.alice, "alpha")
			app := createApp(t, f, f.alice, site, "edge.example")
			launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
			if e != nil {
				t.Fatal(e)
			}
			gatewaySecret, e := f.s.ConsumeEntry(f.alice, launchToken(t, launch), "edge.example")
			if e != nil {
				t.Fatal(e)
			}
			base := time.Now().UTC()
			var clockMu sync.Mutex
			current := base
			gatewayLogoutClock = func() time.Time {
				clockMu.Lock()
				defer clockMu.Unlock()
				return current
			}
			defer func() {
				gatewayLogoutClock = func() time.Time { return time.Now().UTC() }
				gatewayLogoutBeforeLockTestHook = nil
			}()
			state := strings.Repeat("A", 43)
			if kind != "record" {
				if e = f.s.RecordGatewayLogoutPending(context.Background(), gatewaySecret, "edge.example", app, state, base, base.Add(2*time.Minute)); e != nil {
					t.Fatal(e)
				}
			}
			var schema string
			if e = f.db.Raw("SHOW search_path").Scan(&schema).Error; e != nil {
				t.Fatal(e)
			}
			worker := func() *gorm.DB {
				db, e := gorm.Open(postgres.Open(os.Getenv("STARTER_TEST_POSTGRES_DSN")), &gorm.Config{Logger: logger.Discard})
				if e != nil {
					t.Fatal(e)
				}
				pool, e := db.DB()
				if e != nil {
					t.Fatal(e)
				}
				pool.SetMaxOpenConns(1)
				t.Cleanup(func() { pool.Close() })
				if e = db.Exec("SET search_path TO " + schema).Error; e != nil {
					t.Fatal(e)
				}
				return db
			}
			holder, operationWorker := worker(), worker()
			locked := make(chan struct{})
			release := make(chan struct{})
			var releaseOnce sync.Once
			releaseHolder := func() { releaseOnce.Do(func() { close(release) }) }
			defer releaseHolder()
			var operationPID int
			if e = operationWorker.Raw("SELECT pg_backend_pid()").Scan(&operationPID).Error; e != nil {
				t.Fatal(e)
			}
			holderErr := make(chan error, 1)
			go func() {
				holderErr <- holder.Transaction(func(tx *gorm.DB) error {
					var singleton int
					if e := tx.Raw("SELECT singleton FROM starter_identity_settings WHERE singleton=1 FOR UPDATE").Scan(&singleton).Error; e != nil {
						return e
					}
					close(locked)
					<-release
					return errors.New("release namespace lock holder")
				})
			}()
			<-locked
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			defer cancel()
			service := NewService(operationWorker, f.s.options)
			done := make(chan error, 1)
			go func() {
				switch kind {
				case "record":
					done <- service.RecordGatewayLogoutPending(ctx, gatewaySecret, "edge.example", app, state, base, base.Add(2*time.Minute))
				case "verify":
					_, err := service.VerifyGatewayLogoutPending(ctx, gatewaySecret, "edge.example", state, "")
					done <- err
				case "consume":
					done <- service.ConsumeGatewayLogoutPending(ctx, gatewaySecret, "edge.example", state, strings.Repeat("a", 64))
				}
			}()
			deadline := time.Now().Add(5 * time.Second)
			waited := false
			for time.Now().Before(deadline) {
				var waiting int
				if e := f.db.Raw("SELECT count(*) FROM pg_stat_activity WHERE pid=? AND wait_event_type='Lock'", operationPID).Scan(&waiting).Error; e != nil {
					t.Fatal(e)
				}
				if waiting > 0 {
					waited = true
					break
				}
				select {
				case err := <-done:
					t.Fatalf("pending operation returned before lock wait: %v", err)
				default:
				}
				runtime.Gosched()
			}
			if !waited {
				t.Fatal("pending operation did not wait on namespace row lock")
			}
			clockMu.Lock()
			current = base.Add(3 * time.Minute)
			clockMu.Unlock()
			releaseHolder()
			<-holderErr
			err := <-done
			if !errors.Is(err, ErrGatewayAuthentication) {
				t.Fatalf("expired namespace wait was not rejected: %v", err)
			}
			var consumed int64
			if e := f.db.Model(&gatewayLogoutPending{}).Where("consumed_at IS NOT NULL").Count(&consumed).Error; e != nil || consumed != 0 {
				t.Fatalf("expired wait consumed pending: %d %v", consumed, e)
			}
			if kind == "record" {
				var rows int64
				if e := f.db.Model(&gatewayLogoutPending{}).Count(&rows).Error; e != nil || rows != 0 {
					t.Fatalf("expired record wait inserted pending: %d %v", rows, e)
				}
			}
		})
	}
}

func TestPGGatewayLogoutPendingIssuedAtCanonicalMicroseconds(t *testing.T) {
	if os.Getenv("STARTER_TEST_POSTGRES_DSN") == "" {
		t.Skip("STARTER_TEST_POSTGRES_DSN required for PG canonical issuedAt feedback")
	}
	f := setupService(t)
	assertGatewayLogoutPendingCanonicalOrdering(t, f)
}
