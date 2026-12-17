package postgres

import (
	"context"
	"database/sql"
	"errors"
	"time"

	subscribePkg "github.com/grulex/go-wishlist/pkg/subscribe"
	"github.com/grulex/go-wishlist/pkg/user"
	"github.com/grulex/go-wishlist/pkg/wishlist"
	"github.com/jmoiron/sqlx"
)

type Storage struct {
	db *sqlx.DB
}

type subscribePersistent struct {
	UserID     string    `db:"user_id"`
	WishlistID string    `db:"wishlist_id"`
	CreatedAt  time.Time `db:"created_at"`
}

func (s subscribePersistent) toSubscribe() *subscribePkg.Subscribe {
	return &subscribePkg.Subscribe{
		UserID:     user.ID(s.UserID),
		WishlistID: wishlist.ID(s.WishlistID),
		CreatedAt:  s.CreatedAt,
	}
}

func NewSubscribeStorage(db *sqlx.DB) *Storage {
	return &Storage{db: db}
}

func (s *Storage) Upsert(ctx context.Context, subscribe *subscribePkg.Subscribe) error {
	query := `INSERT INTO subscribe (user_id, wishlist_id, created_at)
		VALUES ($1, $2, $3)
		ON CONFLICT (user_id, wishlist_id) DO NOTHING`
	_, err := s.db.ExecContext(ctx, query, subscribe.UserID, subscribe.WishlistID, subscribe.CreatedAt)
	return err
}

func (s *Storage) Get(ctx context.Context, userID user.ID, wishlistID wishlist.ID) (*subscribePkg.Subscribe, error) {
	query := `SELECT user_id, wishlist_id, created_at FROM subscribe WHERE user_id = $1 AND wishlist_id = $2`
	row := subscribePersistent{}
	err := s.db.GetContext(ctx, &row, query, userID, wishlistID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return row.toSubscribe(), nil
}

func (s *Storage) GetByUser(ctx context.Context, userID user.ID) ([]*subscribePkg.Subscribe, error) {
	query := `SELECT user_id, wishlist_id, created_at FROM subscribe WHERE user_id = $1 ORDER BY created_at`
	rows := make([]subscribePersistent, 0)
	if err := s.db.SelectContext(ctx, &rows, query, userID); err != nil {
		return nil, err
	}
	subscribes := make([]*subscribePkg.Subscribe, 0, len(rows))
	for _, row := range rows {
		subscribes = append(subscribes, row.toSubscribe())
	}
	return subscribes, nil
}

func (s *Storage) Delete(ctx context.Context, userID user.ID, wishlistID wishlist.ID) error {
	query := `DELETE FROM subscribe WHERE user_id = $1 AND wishlist_id = $2`
	_, err := s.db.ExecContext(ctx, query, userID, wishlistID)
	return err
}
