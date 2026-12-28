package identitystore

import (
	"context"
	"errors"
	"time"

	"github.com/XUJiahua/starter/server/internal/starter/dbmetrics"
	"github.com/XUJiahua/starter/server/internal/starter/identity"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"gorm.io/gorm/logger"
)

var (
	ErrInvalid     = errors.New("invalid identity request")
	ErrForbidden   = errors.New("permission denied")
	ErrConflict    = errors.New("identity changed; reload and retry")
	ErrNotFound    = errors.New("identity resource not found")
	ErrUnavailable = errors.New("identity storage unavailable")
)

// LiveLookupError classifies a failed lookup of a required identity row.
// Missing evidence of a live credential ends authentication. An unreadable
// store also blocks the request, but does not prove the session expired.
func LiveLookupError(err, unavailable error) error {
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return identity.ErrUnauthenticated
	}
	return unavailable
}

func Now() time.Time             { return time.Now().UTC().Truncate(time.Microsecond) }
func Quiet(db *gorm.DB) *gorm.DB { return db.Session(&gorm.Session{Logger: logger.Discard}) }

// Locked serializes ALL governance writes, including authentication finalization.
// No network or expensive password hashing may run inside this callback.
// SQLite BEGIN IMMEDIATE acquires its writer reservation before any reads.
func Locked(ctx context.Context, db *gorm.DB, fn func(*gorm.DB) error) error {
	attempt := dbmetrics.Begin(db)
	defer attempt.Finish()
	db = Quiet(db).WithContext(ctx)
	if db.Dialector.Name() == "sqlite" {
		return db.Connection(func(conn *gorm.DB) (err error) {
			conn = conn.Session(&gorm.Session{SkipDefaultTransaction: true})
			attempt.Waiting()
			if err = conn.Exec("BEGIN IMMEDIATE").Error; err != nil {
				return err
			}
			attempt.Acquired()
			committed := false
			defer func() {
				if !committed {
					_ = conn.Exec("ROLLBACK").Error
				}
			}()
			var settings Settings
			if err = conn.Where("singleton=1").Take(&settings).Error; err != nil {
				return err
			}
			if err = fn(conn); err != nil {
				return err
			}
			if err = conn.Exec("COMMIT").Error; err != nil {
				return err
			}
			committed = true
			return nil
		})
	}
	return db.Transaction(func(tx *gorm.DB) error {
		var settings Settings
		attempt.Waiting()
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).Where("singleton=1").Take(&settings).Error; err != nil {
			return err
		}
		attempt.Acquired()
		return fn(tx)
	})
}
