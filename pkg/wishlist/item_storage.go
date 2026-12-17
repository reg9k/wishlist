package wishlist

import "context"

// ItemStorage is the subset of item operations that can be executed inside a
// wishlist-scoped lock/transaction. Storage implementations pass a handle
// bound to that lock to the WithWishlistLock callback.
type ItemStorage interface {
	GetWishlistItemByID(ctx context.Context, itemID ItemID) (*Item, error)
	GetAllWishlistItems(ctx context.Context, wishlistID ID) ([]*Item, error)
	UpdateWishlistItemPosition(ctx context.Context, itemID ItemID, position float64) error
	RenumberWishlistItems(ctx context.Context, wishlistID ID) error
	UpsertWishlistItem(ctx context.Context, item *Item) error
}
