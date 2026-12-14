package tunnel

import (
	"context"
	"database/sql"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
)

// This private test adapter delegates every actual query and transaction to the
// fixture's existing one-connection PG pool; only successful Commit completion
// is observed, just like the SQLite test's real Raw COMMIT callback.
type approvalCommitPool struct {
	gorm.ConnPool
	after func()
}
type approvalCommitTx struct {
	gorm.ConnPool
	gorm.TxCommitter
	after func()
}

func (p approvalCommitPool) BeginTx(ctx context.Context, opts *sql.TxOptions) (gorm.ConnPool, error) {
	tx, err := p.ConnPool.(gorm.TxBeginner).BeginTx(ctx, opts)
	if err != nil {
		return nil, err
	}
	return &approvalCommitTx{ConnPool: tx, TxCommitter: tx, after: p.after}, nil
}
func (t approvalCommitTx) Commit() error {
	err := t.TxCommitter.Commit()
	if err == nil {
		t.after()
	}
	return err
}
func approvalCommitBoundary(t *testing.T, db *gorm.DB, after func()) *gorm.DB {
	t.Helper()
	if db.Dialector.Name() != "postgres" {
		t.Fatal("unsupported commit-boundary fixture")
	}
	pool, err := db.DB()
	if err != nil {
		t.Fatal(err)
	}
	wrapped, err := gorm.Open(postgres.New(postgres.Config{Conn: approvalCommitPool{ConnPool: pool, after: after}}), &gorm.Config{Logger: db.Logger, DisableAutomaticPing: true})
	if err != nil {
		t.Fatal(err)
	}
	return wrapped
}
