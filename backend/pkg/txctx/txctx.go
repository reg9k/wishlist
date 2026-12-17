// Package txctx carries an optional *sqlx.Tx through context.Context and
// provides a small transaction runner used by HTTP use cases that must perform
// several storage writes atomically.
package txctx

import (
	"context"

	"github.com/jmoiron/sqlx"
)

type txKey struct{}

// WithTx returns a context carrying tx.
func WithTx(ctx context.Context, tx *sqlx.Tx) context.Context {
	return context.WithValue(ctx, txKey{}, tx)
}

// FromContext returns the transaction carried by ctx, or nil.
func FromContext(ctx context.Context) *sqlx.Tx {
	if ctx == nil {
		return nil
	}
	tx, _ := ctx.Value(txKey{}).(*sqlx.Tx)
	return tx
}

// Runner executes fn inside a transaction (or just calls it when transactions
// are not available, e.g. the in-memory storage).
type Runner interface {
	WithTx(ctx context.Context, fn func(ctx context.Context) error) error
}

// NoopRunner is used for the in-memory container.
type NoopRunner struct{}

func (NoopRunner) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	return fn(ctx)
}

// SQLRunner runs fn in a real PostgreSQL transaction and exposes it through
// the context passed to fn.
type SQLRunner struct {
	db *sqlx.DB
}

func NewSQLRunner(db *sqlx.DB) *SQLRunner {
	return &SQLRunner{db: db}
}

func (r *SQLRunner) WithTx(ctx context.Context, fn func(ctx context.Context) error) error {
	// Nested runner calls join the outer transaction.
	if tx := FromContext(ctx); tx != nil {
		return fn(ctx)
	}
	tx, err := r.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(WithTx(ctx, tx)); err != nil {
		return err
	}
	return tx.Commit()
}
