package postgres

import (
	"context"
	"database/sql"
	"errors"
	authPkg "github.com/grulex/go-wishlist/pkg/auth"
	"github.com/grulex/go-wishlist/pkg/user"
	"github.com/jmoiron/sqlx"
	"gopkg.in/guregu/null.v4"
	"time"
)

type authPersistent struct {
	UserID    user.ID     `db:"user_id"`
	Method    string      `db:"method"`
	SocialID  null.String `db:"social_id"`
	CreatedAt time.Time   `db:"created_at"`
	UpdatedAt time.Time   `db:"updated_at"`
}

type Storage struct {
	db *sqlx.DB
}

func NewAuthStorage(db *sqlx.DB) *Storage {
	return &Storage{db: db}
}

// StartCreateTransaction begins a registration transaction and takes a
// transaction-scoped advisory lock for the given (method, social_id). This
// replaces the old global `LOCK TABLE auth IN EXCLUSIVE MODE`, which blocked
// all auth reads for every user during any registration, and fixes the
// MustBeginTx panic / leaked transaction. The lock serialises only concurrent
// registrations of the same Telegram user, so the "check auth exists, create
// user + wishlist + auth" sequence cannot create orphan users.
func (s *Storage) StartCreateTransaction(ctx context.Context, method authPkg.Method, socialID authPkg.SocialID) (*sqlx.Tx, error) {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`, authLockKey(method, socialID)); err != nil {
		_ = tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func authLockKey(method authPkg.Method, socialID authPkg.SocialID) string {
	return "auth:" + string(method) + ":" + socialID.String
}

// UpsertByTransaction inserts the auth row; on conflict (a concurrent
// registration won) it does nothing, so the existing user_id is never
// overwritten.
func (s *Storage) UpsertByTransaction(ctx context.Context, tx *sqlx.Tx, a *authPkg.Auth) error {
	query := `
		INSERT INTO auth (
			user_id,
			method,
			social_id,
			created_at,
			updated_at
		) VALUES (
			:user_id,
			:method,
			:social_id,
			:created_at,
			:updated_at
		) ON CONFLICT (method, social_id) DO NOTHING`
	authPersistent := authPersistent{
		UserID:    a.UserID,
		Method:    string(a.Method),
		SocialID:  null.String(a.SocialID),
		CreatedAt: a.CreatedAt,
		UpdatedAt: a.UpdatedAt,
	}
	if tx == nil {
		_, err := s.db.NamedExecContext(ctx, query, authPersistent)
		return err
	}
	_, err := tx.NamedExecContext(ctx, query, authPersistent)
	return err
}

func (s *Storage) Get(ctx context.Context, method authPkg.Method, socialID authPkg.SocialID) (*authPkg.Auth, error) {
	return getAuth(ctx, s.db, method, socialID)
}

// GetByTransaction re-checks auth inside the registration transaction (after
// the per-user advisory lock has been acquired).
func (s *Storage) GetByTransaction(ctx context.Context, tx *sqlx.Tx, method authPkg.Method, socialID authPkg.SocialID) (*authPkg.Auth, error) {
	if tx == nil {
		return s.Get(ctx, method, socialID)
	}
	return getAuth(ctx, tx, method, socialID)
}

type getExecutor interface {
	GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
}

// getAuth deliberately has no FOR UPDATE: a row lock taken outside a
// transaction (autocommit) is released immediately and protected nothing.
func getAuth(ctx context.Context, q getExecutor, method authPkg.Method, socialID authPkg.SocialID) (*authPkg.Auth, error) {
	query := `SELECT * FROM auth WHERE method = $1 AND social_id = $2`
	a := &authPersistent{}
	err := q.GetContext(ctx, a, query, method, socialID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, authPkg.ErrNotFound
		}
		return nil, err
	}
	return &authPkg.Auth{
		UserID:    a.UserID,
		Method:    authPkg.Method(a.Method),
		SocialID:  authPkg.SocialID(a.SocialID),
		CreatedAt: a.CreatedAt,
		UpdatedAt: a.UpdatedAt,
	}, nil
}
