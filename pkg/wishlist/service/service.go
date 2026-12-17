package service

import (
	"context"
	"errors"
	"github.com/google/uuid"
	"github.com/grulex/go-wishlist/pkg/eventmanager"
	"github.com/grulex/go-wishlist/pkg/events/wish"
	productPkg "github.com/grulex/go-wishlist/pkg/product"
	"github.com/grulex/go-wishlist/pkg/user"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
	"github.com/jmoiron/sqlx"
	"time"
)

type storage interface {
	wishlistPkg.ItemStorage
	Upsert(ctx context.Context, wishlist *wishlistPkg.Wishlist) error
	UpsertByTransaction(ctx context.Context, tx *sqlx.Tx, wishlist *wishlistPkg.Wishlist) error
	Get(ctx context.Context, id wishlistPkg.ID) (*wishlistPkg.Wishlist, error)
	GetByUserID(ctx context.Context, userID user.ID) ([]*wishlistPkg.Wishlist, error)
	GetWishlistItems(ctx context.Context, wishlistID wishlistPkg.ID, limit, offset uint) (items []*wishlistPkg.Item, haveMore bool, err error)
	DeleteWishlistItem(ctx context.Context, item wishlistPkg.ItemID) error
	// WithWishlistLock runs fn while holding an exclusive per-wishlist lock.
	// SQL storage runs fn in a transaction that commits iff fn returns nil.
	WithWishlistLock(ctx context.Context, wishlistID wishlistPkg.ID, fn func(ctx context.Context, st wishlistPkg.ItemStorage) error) error
	// UpdateWithDefaultInvariant persists the wishlist keeping "exactly one
	// default wishlist per user".
	UpdateWithDefaultInvariant(ctx context.Context, wishlist *wishlistPkg.Wishlist) error
}

type eventManager interface {
	Publish(ctx context.Context, event eventmanager.Event) error
}

type Service struct {
	storage      storage
	eventManager eventManager
}

func NewWishlistService(storage storage, manager eventManager) *Service {
	return &Service{
		storage:      storage,
		eventManager: manager,
	}
}

func (s *Service) Create(ctx context.Context, wishlist *wishlistPkg.Wishlist) error {
	if wishlist.ID == "" {
		wishlist.ID = wishlistPkg.ID(uuid.NewString())
	}
	wishlist.CreatedAt = time.Now().UTC()
	wishlist.UpdatedAt = wishlist.CreatedAt
	return s.storage.Upsert(ctx, wishlist)
}

// CreateByTransaction creates the wishlist inside the registration
// transaction so user + wishlist + auth are committed atomically (tx is nil
// for the in-memory storage).
func (s *Service) CreateByTransaction(ctx context.Context, tx *sqlx.Tx, wishlist *wishlistPkg.Wishlist) error {
	if wishlist.ID == "" {
		wishlist.ID = wishlistPkg.ID(uuid.NewString())
	}
	wishlist.CreatedAt = time.Now().UTC()
	wishlist.UpdatedAt = wishlist.CreatedAt
	return s.storage.UpsertByTransaction(ctx, tx, wishlist)
}

func (s *Service) Get(ctx context.Context, id wishlistPkg.ID) (*wishlistPkg.Wishlist, error) {
	return s.storage.Get(ctx, id)
}

func (s *Service) GetByUserID(ctx context.Context, userID user.ID) (wishlistPkg.Wishlists, error) {
	return s.storage.GetByUserID(ctx, userID)
}

// Update saves the wishlist while preserving the "exactly one default"
// invariant (see storage.UpdateWithDefaultInvariant).
func (s *Service) Update(ctx context.Context, wishlist *wishlistPkg.Wishlist) error {
	wishlist.UpdatedAt = time.Now().UTC()
	return s.storage.UpdateWithDefaultInvariant(ctx, wishlist)
}

func (s *Service) Archive(ctx context.Context, id wishlistPkg.ID) error {
	wishlist, err := s.storage.Get(ctx, id)
	if err != nil {
		return err
	}
	wishlist.IsArchived = true
	wishlist.UpdatedAt = time.Now().UTC()

	return s.storage.Upsert(ctx, wishlist)
}

func (s *Service) Restore(ctx context.Context, id wishlistPkg.ID) error {
	wishlist, err := s.storage.Get(ctx, id)
	if err != nil {
		return err
	}
	wishlist.IsArchived = false
	wishlist.UpdatedAt = time.Now().UTC()

	return s.storage.Upsert(ctx, wishlist)
}

func (s *Service) GetWishlistItem(ctx context.Context, itemID wishlistPkg.ItemID) (*wishlistPkg.Item, error) {
	return s.storage.GetWishlistItemByID(ctx, itemID)
}

func (s *Service) GetWishlistItems(ctx context.Context, wishlistID wishlistPkg.ID, limit, offset uint) ([]*wishlistPkg.Item, bool, error) {
	return s.storage.GetWishlistItems(ctx, wishlistID, limit, offset)
}

// AddWishlistItem inserts an item under the per-wishlist lock so that the
// MAX(position)+1 calculation cannot race with concurrent adds.
func (s *Service) AddWishlistItem(ctx context.Context, item *wishlistPkg.Item) error {
	item.CreatedAt = time.Now().UTC()
	item.UpdatedAt = item.CreatedAt
	return s.storage.WithWishlistLock(ctx, item.ID.WishlistID, func(ctx context.Context, st wishlistPkg.ItemStorage) error {
		return st.UpsertWishlistItem(ctx, item)
	})
}

func (s *Service) SetBookingAvailabilityForItem(ctx context.Context, itemID wishlistPkg.ItemID, isAvailable bool) error {
	return s.storage.WithWishlistLock(ctx, itemID.WishlistID, func(ctx context.Context, st wishlistPkg.ItemStorage) error {
		item, err := st.GetWishlistItemByID(ctx, itemID)
		if err != nil {
			return err
		}

		item.IsBookingAvailable = isAvailable
		if !isAvailable {
			item.IsBookedBy = nil
		}
		item.UpdatedAt = time.Now().UTC()

		return st.UpsertWishlistItem(ctx, item)
	})
}

func (s *Service) RemoveItem(ctx context.Context, item wishlistPkg.ItemID) error {
	return s.storage.DeleteWishlistItem(ctx, item)
}

// BookItem books an item atomically. The item is read and updated under the
// per-wishlist lock/transaction, so concurrent bookings of the same item are
// serialised and only one user can win. Booking an item already booked by the
// same user is an idempotent no-op (no event is published).
func (s *Service) BookItem(ctx context.Context, itemID wishlistPkg.ItemID, userID user.ID) error {
	changed := false
	err := s.storage.WithWishlistLock(ctx, itemID.WishlistID, func(ctx context.Context, st wishlistPkg.ItemStorage) error {
		item, err := st.GetWishlistItemByID(ctx, itemID)
		if err != nil {
			return err
		}
		if !item.IsBookingAvailable {
			return wishlistPkg.ErrBookingNotAvailable
		}
		if item.IsBookedBy != nil {
			if *item.IsBookedBy == userID {
				return nil
			}
			return wishlistPkg.ErrItemAlreadyBooked
		}
		item.IsBookedBy = &userID
		item.UpdatedAt = time.Now().UTC()

		if err = st.UpsertWishlistItem(ctx, item); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}

	wishlist, err := s.storage.Get(ctx, itemID.WishlistID)
	if err != nil {
		return err
	}

	return s.eventManager.Publish(ctx, wish.NewBookingUpdateEvent(wish.BookingPayload{
		ItemID:      itemID,
		WishOwner:   wishlist.UserID,
		OldBookedBy: nil,
		NewBookedBy: &userID,
		EventBy:     userID,
		EventAt:     time.Now().UTC(),
	}))
}

// UnBookItem removes a booking atomically under the per-wishlist lock.
// The item owner may unbook any booking; another user only their own.
func (s *Service) UnBookItem(ctx context.Context, itemID wishlistPkg.ItemID, userID user.ID) error {
	wishlist, err := s.storage.Get(ctx, itemID.WishlistID)
	if err != nil {
		return err
	}

	changed := false
	var oldBookedBy user.ID
	err = s.storage.WithWishlistLock(ctx, itemID.WishlistID, func(ctx context.Context, st wishlistPkg.ItemStorage) error {
		item, err := st.GetWishlistItemByID(ctx, itemID)
		if err != nil {
			return err
		}
		if item.IsBookedBy == nil {
			return nil
		}
		isOwner := wishlist.UserID == userID
		if !isOwner && *item.IsBookedBy != userID {
			return wishlistPkg.ErrItemBookedByAnotherUser
		}

		oldBookedBy = *item.IsBookedBy
		item.IsBookedBy = nil
		item.UpdatedAt = time.Now().UTC()
		if err = st.UpsertWishlistItem(ctx, item); err != nil {
			return err
		}
		changed = true
		return nil
	})
	if err != nil {
		return err
	}
	if !changed {
		return nil
	}

	return s.eventManager.Publish(ctx, wish.NewBookingUpdateEvent(wish.BookingPayload{
		ItemID:      itemID,
		WishOwner:   wishlist.UserID,
		OldBookedBy: &oldBookedBy,
		NewBookedBy: nil,
		EventBy:     userID,
		EventAt:     time.Now().UTC(),
	}))
}

const minPositionGap = 1e-6

// errNeedRenumber is internal: the gap between the new neighbours is too small
// (or the computed position would be <= 0), so positions are renumbered and
// the calculation is repeated once.
var errNeedRenumber = errors.New("positions need renumbering")

// SetItemPosition moves an item in one per-wishlist lock/transaction. Reading
// the list, optional renumbering and writing the new position are atomic, so
// concurrent moves cannot produce duplicate positions or lost moves.
//
// Neighbour semantics (deterministic; the miniapp sends both neighbours of the
// drop position):
//   - both after and before: place the item strictly between them
//     (400 bad_position if after is not before "before");
//   - only after: place the item immediately after the given item;
//   - only before: place the item immediately before the given item;
//   - neither: move the item to the end of the list;
//   - after/before pointing at the moved item itself is rejected with
//     ErrInvalidPosition (400 bad_position) instead of being silently ignored.
func (s *Service) SetItemPosition(
	ctx context.Context,
	itemID wishlistPkg.ItemID,
	afterProductID, beforeProductID *productPkg.ID,
) (float64, error) {
	var newPosition float64
	err := s.storage.WithWishlistLock(ctx, itemID.WishlistID, func(ctx context.Context, st wishlistPkg.ItemStorage) error {
		position, err := setItemPositionLocked(ctx, st, itemID, afterProductID, beforeProductID)
		if err != nil {
			return err
		}
		newPosition = position
		return nil
	})
	if err != nil {
		return 0, err
	}
	return newPosition, nil
}

func setItemPositionLocked(
	ctx context.Context,
	st wishlistPkg.ItemStorage,
	itemID wishlistPkg.ItemID,
	afterProductID, beforeProductID *productPkg.ID,
) (float64, error) {
	if afterProductID != nil && *afterProductID == itemID.ProductID {
		return 0, wishlistPkg.ErrInvalidPosition
	}
	if beforeProductID != nil && *beforeProductID == itemID.ProductID {
		return 0, wishlistPkg.ErrInvalidPosition
	}

	items, err := st.GetAllWishlistItems(ctx, itemID.WishlistID)
	if err != nil {
		return 0, err
	}
	if findItem(items, itemID.ProductID) == nil {
		return 0, wishlistPkg.ErrItemNotFound
	}
	if afterProductID != nil && findItem(items, *afterProductID) == nil {
		return 0, wishlistPkg.ErrItemNotFound
	}
	if beforeProductID != nil && findItem(items, *beforeProductID) == nil {
		return 0, wishlistPkg.ErrItemNotFound
	}

	var newPosition float64
	renumbered := false
	for {
		afterItem := findNeighbor(items, afterProductID)
		beforeItem := findNeighbor(items, beforeProductID)
		position, err := computeNewPosition(items, itemID.ProductID, afterItem, beforeItem, renumbered)
		if errors.Is(err, errNeedRenumber) && !renumbered {
			if err = st.RenumberWishlistItems(ctx, itemID.WishlistID); err != nil {
				return 0, err
			}
			items, err = st.GetAllWishlistItems(ctx, itemID.WishlistID)
			if err != nil {
				return 0, err
			}
			if findItem(items, itemID.ProductID) == nil {
				return 0, wishlistPkg.ErrItemNotFound
			}
			renumbered = true
			continue
		}
		if err != nil {
			return 0, err
		}
		newPosition = position
		break
	}

	if err = st.UpdateWishlistItemPosition(ctx, itemID, newPosition); err != nil {
		return 0, err
	}
	return newPosition, nil
}

func findNeighbor(items []*wishlistPkg.Item, productID *productPkg.ID) *wishlistPkg.Item {
	if productID == nil {
		return nil
	}
	return findItem(items, *productID)
}

func computeNewPosition(
	items []*wishlistPkg.Item,
	targetID productPkg.ID,
	afterItem, beforeItem *wishlistPkg.Item,
	renumbered bool,
) (float64, error) {
	switch {
	case afterItem == nil && beforeItem == nil:
		// No neighbours: put the item at the bottom of the list.
		maxPosition := 0.0
		for _, item := range items {
			if item.ID.ProductID == targetID {
				continue
			}
			if item.Position > maxPosition {
				maxPosition = item.Position
			}
		}
		return maxPosition + 1, nil
	case afterItem != nil && beforeItem == nil:
		// After-only: place the item immediately after afterItem.
		next := adjacentItem(items, targetID, afterItem.ID.ProductID, 1)
		if next == nil {
			return afterItem.Position + 1, nil
		}
		if next.Position-afterItem.Position < minPositionGap {
			return 0, errNeedRenumber
		}
		return (afterItem.Position + next.Position) / 2, nil
	case afterItem == nil && beforeItem != nil:
		// Before-only: place the item immediately before beforeItem.
		prev := adjacentItem(items, targetID, beforeItem.ID.ProductID, -1)
		if prev == nil {
			position := beforeItem.Position - 1
			if position <= 0 {
				if renumbered {
					return 0.5, nil
				}
				return 0, errNeedRenumber
			}
			return position, nil
		}
		if beforeItem.Position-prev.Position < minPositionGap {
			return 0, errNeedRenumber
		}
		return (prev.Position + beforeItem.Position) / 2, nil
	default:
		// Both neighbours: put the item strictly between them.
		if afterItem.Position >= beforeItem.Position {
			return 0, wishlistPkg.ErrInvalidPosition
		}
		if beforeItem.Position-afterItem.Position < minPositionGap {
			return 0, errNeedRenumber
		}
		return (afterItem.Position + beforeItem.Position) / 2, nil
	}
}

// adjacentItem returns the nearest item in direction dir (+1 forward, -1
// backward) from the anchor, skipping the item being moved. items must be
// sorted by position (as returned by both storages).
func adjacentItem(items []*wishlistPkg.Item, targetID, anchorID productPkg.ID, dir int) *wishlistPkg.Item {
	if dir > 0 {
		for i, item := range items {
			if item.ID.ProductID != anchorID {
				continue
			}
			for j := i + 1; j < len(items); j++ {
				if items[j].ID.ProductID == targetID {
					continue
				}
				return items[j]
			}
			return nil
		}
		return nil
	}
	for i := len(items) - 1; i >= 0; i-- {
		if items[i].ID.ProductID != anchorID {
			continue
		}
		for j := i - 1; j >= 0; j-- {
			if items[j].ID.ProductID == targetID {
				continue
			}
			return items[j]
		}
		return nil
	}
	return nil
}

func findItem(items []*wishlistPkg.Item, productID productPkg.ID) *wishlistPkg.Item {
	for _, item := range items {
		if item.ID.ProductID == productID {
			return item
		}
	}
	return nil
}
