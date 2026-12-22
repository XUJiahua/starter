package tunnel

import (
	"context"
	"errors"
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

func TestOwnerQuotasAcrossSitesPostgresBarrier(t *testing.T) {
	if os.Getenv("STARTER_TEST_POSTGRES_DSN") == "" {
		t.Skip("mandatory PG gate owns the two-site quota barrier")
	}
	for _, kind := range []string{"pending16", "active64"} {
		t.Run(kind, func(t *testing.T) {
			f := setupService(t)
			siteA := createSite(t, f, f.alice, "alpha")
			siteB := createSite(t, f, f.alice, "alpha")
			apps := []Application{createApp(t, f, f.alice, siteA, "edge.example"), createApp(t, f, f.alice, siteB, "other.example")}
			principal, _ := identity.FromContext(f.alice)
			table := ticket{}.TableName()
			limit := int64(16)
			tokens := []string{}
			if kind == "pending16" {
				for range 15 {
					if _, e := f.s.Launch(f.alice, "alpha", apps[0].ID, 1, fixtureReference()); e != nil {
						t.Fatal("quota seed failed")
					}
				}
			} else {
				table = gatewaySession{}.TableName()
				limit = 64
				for range 63 {
					now := time.Now().UTC()
					row := gatewaySession{TokenHash: tokenHash("gateway", uuid.NewString()), TenantID: "alpha", OwnerID: principal.Subject, ApplicationID: apps[0].ID, ApplicationVersion: 1, PublicHost: apps[0].PublicHost, SessionKind: "oidc", SessionReference: strings.Repeat("a", 64), SessionExpiresAt: now.Add(10 * time.Minute), ExpiresAt: now.Add(10 * time.Minute), CreatedAt: now}
					if e := f.db.Create(&row).Error; e != nil {
						t.Fatal("quota seed failed")
					}
				}
				for _, app := range apps {
					launch, e := f.s.Launch(f.alice, "alpha", app.ID, 1, fixtureReference())
					if e != nil {
						t.Fatal("entry seed failed")
					}
					tokens = append(tokens, launchToken(t, launch))
				}
			}
			var schema string
			if e := f.db.Raw("SHOW search_path").Scan(&schema).Error; e != nil {
				t.Fatal("fixture search path unavailable")
			}
			workers := []*gorm.DB{}
			for range 2 {
				db, e := gorm.Open(postgres.Open(os.Getenv("STARTER_TEST_POSTGRES_DSN")), &gorm.Config{Logger: logger.Discard})
				if e != nil {
					t.Fatal("independent PG worker unavailable")
				}
				pool, e := db.DB()
				if e != nil {
					t.Fatal("worker pool unavailable")
				}
				pool.SetMaxOpenConns(1)
				t.Cleanup(func() { pool.Close() })
				if e = db.Exec("SET search_path TO " + schema).Error; e != nil {
					t.Fatal("worker schema unavailable")
				}
				workers = append(workers, db)
			}
			ctx, cancel := context.WithTimeout(f.alice, 15*time.Second)
			defer cancel()
			counted := make(chan struct{})
			release := make(chan struct{})
			var once sync.Once
			defer once.Do(func() { close(release) })
			if e := workers[0].Callback().Query().After("gorm:query").Register("tunnel:quota-barrier", func(tx *gorm.DB) {
				if tx.Statement.Table == table && strings.Contains(strings.ToLower(tx.Statement.SQL.String()), "count(") {
					close(counted)
					select {
					case <-release:
					case <-ctx.Done():
						tx.AddError(ctx.Err())
					}
				}
			}); e != nil {
				t.Fatal(e)
			}
			var secondPID int
			if e := workers[1].Raw("SELECT pg_backend_pid()").Scan(&secondPID).Error; e != nil {
				t.Fatal("worker identity unavailable")
			}
			operation := func(index int) error {
				s := NewService(workers[index], f.s.options)
				if kind == "pending16" {
					_, e := s.Launch(ctx, "alpha", apps[index].ID, 1, fixtureReference())
					return e
				}
				_, e := s.ConsumeEntry(ctx, tokens[index], apps[index].PublicHost)
				return e
			}
			first := make(chan error, 1)
			second := make(chan error, 1)
			go func() { first <- operation(0) }()
			select {
			case <-counted:
			case <-ctx.Done():
				t.Fatal("first quota count barrier not reached")
			}
			go func() { second <- operation(1) }()
			waited := false
			finishedEarly := false
			var secondResult error
			until := time.Now().Add(3 * time.Second)
			for !waited && !finishedEarly && time.Now().Before(until) {
				select {
				case secondResult = <-second:
					finishedEarly = true
				default:
					if e := f.db.Raw("SELECT COALESCE(bool_or(wait_event_type='Lock' AND query LIKE '%pg_advisory_xact_lock%'),FALSE) FROM pg_stat_activity WHERE pid=?", secondPID).Scan(&waited).Error; e != nil {
						t.Error("backend wait observation failed")
						finishedEarly = true
					}
					if !waited && !finishedEarly {
						time.Sleep(time.Millisecond)
					}
				}
			}
			once.Do(func() { close(release) })
			var firstResult error
			select {
			case firstResult = <-first:
			case <-ctx.Done():
				t.Fatal("first worker did not join")
			}
			if !finishedEarly {
				select {
				case secondResult = <-second:
				case <-ctx.Done():
					t.Fatal("second worker did not join")
				}
			}
			var count int64
			if e := f.db.Table(table).Where("owner_id = ? AND expires_at > ?", principal.Subject, time.Now().UTC()).Count(&count).Error; e != nil {
				t.Fatal("quota count unavailable")
			}
			if !waited || firstResult != nil || !errors.Is(secondResult, ErrCapacity) || count != limit {
				t.Fatal("cross-site owner quota did not serialize/admit exactly one")
			}
			t.Logf("twoSites=true independentWorkers=2 observedAdvisoryLockWait=%t admitted=1 rejected=1 count=%d limit=%d", waited, count, limit)
		})
	}
}
