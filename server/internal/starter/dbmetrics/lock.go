// Package dbmetrics observes the application's existing connection pool and
// governance lock. It does not log SQL, start goroutines or acquire connections.
package dbmetrics

import (
	"database/sql"
	"maps"
	"sync"
	"time"

	"gorm.io/gorm"
)

const name = "starter:dbmetrics"

type LockStats struct {
	Attempts, Acquired, Failures uint64
	Waiting, Held                int
	WaitTime, HoldTime           time.Duration
}

type Metrics struct {
	pool  *sql.DB
	mu    sync.Mutex
	locks LockStats
}

// Instrument installs a GORM plugin on a private session before constructing
// any services. Session clones (including worker contexts) share the observer,
// while a second runtime on the same caller-supplied DB has independent counts.
func Instrument(db *gorm.DB) (*gorm.DB, *Metrics, error) {
	pool, err := db.DB()
	if err != nil {
		return nil, nil, err
	}
	scoped := db.Session(&gorm.Session{NewDB: true})
	scoped.Plugins = maps.Clone(db.Plugins)
	metrics := &Metrics{pool: pool}
	if err := scoped.Use(metrics); err != nil {
		return nil, nil, err
	}
	return scoped, metrics, nil
}

func (*Metrics) Name() string              { return name }
func (*Metrics) Initialize(*gorm.DB) error { return nil }

func (m *Metrics) Stats() (sql.DBStats, LockStats) {
	pool := m.pool.Stats()
	m.mu.Lock()
	defer m.mu.Unlock()
	return pool, m.locks
}

// Attempt measures acquisition SQL separately from connection checkout.
// The holding interval includes the transaction's commit or rollback.
type Attempt struct {
	m             *Metrics
	waiting, held time.Time
}

func Begin(db *gorm.DB) Attempt {
	m, _ := db.Plugins[name].(*Metrics)
	if m != nil {
		m.mu.Lock()
		m.locks.Attempts++
		m.mu.Unlock()
	}
	return Attempt{m: m}
}

func (a *Attempt) Waiting() {
	if a.m == nil {
		return
	}
	a.m.mu.Lock()
	a.m.locks.Waiting++
	a.waiting = time.Now()
	a.m.mu.Unlock()
}

func (a *Attempt) Acquired() {
	if a.m == nil {
		return
	}
	now := time.Now()
	m := a.m
	m.mu.Lock()
	m.locks.Waiting--
	m.locks.WaitTime += now.Sub(a.waiting)
	m.locks.Acquired++
	m.locks.Held++
	a.held = now
	m.mu.Unlock()
}

func (a *Attempt) Finish() {
	if a.m == nil {
		return
	}
	now := time.Now()
	m := a.m
	m.mu.Lock()
	defer m.mu.Unlock()
	if !a.held.IsZero() {
		m.locks.Held--
		m.locks.HoldTime += now.Sub(a.held)
		return
	}
	m.locks.Failures++
	if !a.waiting.IsZero() {
		m.locks.Waiting--
		m.locks.WaitTime += now.Sub(a.waiting)
	}
}
