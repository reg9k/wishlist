package service

import (
	"context"
	"testing"

	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
)

func TestShowRatingPreservedByArchiveRestoreAndUpdate(t *testing.T) {
	svc, _ := newTestService()
	ctx := context.Background()
	wid := wishlistPkg.ID("w1")

	if err := svc.Create(ctx, &wishlistPkg.Wishlist{
		ID:         wid,
		UserID:     "u1",
		IsDefault:  true,
		ShowRating: true,
		Title:      "Initial",
	}); err != nil {
		t.Fatalf("Create: %v", err)
	}

	assertShowRating := func(step string) {
		t.Helper()
		got, err := svc.Get(ctx, wid)
		if err != nil {
			t.Fatalf("%s: Get: %v", step, err)
		}
		if !got.ShowRating {
			t.Fatalf("%s: show_rating was reset", step)
		}
	}

	if err := svc.Archive(ctx, wid); err != nil {
		t.Fatalf("Archive: %v", err)
	}
	assertShowRating("after Archive")

	if err := svc.Restore(ctx, wid); err != nil {
		t.Fatalf("Restore: %v", err)
	}
	assertShowRating("after Restore")

	// Mirrors bot/checkUpdates: read the stored wishlist, mutate a field, save it.
	wishlists, err := svc.GetByUserID(ctx, "u1")
	if err != nil {
		t.Fatalf("GetByUserID: %v", err)
	}
	wishlist := wishlists.GetDefault()
	if wishlist == nil {
		t.Fatal("default wishlist not found")
	}
	wishlist.Title = "Updated by bot"
	if err := svc.Update(ctx, wishlist); err != nil {
		t.Fatalf("Update: %v", err)
	}
	assertShowRating("after read-modify-write Update")
}
