package runtime

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"net/http"
	"sync"
	"time"

	"gorm.io/gorm"
)

// Split deployments have exactly one gateway. Hold the ownership key even
// when the online switch is off. The second key signals successful publication
// to the core; neither key is a credential or a substitute for authorization.
// The relation OID scopes both keys to this installation in the current DB.
const (
	gatewayKey  = 0x53544757
	runningKey  = 0x53544758
	relation    = "'starter_platform_modules'::regclass::oid"
	claimSQL    = "SELECT pg_catalog.pg_try_advisory_lock($1::integer," + relation + "::integer)"
	withdrawSQL = "SELECT pg_catalog.pg_advisory_unlock($1::integer," + relation + "::integer)"
	lockScope   = "locktype='advisory' AND granted AND mode='ExclusiveLock' AND objsubid=2 AND objid=" + relation +
		" AND database=(SELECT oid FROM pg_catalog.pg_database WHERE datname=current_database())"
)

var errGatewayOwner = errors.New("gateway ownership unavailable")

type gatewayOwner struct {
	conn        *sql.Conn
	lost        chan struct{}
	lose, close sync.Once
	cancel      context.CancelFunc
	watcher     sync.WaitGroup
}

func claimGateway(db *gorm.DB) (*gatewayOwner, error) {
	pool, err := db.DB()
	if err != nil || pool.Stats().MaxOpenConnections == 1 {
		return nil, errGatewayOwner
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := pool.Conn(ctx)
	if err != nil {
		return nil, errGatewayOwner
	}
	o := &gatewayOwner{conn: conn, lost: make(chan struct{})}
	var acquired bool
	// A hardened database may allow taking the marker but reject its
	// withdrawal. Check both operations before restoring the recorded state.
	const acquire = claimSQL + ` AND pg_catalog.has_function_privilege(
 'pg_catalog.pg_advisory_unlock(integer,integer)', 'EXECUTE')`
	if err = conn.QueryRowContext(ctx, acquire, gatewayKey).Scan(&acquired); err != nil || !acquired {
		o.release()
		return nil, errGatewayOwner
	}
	return o, nil
}

// The control plane must continue to serve ordinary business while the
// gateway is down. Fail closed for navigation if the marker cannot be read.
func gatewayRunning(ctx context.Context, db *gorm.DB) bool {
	const query = `SELECT EXISTS (
 SELECT 1 FROM pg_catalog.pg_locks WHERE ` + lockScope + `
 AND classid IN (?,?) GROUP BY pid HAVING count(DISTINCT classid)=2)
 AND EXISTS (SELECT 1 FROM starter_platform_modules WHERE module='tunnel' AND enabled)`
	var running bool
	return db.WithContext(ctx).Raw(query, gatewayKey, runningKey).Scan(&running).Error == nil && running
}

func (o *gatewayOwner) fail() {
	o.lose.Do(func() { close(o.lost) })
}

// Must be called once per actual publication/withdrawal. PostgreSQL session
// locks are recursive, so repeating an enable may not acquire a second time.
func (o *gatewayOwner) announce(enabled bool) error {
	if o == nil {
		return nil
	}
	query := claimSQL
	if !enabled {
		query = withdrawSQL
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	var ok bool
	if err := o.conn.QueryRowContext(ctx, query, runningKey).Scan(&ok); err != nil || !ok {
		o.fail()
		return errGatewayOwner
	}
	return nil
}

func (o *gatewayOwner) check(ctx context.Context) bool {
	check, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	var ok bool
	return o.conn.QueryRowContext(check, `SELECT EXISTS (SELECT 1 FROM pg_catalog.pg_locks WHERE `+lockScope+
		` AND classid=$1 AND pid=pg_backend_pid())`, gatewayKey).Scan(&ok) == nil && ok
}

// The dedicated session is never replaced or reacquired. Drain this gateway
// and ask starterd to exit if the ownership connection is lost. This is a
// duplicate-start guard, not distributed failover or partition fencing.
func (o *gatewayOwner) watch(s *tunnelSwitch) {
	ctx, cancel := context.WithCancel(context.Background())
	o.cancel = cancel
	o.watcher.Add(1)
	go func() {
		defer o.watcher.Done()
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-o.lost:
				s.Drain()
				return
			case <-ticker.C:
				if !o.check(ctx) && ctx.Err() == nil {
					o.fail()
				}
			}
		}
	}()
}

func (o *gatewayOwner) protect(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-o.lost:
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			next.ServeHTTP(w, r)
		}
	})
}

func (o *gatewayOwner) release() {
	if o == nil {
		return
	}
	o.close.Do(func() {
		if o.cancel != nil {
			o.cancel()
			o.watcher.Wait()
		}
		// A session-level lock may not be handed back to the shared pool.
		// Discard this physical connection even after a failed/ambiguous query.
		_ = o.conn.Raw(func(any) error { return driver.ErrBadConn })
		_ = o.conn.Close()
	})
}
