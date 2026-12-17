package inmemory

import (
	"context"
	"github.com/grulex/go-wishlist/pkg/user"
	"github.com/grulex/go-wishlist/pkg/wishlist"
	"github.com/jmoiron/sqlx"
	"sort"
	"sync"
	"time"
)

type Storage struct {
	Wishlists    map[wishlist.ID]*wishlist.Wishlist
	Items        map[wishlist.ID][]*wishlist.Item
	WishlistLock *sync.RWMutex
	ItemsLock    *sync.RWMutex
}

func NewWishlistInMemory() *Storage {
	return &Storage{
		Wishlists:    map[wishlist.ID]*wishlist.Wishlist{},
		Items:        map[wishlist.ID][]*wishlist.Item{},
		WishlistLock: &sync.RWMutex{},
		ItemsLock:    &sync.RWMutex{},
	}
}

func (s *Storage) Upsert(_ context.Context, w *wishlist.Wishlist) error {
	s.WishlistLock.Lock()
	stored := *w
	s.Wishlists[w.ID] = &stored
	s.WishlistLock.Unlock()

	return nil
}

func (s *Storage) UpsertByTransaction(ctx context.Context, _ *sqlx.Tx, w *wishlist.Wishlist) error {
	return s.Upsert(ctx, w)
}

func (s *Storage) Get(_ context.Context, id wishlist.ID) (*wishlist.Wishlist, error) {
	s.WishlistLock.RLock()
	w, ok := s.Wishlists[id]
	var out *wishlist.Wishlist
	if ok {
		copied := *w
		out = &copied
	}
	s.WishlistLock.RUnlock()
	if !ok {
		return nil, wishlist.ErrNotFound
	}
	return out, nil
}

func (s *Storage) GetByUserID(_ context.Context, userID user.ID) ([]*wishlist.Wishlist, error) {
	s.WishlistLock.RLock()
	var wishlists []*wishlist.Wishlist
	for _, w := range s.Wishlists {
		if w.UserID == userID {
			copied := *w
			wishlists = append(wishlists, &copied)
		}
	}
	s.WishlistLock.RUnlock()
	return wishlists, nil
}

func sortItemsByPosition(items []*wishlist.Item) {
	sort.SliceStable(items, func(i, j int) bool {
		if items[i].Position != items[j].Position {
			return items[i].Position < items[j].Position
		}
		return items[i].CreatedAt.Before(items[j].CreatedAt)
	})
}

func (s *Storage) GetWishlistItems(_ context.Context, wishlistID wishlist.ID, limit, offset uint) (items []*wishlist.Item, haveMore bool, err error) {
	s.ItemsLock.RLock()
	defer s.ItemsLock.RUnlock()

	all := append([]*wishlist.Item(nil), s.Items[wishlistID]...)
	sortItemsByPosition(all)
	if offset > uint(len(all)) {
		return nil, false, nil
	}
	if offset+limit >= uint(len(all)) {
		return all[offset:], false, nil
	}
	return all[offset : offset+limit], true, nil
}

func (s *Storage) GetAllWishlistItems(_ context.Context, wishlistID wishlist.ID) ([]*wishlist.Item, error) {
	s.ItemsLock.RLock()
	defer s.ItemsLock.RUnlock()

	items := append([]*wishlist.Item(nil), s.Items[wishlistID]...)
	sortItemsByPosition(items)
	return items, nil
}

func (s *Storage) UpsertWishlistItem(_ context.Context, item *wishlist.Item) error {
	s.ItemsLock.Lock()
	defer s.ItemsLock.Unlock()
	if _, ok := s.Items[item.ID.WishlistID]; !ok {
		s.Items[item.ID.WishlistID] = []*wishlist.Item{}
	}
	for i, existing := range s.Items[item.ID.WishlistID] {
		if existing.ID.ProductID == item.ID.ProductID {
			if item.Position <= 0 {
				item.Position = existing.Position
			}
			s.Items[item.ID.WishlistID][i] = item
			return nil
		}
	}
	if item.Position <= 0 {
		maxPosition := 0.0
		for _, existing := range s.Items[item.ID.WishlistID] {
			if existing.Position > maxPosition {
				maxPosition = existing.Position
			}
		}
		item.Position = maxPosition + 1
	}
	s.Items[item.ID.WishlistID] = append(s.Items[item.ID.WishlistID], item)
	return nil
}

func (s *Storage) UpdateWishlistItemPosition(_ context.Context, itemID wishlist.ItemID, position float64) error {
	s.ItemsLock.Lock()
	defer s.ItemsLock.Unlock()
	for _, item := range s.Items[itemID.WishlistID] {
		if item.ID.ProductID == itemID.ProductID {
			item.Position = position
			item.UpdatedAt = time.Now().UTC()
			return nil
		}
	}
	return wishlist.ErrItemNotFound
}

func (s *Storage) RenumberWishlistItems(_ context.Context, wishlistID wishlist.ID) error {
	s.ItemsLock.Lock()
	defer s.ItemsLock.Unlock()
	items := s.Items[wishlistID]
	sortItemsByPosition(items)
	for i, item := range items {
		item.Position = float64(i + 1)
	}
	return nil
}

func (s *Storage) DeleteWishlistItem(_ context.Context, itemID wishlist.ItemID) error {
	s.ItemsLock.Lock()
	if _, ok := s.Items[itemID.WishlistID]; !ok {
		s.Items[itemID.WishlistID] = []*wishlist.Item{}
	}
	var newItems []*wishlist.Item
	for _, i := range s.Items[itemID.WishlistID] {
		if i.ID.ProductID != itemID.ProductID {
			newItems = append(newItems, i)
		}
	}
	s.Items[itemID.WishlistID] = newItems
	s.ItemsLock.Unlock()
	return nil
}

func (s *Storage) GetWishlistItemByID(_ context.Context, itemID wishlist.ItemID) (*wishlist.Item, error) {
	s.ItemsLock.RLock()
	defer s.ItemsLock.RUnlock()
	for _, i := range s.Items[itemID.WishlistID] {
		if i.ID.ProductID == itemID.ProductID {
			return i, nil
		}
	}
	return nil, wishlist.ErrItemNotFound
}

// UpdateWithDefaultInvariant keeps "exactly one default wishlist per user":
// setting a wishlist as default clears the flag on the user's other wishlists,
// and the current default cannot be unset.
func (s *Storage) UpdateWithDefaultInvariant(_ context.Context, w *wishlist.Wishlist) error {
	s.WishlistLock.Lock()
	defer s.WishlistLock.Unlock()

	existing, ok := s.Wishlists[w.ID]
	if ok && existing.IsDefault && !w.IsDefault {
		// Never let the only default wishlist be unset through an update.
		w.IsDefault = true
	}
	if w.IsDefault {
		for id, other := range s.Wishlists {
			if id != w.ID && other.UserID == w.UserID && other.IsDefault {
				other.IsDefault = false
			}
		}
	}
	stored := *w
	s.Wishlists[w.ID] = &stored
	return nil
}

// WithWishlistLock holds the items lock for the duration of fn and passes a
// handle whose methods assume the lock is already held (they must not lock
// again). This mirrors the per-wishlist transaction used by the SQL storage.
func (s *Storage) WithWishlistLock(
	ctx context.Context,
	_ wishlist.ID,
	fn func(ctx context.Context, st wishlist.ItemStorage) error,
) error {
	s.ItemsLock.Lock()
	defer s.ItemsLock.Unlock()
	return fn(ctx, &lockedItems{s: s})
}

type lockedItems struct {
	s *Storage
}

func (l *lockedItems) GetWishlistItemByID(_ context.Context, itemID wishlist.ItemID) (*wishlist.Item, error) {
	for _, i := range l.s.Items[itemID.WishlistID] {
		if i.ID.ProductID == itemID.ProductID {
			return i, nil
		}
	}
	return nil, wishlist.ErrItemNotFound
}

func (l *lockedItems) GetAllWishlistItems(_ context.Context, wishlistID wishlist.ID) ([]*wishlist.Item, error) {
	items := append([]*wishlist.Item(nil), l.s.Items[wishlistID]...)
	sortItemsByPosition(items)
	return items, nil
}

func (l *lockedItems) UpsertWishlistItem(_ context.Context, item *wishlist.Item) error {
	if _, ok := l.s.Items[item.ID.WishlistID]; !ok {
		l.s.Items[item.ID.WishlistID] = []*wishlist.Item{}
	}
	for i, existing := range l.s.Items[item.ID.WishlistID] {
		if existing.ID.ProductID == item.ID.ProductID {
			if item.Position <= 0 {
				item.Position = existing.Position
			}
			l.s.Items[item.ID.WishlistID][i] = item
			return nil
		}
	}
	if item.Position <= 0 {
		maxPosition := 0.0
		for _, existing := range l.s.Items[item.ID.WishlistID] {
			if existing.Position > maxPosition {
				maxPosition = existing.Position
			}
		}
		item.Position = maxPosition + 1
	}
	l.s.Items[item.ID.WishlistID] = append(l.s.Items[item.ID.WishlistID], item)
	return nil
}

func (l *lockedItems) UpdateWishlistItemPosition(_ context.Context, itemID wishlist.ItemID, position float64) error {
	for _, item := range l.s.Items[itemID.WishlistID] {
		if item.ID.ProductID == itemID.ProductID {
			item.Position = position
			item.UpdatedAt = time.Now().UTC()
			return nil
		}
	}
	return wishlist.ErrItemNotFound
}

func (l *lockedItems) RenumberWishlistItems(_ context.Context, wishlistID wishlist.ID) error {
	items := l.s.Items[wishlistID]
	sortItemsByPosition(items)
	for i, item := range items {
		item.Position = float64(i + 1)
	}
	return nil
}
