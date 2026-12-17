package service

import (
	"context"
	"errors"
	"testing"

	productPkg "github.com/grulex/go-wishlist/pkg/product"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
)

func itemsInOrder(t *testing.T, svc *Service, wid wishlistPkg.ID) []productPkg.ID {
	t.Helper()
	items, _, err := svc.GetWishlistItems(context.Background(), wid, 100, 0)
	if err != nil {
		t.Fatalf("GetWishlistItems: %v", err)
	}
	ids := make([]productPkg.ID, len(items))
	for i, it := range items {
		ids[i] = it.ID.ProductID
	}
	return ids
}

func setupPositionService(t *testing.T, n int) (*Service, wishlistPkg.ID, []productPkg.ID) {
	t.Helper()
	svc, _ := newTestService()
	ctx := context.Background()
	wid := wishlistPkg.ID("w1")
	if err := svc.Create(ctx, &wishlistPkg.Wishlist{ID: wid, UserID: "owner", IsDefault: true}); err != nil {
		t.Fatalf("Create: %v", err)
	}
	ids := make([]productPkg.ID, n)
	for i := 0; i < n; i++ {
		ids[i] = productPkg.ID("p" + string(rune('1'+i)))
		if err := svc.AddWishlistItem(ctx, &wishlistPkg.Item{
			ID:                 wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[i]},
			IsBookingAvailable: true,
		}); err != nil {
			t.Fatalf("AddWishlistItem: %v", err)
		}
	}
	return svc, wid, ids
}

func equalIDs(a, b []productPkg.ID) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func ptr(id productPkg.ID) *productPkg.ID { return &id }

func TestSetItemPositionRejectsSelfReference(t *testing.T) {
	svc, wid, ids := setupPositionService(t, 4)
	ctx := context.Background()
	itemID := wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[3]}
	if _, err := svc.SetItemPosition(ctx, itemID, ptr(ids[3]), nil); !errors.Is(err, wishlistPkg.ErrInvalidPosition) {
		t.Fatalf("after=self error = %v, want ErrInvalidPosition", err)
	}
	itemID = wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[0]}
	if _, err := svc.SetItemPosition(ctx, itemID, nil, ptr(ids[0])); !errors.Is(err, wishlistPkg.ErrInvalidPosition) {
		t.Fatalf("before=self error = %v, want ErrInvalidPosition", err)
	}
	if got := itemsInOrder(t, svc, wid); !equalIDs(got, ids) {
		t.Fatalf("order changed after rejected self reference: %v", got)
	}
}

func TestSetItemPositionAfterOnlyPlacesImmediatelyAfter(t *testing.T) {
	svc, wid, ids := setupPositionService(t, 4) // p1 p2 p3 p4 at 1,2,3,4
	ctx := context.Background()

	// Move p4 right after p1 -> p1, p4, p2, p3 (position 1.5).
	itemID := wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[3]}
	pos, err := svc.SetItemPosition(ctx, itemID, ptr(ids[0]), nil)
	if err != nil {
		t.Fatalf("SetItemPosition: %v", err)
	}
	if pos != 1.5 {
		t.Errorf("position = %v, want 1.5", pos)
	}
	want := []productPkg.ID{ids[0], ids[3], ids[1], ids[2]}
	if got := itemsInOrder(t, svc, wid); !equalIDs(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}

	// Move p1 after the last item (p3) -> p4, p2, p3, p1 (position 4).
	itemID = wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[0]}
	if _, err = svc.SetItemPosition(ctx, itemID, ptr(ids[2]), nil); err != nil {
		t.Fatalf("SetItemPosition after last: %v", err)
	}
	want = []productPkg.ID{ids[3], ids[1], ids[2], ids[0]}
	if got := itemsInOrder(t, svc, wid); !equalIDs(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestSetItemPositionBeforeOnlyPlacesImmediatelyBefore(t *testing.T) {
	svc, wid, ids := setupPositionService(t, 4)
	ctx := context.Background()

	// Move p4 right before p1 -> p4, p1, p2, p3 (position 0.5).
	itemID := wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[3]}
	pos, err := svc.SetItemPosition(ctx, itemID, nil, ptr(ids[0]))
	if err != nil {
		t.Fatalf("SetItemPosition: %v", err)
	}
	if pos != 0.5 {
		t.Errorf("position = %v, want 0.5", pos)
	}
	want := []productPkg.ID{ids[3], ids[0], ids[1], ids[2]}
	if got := itemsInOrder(t, svc, wid); !equalIDs(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}

	// Move p4 right before p2 -> p1, p4, p2, p3 (position 1.5).
	itemID = wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[3]}
	pos, err = svc.SetItemPosition(ctx, itemID, nil, ptr(ids[1]))
	if err != nil {
		t.Fatalf("SetItemPosition: %v", err)
	}
	if pos != 1.5 {
		t.Errorf("position = %v, want 1.5", pos)
	}
	want = []productPkg.ID{ids[0], ids[3], ids[1], ids[2]}
	if got := itemsInOrder(t, svc, wid); !equalIDs(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}
}

func TestSetItemPositionBothNeighboursAndErrors(t *testing.T) {
	svc, wid, ids := setupPositionService(t, 4)
	ctx := context.Background()

	// Both neighbours: p4 between p1 and p2 -> p1, p4, p2, p3.
	itemID := wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[3]}
	pos, err := svc.SetItemPosition(ctx, itemID, ptr(ids[0]), ptr(ids[1]))
	if err != nil {
		t.Fatalf("SetItemPosition: %v", err)
	}
	if pos != 1.5 {
		t.Errorf("position = %v, want 1.5", pos)
	}
	want := []productPkg.ID{ids[0], ids[3], ids[1], ids[2]}
	if got := itemsInOrder(t, svc, wid); !equalIDs(got, want) {
		t.Fatalf("order = %v, want %v", got, want)
	}

	// Reversed neighbours (after is not before "before"): 400.
	itemID = wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[2]}
	if _, err = svc.SetItemPosition(ctx, itemID, ptr(ids[1]), ptr(ids[0])); !errors.Is(err, wishlistPkg.ErrInvalidPosition) {
		t.Fatalf("reversed neighbours error = %v, want ErrInvalidPosition", err)
	}

	// Unknown neighbour -> 404.
	itemID = wishlistPkg.ItemID{WishlistID: wid, ProductID: ids[0]}
	if _, err = svc.SetItemPosition(ctx, itemID, ptr("missing"), nil); !errors.Is(err, wishlistPkg.ErrItemNotFound) {
		t.Fatalf("unknown neighbour error = %v, want ErrItemNotFound", err)
	}

	// Neither neighbour -> move to the end.
	pos, err = svc.SetItemPosition(ctx, itemID, nil, nil)
	if err != nil {
		t.Fatalf("SetItemPosition(nil,nil): %v", err)
	}
	if got := itemsInOrder(t, svc, wid); got[len(got)-1] != ids[0] {
		t.Fatalf("item not moved to end: order=%v pos=%v", got, pos)
	}
}
