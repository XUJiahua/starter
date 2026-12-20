package oidcauth

import (
	"context"
	"errors"
	"net/url"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/identitystore"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/migrate"
	"github.com/flipped-aurora/gin-vue-admin/server/internal/starter/passwordauth"
	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Real PostgreSQL namespace-lock barrier: hold the existing singleton settings
// row lock used by identitystore.Locked, launch every operation concurrently,
// wait until PostgreSQL reports all of them waiting on that row, then release.
// No sleeps approximate ordering and no serial replay stands in for concurrency.
func pgBarrierDatabase(t *testing.T) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("STARTER_TEST_POSTGRES_DSN")
	if dsn == "" {
		t.Skip("STARTER_TEST_POSTGRES_DSN required for real PostgreSQL barrier oracle")
	}
	base, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	basePool, err := base.DB()
	if err != nil {
		t.Fatal(err)
	}
	schema := "logout_" + strings.ReplaceAll(uuid.NewString(), "-", "")
	if err := base.Exec("CREATE SCHEMA " + schema).Error; err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := base.Exec("DROP SCHEMA " + schema + " CASCADE").Error; err != nil {
			t.Error(err)
		}
		_ = basePool.Close()
	})
	withPath := dsn
	if u, err := url.Parse(dsn); err == nil && u.Scheme != "" {
		q := u.Query()
		q.Set("search_path", schema)
		u.RawQuery = q.Encode()
		withPath = u.String()
	} else {
		withPath = dsn + " search_path=" + schema
	}
	db, err := gorm.Open(postgres.Open(withPath), &gorm.Config{Logger: logger.Discard})
	if err != nil {
		t.Fatal(err)
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	pool.SetMaxOpenConns(8)
	t.Cleanup(func() { _ = pool.Close() })
	if err := db.Exec("SELECT 1").Error; err != nil {
		t.Fatal(err)
	}
	var current string
	if err := db.Raw("SELECT current_schema()").Scan(&current).Error; err != nil || current != schema {
		t.Fatalf("test connection not isolated in schema: %q %v", current, err)
	}
	must(t, migrate.Install(context.Background(), db))
	return db
}

func pgLogoutFixture(t *testing.T) (*fixture, *gorm.DB) {
	t.Helper()
	db := pgBarrierDatabase(t)
	f := setupDatabase(t, db, []string{"openid", "profile", "email", "offline_access"}, false)
	return f, db
}

// runWithLogoutBarrier synchronizes every operation at the package-private test
// seam immediately before identitystore.Locked, then releases all of them to
// contend on the real PostgreSQL settings-row lock. No sleeps, no serial replay.
func runWithLogoutBarrier(t *testing.T, _ *gorm.DB, operations ...func() error) []error {
	t.Helper()
	var mu sync.Mutex
	ready := 0
	allReady := make(chan struct{})
	release := make(chan struct{})
	unifiedLogoutTestHook = func(context.Context) {
		mu.Lock()
		ready++
		if ready == len(operations) {
			close(allReady)
		}
		mu.Unlock()
		<-release
	}
	defer func() { unifiedLogoutTestHook = nil }()
	results := make([]error, len(operations))
	var wg sync.WaitGroup
	for i, op := range operations {
		wg.Add(1)
		go func(i int, op func() error) {
			defer wg.Done()
			results[i] = op()
		}(i, op)
	}
	select {
	case <-allReady:
	case <-time.After(15 * time.Second):
		unifiedLogoutTestHook = nil
		close(release)
		wg.Wait()
		t.Fatal("operations did not reach the pre-lock barrier")
	}
	close(release)
	wg.Wait()
	return results
}

func TestPGLogoutStateCheckConstraints(t *testing.T) {
	f, _ := pgLogoutFixture(t)
	assertLogoutStateCheckConstraints(t, f)
}

func TestPGUnifiedLogoutTwoBeginsSerializeToSinglePendingAndOldStateFails(t *testing.T) {
	f, db := pgLogoutFixture(t)
	login := f.login(0)
	targets := make([]LogoutTarget, 2)
	results := runWithLogoutBarrier(t, db,
		func() error {
			target, err := f.auth.BeginUnifiedLogout(context.Background(), login.Token)
			targets[0] = target
			return err
		},
		func() error {
			target, err := f.auth.BeginUnifiedLogout(context.Background(), login.Token)
			targets[1] = target
			return err
		},
	)
	for i, err := range results {
		if err != nil {
			t.Fatalf("begin %d failed under serialized namespace lock: %v", i, err)
		}
	}
	var pending int64
	must(t, db.Model(&identitystore.LogoutState{}).Where("auth_profile='standard' AND completed_at IS NULL").Count(&pending).Error)
	if pending != 1 {
		t.Fatalf("concurrent begins left %d pending states", pending)
	}
	var row identitystore.LogoutState
	must(t, db.Where("auth_profile='standard' AND completed_at IS NULL").Take(&row).Error)
	oldIndex, currentIndex := 0, 1
	if passwordauth.Hash(targets[0].State) == row.StateHash {
		oldIndex, currentIndex = 1, 0
	}
	if passwordauth.Hash(targets[currentIndex].State) != row.StateHash {
		t.Fatal("pending row does not match either returned state")
	}
	if err := f.auth.CompleteUnifiedLogout(context.Background(), login.Token, targets[oldIndex].State, targets[oldIndex].State); !errors.Is(err, ErrLogoutStateUnavailable) && !errors.Is(err, ErrLogoutStateConsumed) {
		t.Fatalf("superseded old state completed: %v", err)
	}
	_ = f.row(login.Token)
	must(t, f.auth.CompleteUnifiedLogout(context.Background(), login.Token, targets[currentIndex].State, targets[currentIndex].State))
	var sessions, audits int64
	must(t, db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(login.Token)).Count(&sessions).Error)
	must(t, db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits).Error)
	if sessions != 0 || audits != 1 {
		t.Fatalf("unexpected session/audit counts after concurrent begins: %d/%d", sessions, audits)
	}
}

func TestPGUnifiedLogoutBeginVsCompleteBarrier(t *testing.T) {
	f, db := pgLogoutFixture(t)
	login := f.login(0)
	old, err := f.auth.BeginUnifiedLogout(context.Background(), login.Token)
	must(t, err)
	var newTarget LogoutTarget
	results := runWithLogoutBarrier(t, db,
		func() error {
			var err error
			newTarget, err = f.auth.BeginUnifiedLogout(context.Background(), login.Token)
			return err
		},
		func() error {
			return f.auth.CompleteUnifiedLogout(context.Background(), login.Token, old.State, old.State)
		},
	)
	beginErr, completeErr := results[0], results[1]
	if beginErr == nil && completeErr == nil {
		t.Fatal("Begin and old-state Complete both succeeded")
	}
	var audits, sessions, pending int64
	must(t, db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits).Error)
	must(t, db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(login.Token)).Count(&sessions).Error)
	must(t, db.Model(&identitystore.LogoutState{}).Where("auth_profile='standard' AND completed_at IS NULL").Count(&pending).Error)
	if completeErr == nil {
		// Complete won first: old state completed, session removed, audit once, new Begin rejected.
		if beginErr == nil || audits != 1 || sessions != 0 || pending != 0 {
			t.Fatalf("Complete-first invariant failed: begin=%v complete=%v audits=%d sessions=%d pending=%d", beginErr, completeErr, audits, sessions, pending)
		}
		// Old state cannot complete again (already consumed).
		if err := f.auth.CompleteUnifiedLogout(context.Background(), login.Token, old.State, old.State); !errors.Is(err, ErrLogoutStateConsumed) {
			t.Fatalf("consumed old state replay accepted: %v", err)
		}
	} else {
		// Begin won first: old state superseded and cannot complete afterward; new state remains pending.
		if beginErr != nil || audits != 0 || sessions != 1 || pending != 1 || newTarget.State == "" {
			t.Fatalf("Begin-first invariant failed: begin=%v complete=%v audits=%d sessions=%d pending=%d", beginErr, completeErr, audits, sessions, pending)
		}
		if err := f.auth.CompleteUnifiedLogout(context.Background(), login.Token, old.State, old.State); !errors.Is(err, ErrLogoutStateUnavailable) && !errors.Is(err, ErrLogoutStateConsumed) {
			t.Fatalf("old state completed after reinit commit: %v", err)
		}
		_ = f.row(login.Token)
		must(t, f.auth.CompleteUnifiedLogout(context.Background(), login.Token, newTarget.State, newTarget.State))
	}
}

func TestPGUnifiedLogoutTwoCompletesAndAuditRollbackBarrier(t *testing.T) {
	f, db := pgLogoutFixture(t)
	login := f.login(0)
	target, err := f.auth.BeginUnifiedLogout(context.Background(), login.Token)
	must(t, err)
	results := runWithLogoutBarrier(t, db,
		func() error {
			return f.auth.CompleteUnifiedLogout(context.Background(), login.Token, target.State, target.State)
		},
		func() error {
			return f.auth.CompleteUnifiedLogout(context.Background(), login.Token, target.State, target.State)
		},
	)
	success := 0
	for _, err := range results {
		if err == nil {
			success++
		} else if !errors.Is(err, ErrLogoutStateConsumed) && !errors.Is(err, ErrLogoutStateUnavailable) {
			t.Fatalf("unexpected loser error: %v", err)
		}
	}
	var audits int64
	must(t, db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits).Error)
	if success != 1 || audits != 1 {
		t.Fatalf("two completes invariant failed: success=%d audits=%d", success, audits)
	}

	// Audit failure in the same locked transaction must roll back state+session.
	login2 := f.login(0)
	target2, err := f.auth.BeginUnifiedLogout(context.Background(), login2.Token)
	must(t, err)
	const hook = "logout:audit-rollback"
	must(t, db.Callback().Create().Before("gorm:create").Register(hook, func(tx *gorm.DB) {
		if tx.Statement.Table == "starter_identity_audit_events" {
			tx.AddError(errors.New("fixture audit failure"))
		}
	}))
	results = runWithLogoutBarrier(t, db,
		func() error {
			return f.auth.CompleteUnifiedLogout(context.Background(), login2.Token, target2.State, target2.State)
		},
		func() error {
			return f.auth.CompleteUnifiedLogout(context.Background(), login2.Token, target2.State, target2.State)
		},
	)
	// Remove the hook before verifying the retry path.
	if err := db.Callback().Create().Remove(hook); err != nil {
		t.Fatal(err)
	}
	for _, err := range results {
		if err == nil {
			t.Fatal("audit failure returned success")
		}
	}
	var st identitystore.LogoutState
	must(t, db.Where("state_hash=?", passwordauth.Hash(target2.State)).Take(&st).Error)
	var survives int64
	must(t, db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(login2.Token)).Count(&survives).Error)
	if st.CompletedAt != nil || st.Outcome != nil || st.AuditEventID != nil || survives != 1 {
		t.Fatalf("audit failure did not roll back state/session: %+v session=%d", st, survives)
	}
	var audits2 int64
	must(t, db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits2).Error)
	if audits2 != audits {
		t.Fatal("audit failure left a successful logout audit")
	}
	must(t, f.auth.CompleteUnifiedLogout(context.Background(), login2.Token, target2.State, target2.State))
	must(t, db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(login2.Token)).Count(&survives).Error)
	must(t, db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits2).Error)
	if survives != 0 || audits2 != audits+1 {
		t.Fatalf("retry after audit rollback failed: sessions=%d audits=%d", survives, audits2)
	}
}

func TestPGUnifiedLogoutLockWaitCrossExpiryAndBeginLiveRecheck(t *testing.T) {
	f, db := pgLogoutFixture(t)
	base := identitystore.Now()
	var clockMu sync.Mutex
	current := base
	unifiedLogoutClock = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return current
	}
	defer func() { unifiedLogoutClock = identitystore.Now }()
	advance := func(d time.Duration) {
		clockMu.Lock()
		current = current.Add(d)
		clockMu.Unlock()
	}

	// Complete blocked before taking the lock: the clock crosses the 5-minute
	// server state TTL while waiting; after lock acquisition it must reject with
	// no session deletion and no success audit.
	login := f.login(0)
	target, err := f.auth.BeginUnifiedLogout(context.Background(), login.Token)
	must(t, err)
	entered := make(chan struct{})
	release := make(chan struct{})
	unifiedLogoutTestHook = func(context.Context) {
		close(entered)
		<-release
	}
	errCh := make(chan error, 1)
	go func() {
		errCh <- f.auth.CompleteUnifiedLogout(context.Background(), login.Token, target.State, target.State)
	}()
	<-entered
	advance(6 * time.Minute)
	close(release)
	err = <-errCh
	unifiedLogoutTestHook = nil
	if !errors.Is(err, ErrLogoutStateUnavailable) && !errors.Is(err, ErrLogoutStateConsumed) {
		t.Fatalf("expiry crossed while waiting for lock was accepted: %v", err)
	}
	var sessions, audits int64
	must(t, db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(login.Token)).Count(&sessions).Error)
	must(t, db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits).Error)
	if sessions != 1 || audits != 0 {
		t.Fatalf("expired wait mutated session/audit: sessions=%d audits=%d", sessions, audits)
	}

	// Begin rechecks live session expiry inside the lock: wait-crossing session
	// expiry must reject without creating a logout state.
	login2 := f.login(0)
	unifiedLogoutTestHook = func(context.Context) { advance(24 * time.Hour) }
	if _, err := f.auth.BeginUnifiedLogout(context.Background(), login2.Token); !errors.Is(err, ErrUnauthenticated) {
		t.Fatalf("expired session accepted after lock wait: %v", err)
	}
	unifiedLogoutTestHook = nil
	var states int64
	must(t, db.Model(&identitystore.LogoutState{}).Where("session_hash=?", passwordauth.Hash(login2.Token)).Count(&states).Error)
	if states != 0 {
		t.Fatalf("expired live recheck created state for session: %d", states)
	}

	// Second session-absent transaction uses fresh time too: session disappears
	// before callback; clock crosses pending expiry when the fallback transaction
	// is entered; it must reject, not record session-absent success/consume.
	clockMu.Lock()
	current = base
	clockMu.Unlock()
	login3 := f.login(0)
	target3, err := f.auth.BeginUnifiedLogout(context.Background(), login3.Token)
	must(t, err)
	if err := db.Where("token_hash=?", passwordauth.Hash(login3.Token)).Delete(&identitystore.Session{}).Error; err != nil {
		t.Fatal(err)
	}
	var calls atomic.Int32
	unifiedLogoutTestHook = func(context.Context) {
		if calls.Add(1) == 2 {
			advance(6 * time.Minute)
		}
	}
	err = f.auth.CompleteUnifiedLogout(context.Background(), login3.Token, target3.State, target3.State)
	unifiedLogoutTestHook = nil
	if errors.Is(err, ErrLogoutSessionAbsent) || err == nil {
		t.Fatalf("second session-absent transaction accepted expired state: %v", err)
	}
	var state3 identitystore.LogoutState
	if err := db.Where("state_hash=?", passwordauth.Hash(target3.State)).Take(&state3).Error; err == nil && state3.CompletedAt != nil {
		t.Fatal("expired second session-absent transaction completed state")
	}
	var audits3 int64
	must(t, db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&audits3).Error)
	if audits3 != audits {
		t.Fatalf("expired second transaction wrote success audit: %d", audits3)
	}
}

func TestPGUnifiedLogoutExpiredBoundSessionIsSafeSessionAbsent(t *testing.T) {
	for _, tc := range []struct {
		name    string
		updates func(time.Time) map[string]any
	}{
		{"idle-expiry", func(now time.Time) map[string]any {
			return map[string]any{"created_at": now.Add(-3 * time.Hour), "expires_at": now.Add(-time.Hour)}
		}},
		{"absolute-expiry", func(now time.Time) map[string]any {
			return map[string]any{"created_at": now.Add(-4 * time.Hour), "expires_at": now.Add(-3 * time.Hour), "absolute_expires_at": now.Add(-2 * time.Hour)}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, db := pgLogoutFixture(t)
			first := f.login(0)
			other := f.login(0)
			if first.Token == other.Token {
				t.Fatal("fixture did not create distinct sessions")
			}
			target, e := f.auth.BeginUnifiedLogout(context.Background(), first.Token)
			must(t, e)
			now := identitystore.Now()
			if e := db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(first.Token)).Updates(tc.updates(now)).Error; e != nil {
				t.Fatal(e)
			}
			beforeAudits := int64(0)
			must(t, db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&beforeAudits).Error)
			if e := f.auth.CompleteUnifiedLogout(context.Background(), first.Token, target.State, target.State); !errors.Is(e, ErrLogoutSessionAbsent) {
				t.Fatalf("expired bound session did not map to safe session-absent: %v", e)
			}
			var st identitystore.LogoutState
			must(t, db.Where("state_hash=?", passwordauth.Hash(target.State)).Take(&st).Error)
			if st.CompletedAt == nil || st.Outcome == nil || *st.Outcome != "session-absent" || st.AuditEventID != nil {
				t.Fatalf("expired bound session state: %+v", st)
			}
			var afterAudits, firstRows, otherRows int64
			must(t, db.Table("starter_identity_audit_events").Where("action='session.logout'").Count(&afterAudits).Error)
			must(t, db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(first.Token)).Count(&firstRows).Error)
			must(t, db.Model(&identitystore.Session{}).Where("token_hash=?", passwordauth.Hash(other.Token)).Count(&otherRows).Error)
			if afterAudits != beforeAudits || firstRows != 1 || otherRows != 1 {
				t.Fatalf("expired session mutation: audits %d->%d firstRows=%d otherRows=%d", beforeAudits, afterAudits, firstRows, otherRows)
			}
			if e := f.auth.CompleteUnifiedLogout(context.Background(), first.Token, target.State, target.State); !errors.Is(e, ErrLogoutStateConsumed) {
				t.Fatalf("consumed expired-session state replay accepted: %v", e)
			}
		})
	}
}
