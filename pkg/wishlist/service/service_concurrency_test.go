package service

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/grulex/go-wishlist/pkg/eventmanager"
	productPkg "github.com/grulex/go-wishlist/pkg/product"
	userPkg "github.com/grulex/go-wishlist/pkg/user"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
	wishlistInmemory "github.com/grulex/go-wishlist/pkg/wishlist/storage/inmemory"
)

type nopEventManager struct{}

func (nopEventManager) Publish(context.Context, eventmanager.Event) error { return nil }

func newTestService() (*Service, *wishlistInmemory.Storage) {
	st := wishlistInmemory.NewWishlistInMemory()
	return NewWishlistService(st, nopEventManager{}), st
}

func TestAddWishlistItemConcurrentPositionsUnique(t *testing.T) {
	svc, _ := newTestService()
	ctx := context.Background()
	wid := wishlistPkg.ID("w1")

	const n = 50
	var wg sync.WaitGroup
	errs := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- svc.AddWishlistItem(ctx, &wishlistPkg.Item{
				ID: wishlistPkg.ItemID{
					WishlistID: wid,
					ProductID:  productPkg.ID(fmt.Sprintf("p%d", i)),
				},
				IsBookingAvailable: true,
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("AddWishlistItem: %v", err)
		}
	}

	items, _, err := svc.GetWishlistItems(ctx, wid, 1000, 0)
	if err != nil {
		t.Fatalf("GetWishlistItems: %v", err)
	}
	if len(items) != n {
		t.Fatalf("items = %d, want %d", len(items), n)
	}
	seen := make(map[float64]string, len(items))
	for _, item := range items {
		if prev, ok := seen[item.Position]; ok {
			t.Errorf("duplicate position %v for %s and %s", item.Position, prev, item.ID.ProductID)
		}
		seen[item.Position] = string(item.ID.ProductID)
	}
}

func TestBookItemConcurrentOnlyOneWins(t *testing.T) {
	svc, _ := newTestService()
	ctx := context.Background()
	wid := wishlistPkg.ID("w1")
	if err := svc.Create(ctx, &wishlistPkg.Wishlist{ID: wid, UserID: "owner", IsDefault: true}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	itemID := wishlistPkg.ItemID{WishlistID: wid, ProductID: "p1"}
	if err := svc.AddWishlistItem(ctx, &wishlistPkg.Item{ID: itemID, IsBookingAvailable: true}); err != nil {
		t.Fatalf("AddWishlistItem: %v", err)
	}

	users := []string{"u1", "u2"}
	results := make([]error, len(users))
	var wg sync.WaitGroup
	for i, u := range users {
		wg.Add(1)
		go func(i int, u string) {
			defer wg.Done()
			results[i] = svc.BookItem(ctx, itemID, userPkg.ID("user-"+u))
		}(i, u)
	}
	wg.Wait()

	var ok, booked int32
	for _, err := range results {
		switch {
		case err == nil:
			atomic.AddInt32(&ok, 1)
		case errors.Is(err, wishlistPkg.ErrItemAlreadyBooked):
			atomic.AddInt32(&booked, 1)
		default:
			t.Fatalf("unexpected booking error: %v", err)
		}
	}
	if ok != 1 || booked != 1 {
		t.Fatalf("success=%d already_booked=%d, want 1 and 1", ok, booked)
	}

	// The user who won can book again idempotently; the other gets a conflict.
	item, err := svc.GetWishlistItem(ctx, itemID)
	if err != nil || item.IsBookedBy == nil {
		t.Fatalf("booked item state: item=%+v err=%v", item, err)
	}
	winner := string(*item.IsBookedBy)
	if err := svc.BookItem(ctx, itemID, userPkg.ID(winner)); err != nil {
		t.Fatalf("idempotent re-book by winner: %v", err)
	}
	loser := "user-u1"
	if winner == loser {
		loser = "user-u2"
	}
	if err := svc.BookItem(ctx, itemID, userPkg.ID(loser)); !errors.Is(err, wishlistPkg.ErrItemAlreadyBooked) {
		t.Fatalf("book by loser: err=%v, want ErrItemAlreadyBooked", err)
	}
}

func TestUpdatePreservesDefaultInvariant(t *testing.T) {
	svc, _ := newTestService()
	ctx := context.Background()
	if err := svc.Create(ctx, &wishlistPkg.Wishlist{ID: "w1", UserID: "u1", IsDefault: true}); err != nil {
		t.Fatalf("Create w1: %v", err)
	}
	if err := svc.Create(ctx, &wishlistPkg.Wishlist{ID: "w2", UserID: "u1", IsDefault: false}); err != nil {
		t.Fatalf("Create w2: %v", err)
	}

	// Setting w2 as default clears w1.
	w2, _ := svc.Get(ctx, "w2")
	w2.IsDefault = true
	if err := svc.Update(ctx, w2); err != nil {
		t.Fatalf("Update w2: %v", err)
	}
	w1, _ := svc.Get(ctx, "w1")
	w2, _ = svc.Get(ctx, "w2")
	if w1.IsDefault || !w2.IsDefault {
		t.Fatalf("after set w2 default: w1.IsDefault=%v w2.IsDefault=%v", w1.IsDefault, w2.IsDefault)
	}

	// Unsetting the only default is ignored.
	w2.IsDefault = false
	if err := svc.Update(ctx, w2); err != nil {
		t.Fatalf("Update w2 unset: %v", err)
	}
	w2, _ = svc.Get(ctx, "w2")
	if !w2.IsDefault {
		t.Fatalf("default wishlist must not be unset")
	}
}
