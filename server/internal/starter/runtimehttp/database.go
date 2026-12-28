package runtimehttp

import (
	"fmt"
	"io"
)

// Fixed names only. Scraping cannot be queued behind a busy transaction.
func (o *Observer) writeDatabase(w io.Writer) {
	if o.database == nil {
		return
	}
	pool, locks := o.database.Stats()
	gauge := func(name string, n int) {
		fmt.Fprintf(w, "# TYPE starter_%s gauge\nstarter_%s %d\n", name, name, n)
	}
	counter := func(name string, n any) {
		fmt.Fprintf(w, "# TYPE starter_%s_total counter\nstarter_%s_total %v\n", name, name, n)
	}
	gauge("db_pool_max_open_connections", pool.MaxOpenConnections)
	gauge("db_pool_open_connections", pool.OpenConnections)
	gauge("db_pool_in_use_connections", pool.InUse)
	gauge("db_pool_idle_connections", pool.Idle)
	counter("db_pool_waits", pool.WaitCount)
	counter("db_pool_wait_seconds", pool.WaitDuration.Seconds())
	gauge("governance_lock_waiting", locks.Waiting)
	gauge("governance_lock_held", locks.Held)
	counter("governance_lock_attempts", locks.Attempts)
	counter("governance_lock_acquired", locks.Acquired)
	counter("governance_lock_acquisition_failures", locks.Failures)
	counter("governance_lock_wait_seconds", locks.WaitTime.Seconds())
	counter("governance_lock_held_seconds", locks.HoldTime.Seconds())
}
