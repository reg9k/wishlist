package postgres

import (
	"context"
	"database/sql"
	"errors"
	filePkg "github.com/grulex/go-wishlist/pkg/file"
	"github.com/grulex/go-wishlist/pkg/txctx"
	userPkg "github.com/grulex/go-wishlist/pkg/user"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
	"github.com/jmoiron/sqlx"
)

// dbExecutor is implemented by both *sqlx.DB and *sqlx.Tx, so the same storage
// code runs on the pool or inside a transaction (see WithWishlistLock).
type dbExecutor interface {
	GetContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
	SelectContext(ctx context.Context, dest interface{}, query string, args ...interface{}) error
	ExecContext(ctx context.Context, query string, args ...interface{}) (sql.Result, error)
	NamedExecContext(ctx context.Context, query string, arg interface{}) (sql.Result, error)
}

type Storage struct {
	db *sqlx.DB
	// exec is the transaction-bound executor when this Storage was created by
	// WithWishlistLock/UpdateWithDefaultInvariant; nil means "use db".
	exec dbExecutor
}

func NewImageStorage(db *sqlx.DB) *Storage {
	return &Storage{db: db, exec: db}
}

func (s *Storage) q(ctx context.Context) dbExecutor {
	if tx := txctx.FromContext(ctx); tx != nil {
		return tx
	}
	if s.exec != nil {
		return s.exec
	}
	return s.db
}

const upsertWishlistQuery = `INSERT INTO wishlist (
		id,
		user_id,
		is_default,
		show_rating,
		title,
		image_id,
		description,
		is_archived,
		created_at,
		updated_at
	) VALUES (
		:id,
		:user_id,
		:is_default,
		:show_rating,
		:title,
		:image_id,
		:description,
		:is_archived,
		:created_at,
		:updated_at
	) ON CONFLICT (id) DO UPDATE SET
		is_default = :is_default,
		show_rating = :show_rating,
		title = :title,
		image_id = :image_id,
		description = :description,
		is_archived = :is_archived,
		updated_at = :updated_at`

func (s *Storage) Upsert(ctx context.Context, w *wishlistPkg.Wishlist) error {
	wishlistPersistent := wishlistPersistent{}.FromWishlist(w)
	_, err := s.q(ctx).NamedExecContext(ctx, upsertWishlistQuery, wishlistPersistent)
	return err
}

// UpsertByTransaction creates the wishlist inside the registration transaction.
func (s *Storage) UpsertByTransaction(ctx context.Context, tx *sqlx.Tx, w *wishlistPkg.Wishlist) error {
	if tx == nil {
		return s.Upsert(ctx, w)
	}
	_, err := tx.NamedExecContext(ctx, upsertWishlistQuery, wishlistPersistent{}.FromWishlist(w))
	return err
}

// UpdateWithDefaultInvariant updates a wishlist while maintaining the
// invariant "exactly one default wishlist per user":
//   - setting is_default=true clears the flag on the user's other wishlists;
//   - the current default cannot be unset (is_default=false is ignored for it),
//     so a user can never end up without a default wishlist.
//
// A per-user advisory lock serialises concurrent default changes.
func (s *Storage) UpdateWithDefaultInvariant(ctx context.Context, w *wishlistPkg.Wishlist) error {
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`, "wishlist_user:"+string(w.UserID)); err != nil {
		return err
	}

	var currentDefault bool
	err = tx.GetContext(ctx, &currentDefault, `SELECT is_default FROM wishlist WHERE id = $1`, string(w.ID))
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return err
	}
	if err == nil && currentDefault && !w.IsDefault {
		// Never let the only default wishlist be unset through an update.
		w.IsDefault = true
	}
	if w.IsDefault {
		if _, err = tx.ExecContext(ctx,
			`UPDATE wishlist SET is_default = false, updated_at = $3 WHERE user_id = $1 AND id <> $2 AND is_default`,
			string(w.UserID), string(w.ID), w.UpdatedAt,
		); err != nil {
			return err
		}
	}

	wishlistPersistent := wishlistPersistent{}.FromWishlist(w)
	if _, err = tx.NamedExecContext(ctx, upsertWishlistQuery, wishlistPersistent); err != nil {
		return err
	}
	return tx.Commit()
}

func (s *Storage) Get(ctx context.Context, id wishlistPkg.ID) (*wishlistPkg.Wishlist, error) {
	query := `SELECT * FROM wishlist WHERE id = $1`
	w := &wishlistPersistent{}
	err := s.q(ctx).GetContext(ctx, w, query, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, wishlistPkg.ErrNotFound
		}
		return nil, err
	}

	return w.ToWishlist(), nil
}

func (s *Storage) GetByUserID(ctx context.Context, userID userPkg.ID) ([]*wishlistPkg.Wishlist, error) {
	query := `SELECT * FROM wishlist WHERE user_id = $1`
	wishlistsPersistent := make([]*wishlistPersistent, 0)
	err := s.q(ctx).SelectContext(ctx, &wishlistsPersistent, query, userID)
	if err != nil {
		return nil, err
	}
	wishlists := make([]*wishlistPkg.Wishlist, 0)
	for _, w := range wishlistsPersistent {
		wishlists = append(wishlists, w.ToWishlist())
	}

	return wishlists, nil
}

func (s *Storage) GetWishlistItems(ctx context.Context, wishlistID wishlistPkg.ID, limit, offset uint) (items []*wishlistPkg.Item, haveMore bool, err error) {
	itemsPersistent := make([]*itemPersistent, 0)
	query := `SELECT ` + itemColumns + ` FROM wishlist_item WHERE wishlist_id = $1 ORDER BY position ASC, created_at ASC LIMIT $2 OFFSET $3`
	err = s.q(ctx).SelectContext(ctx, &itemsPersistent, query, wishlistID, limit+1, offset)
	if err != nil {
		return nil, false, err
	}
	items = make([]*wishlistPkg.Item, 0, limit)
	hasMore := false
	for i, itemPersistent := range itemsPersistent {
		if i == int(limit) {
			hasMore = true
			break
		}
		items = append(items, itemPersistent.ToItem())
	}

	return items, hasMore, nil
}

// upsertItemQuery inserts a new item (position = MAX(position)+1 when position
// is not explicitly positive) or updates booking fields of an existing one.
// New-item insert must be called under WithWishlistLock so the MAX(position)
// computation is serialised per wishlist.
const upsertItemQuery = `INSERT INTO wishlist_item (
		wishlist_id,
		product_id,
		is_booking_available,
		is_booked_by,
		created_at,
		updated_at,
		position
	) VALUES (
		:wishlist_id,
		:product_id,
		:is_booking_available,
		:is_booked_by,
		:created_at,
		:updated_at,
		CASE WHEN :position > 0 THEN :position ELSE COALESCE((SELECT MAX(position) FROM wishlist_item WHERE wishlist_id = :wishlist_id), 0) + 1 END
	) ON CONFLICT (wishlist_id, product_id) DO UPDATE SET
		is_booking_available = :is_booking_available,
		is_booked_by = :is_booked_by,
		updated_at = :updated_at`

func (s *Storage) UpsertWishlistItem(ctx context.Context, item *wishlistPkg.Item) error {
	itemPersistent := itemPersistent{}.FromItem(item)
	_, err := s.q(ctx).NamedExecContext(ctx, upsertItemQuery, itemPersistent)
	return err
}

// DeleteWishlistItem removes the item and, in the same transaction, deletes
// the rows that only existed for it, in FK-safe order:
//  1. wishlist_item (nothing else happens if the item did not exist);
//  2. product, if no wishlist_item references it any more;
//  3. image, if neither product nor wishlist references it (images are shared
//     by copied products, so a shared image is kept);
//  4. file, if no other postgres-stored image references it.
//
// The product FK is RESTRICT, so the item must be deleted before the product.
func (s *Storage) DeleteWishlistItem(ctx context.Context, itemID wishlistPkg.ItemID) error {
	if tx := txctx.FromContext(ctx); tx != nil {
		return deleteWishlistItemAndCleanup(ctx, tx, itemID)
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err = deleteWishlistItemAndCleanup(ctx, tx, itemID); err != nil {
		return err
	}
	return tx.Commit()
}

func deleteWishlistItemAndCleanup(ctx context.Context, tx *sqlx.Tx, itemID wishlistPkg.ItemID) error {
	res, err := tx.ExecContext(ctx,
		`DELETE FROM wishlist_item WHERE wishlist_id = $1 AND product_id = $2`,
		itemID.WishlistID, itemID.ProductID)
	if err != nil {
		return err
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		// Idempotent delete: an unknown item must not trigger cleanup of an
		// unrelated (possibly orphan) product with the same id.
		return nil
	}

	var imageID sql.NullString
	err = tx.QueryRowContext(ctx,
		`DELETE FROM product p
		  WHERE p.id = $1
		    AND NOT EXISTS (SELECT 1 FROM wishlist_item wi WHERE wi.product_id = p.id)
		 RETURNING p.image_id`,
		itemID.ProductID).Scan(&imageID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Product already gone or still referenced by another wishlist.
			return nil
		}
		return err
	}
	if !imageID.Valid {
		return nil
	}

	var storageType, fileID string
	err = tx.QueryRowContext(ctx,
		`DELETE FROM image i
		  WHERE i.id = $1
		    AND NOT EXISTS (SELECT 1 FROM product p WHERE p.image_id = i.id)
		    AND NOT EXISTS (SELECT 1 FROM wishlist w WHERE w.image_id = i.id)
		 RETURNING i.storage_type, i.file_id`,
		imageID.String).Scan(&storageType, &fileID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			// Image is still referenced (shared by a copied product or used as
			// a wishlist avatar) or already gone: keep it and its file.
			return nil
		}
		return err
	}
	if storageType != string(filePkg.StorageTypePostgres) {
		// remote_link/telegram_bot "file_id" is an external URL/identifier,
		// not a row in file (image.file_id has no FK by design).
		return nil
	}

	_, err = tx.ExecContext(ctx,
		`DELETE FROM file f
		  WHERE f.id = $1
		    AND NOT EXISTS (SELECT 1 FROM image i WHERE i.storage_type = 'postgres' AND i.file_id = $1)`,
		fileID)
	return err
}

func (s *Storage) GetWishlistItemByID(ctx context.Context, itemID wishlistPkg.ItemID) (*wishlistPkg.Item, error) {
	query := `SELECT ` + itemColumns + ` FROM wishlist_item WHERE wishlist_id = $1 AND product_id = $2`
	itemPersistent := &itemPersistent{}
	err := s.q(ctx).GetContext(ctx, itemPersistent, query, itemID.WishlistID, itemID.ProductID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, wishlistPkg.ErrItemNotFound
		}
		return nil, err
	}

	return itemPersistent.ToItem(), nil
}

const itemColumns = `wishlist_id, product_id, is_booking_available, is_booked_by, created_at, updated_at, position`

func (s *Storage) GetAllWishlistItems(ctx context.Context, wishlistID wishlistPkg.ID) ([]*wishlistPkg.Item, error) {
	itemsPersistent := make([]*itemPersistent, 0)
	query := `SELECT ` + itemColumns + ` FROM wishlist_item WHERE wishlist_id = $1 ORDER BY position ASC, created_at ASC`
	err := s.q(ctx).SelectContext(ctx, &itemsPersistent, query, wishlistID)
	if err != nil {
		return nil, err
	}
	items := make([]*wishlistPkg.Item, 0, len(itemsPersistent))
	for _, itemPersistent := range itemsPersistent {
		items = append(items, itemPersistent.ToItem())
	}
	return items, nil
}

func (s *Storage) UpdateWishlistItemPosition(ctx context.Context, itemID wishlistPkg.ItemID, position float64) error {
	query := `UPDATE wishlist_item SET position = $3, updated_at = NOW() WHERE wishlist_id = $1 AND product_id = $2`
	result, err := s.q(ctx).ExecContext(ctx, query, itemID.WishlistID, itemID.ProductID, position)
	if err != nil {
		return err
	}
	affected, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if affected == 0 {
		return wishlistPkg.ErrItemNotFound
	}
	return nil
}

func (s *Storage) RenumberWishlistItems(ctx context.Context, wishlistID wishlistPkg.ID) error {
	query := `WITH ordered AS (
		SELECT wishlist_id, product_id, ROW_NUMBER() OVER (ORDER BY position ASC, created_at ASC) AS rn
		FROM wishlist_item
		WHERE wishlist_id = $1
	)
	UPDATE wishlist_item AS wi
	SET position = o.rn
	FROM ordered AS o
	WHERE wi.wishlist_id = o.wishlist_id AND wi.product_id = o.product_id`
	_, err := s.q(ctx).ExecContext(ctx, query, wishlistID)
	return err
}

// WithWishlistLock runs fn in a transaction holding a transaction-scoped
// PostgreSQL advisory lock for the wishlist. All item writes (add, booking,
// availability, position/renumber) go through this lock, which serialises them
// per wishlist and makes renumber + position update atomic (rolled back if fn
// fails). The callback receives a transaction-bound ItemStorage.
func (s *Storage) WithWishlistLock(
	ctx context.Context,
	wishlistID wishlistPkg.ID,
	fn func(ctx context.Context, st wishlistPkg.ItemStorage) error,
) error {
	// Already inside an outer transaction (e.g. product + item creation in
	// one use case): join it, take the advisory lock for its duration and let
	// the outer transaction decide whether to commit or roll back.
	if tx := txctx.FromContext(ctx); tx != nil {
		if _, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`, "wishlist:"+string(wishlistID)); err != nil {
			return err
		}
		return fn(ctx, &Storage{db: s.db, exec: tx})
	}
	tx, err := s.db.BeginTxx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()

	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1)::bigint)`, "wishlist:"+string(wishlistID)); err != nil {
		return err
	}
	if err = fn(ctx, &Storage{db: s.db, exec: tx}); err != nil {
		return err
	}
	return tx.Commit()
}
