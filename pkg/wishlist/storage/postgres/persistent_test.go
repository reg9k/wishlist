package postgres

import (
	"testing"

	userPkg "github.com/grulex/go-wishlist/pkg/user"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
)

func TestWishlistPersistentShowRatingRoundTrip(t *testing.T) {
	for _, want := range []bool{true, false} {
		in := &wishlistPkg.Wishlist{
			ID:         "w1",
			UserID:     userPkg.ID("u1"),
			ShowRating: want,
			Title:      "Wishlist",
		}

		persistent := wishlistPersistent{}.FromWishlist(in)
		if persistent.ShowRating != want {
			t.Fatalf("FromWishlist ShowRating = %v, want %v", persistent.ShowRating, want)
		}

		out := persistent.ToWishlist()
		if out.ShowRating != want {
			t.Fatalf("ToWishlist ShowRating = %v, want %v", out.ShowRating, want)
		}
	}
}
