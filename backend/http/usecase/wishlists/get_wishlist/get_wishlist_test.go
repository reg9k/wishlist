package get_wishlist

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
)

type fakeWishlistService struct {
	wishlist *wishlistPkg.Wishlist
}

func (f *fakeWishlistService) Get(_ context.Context, id wishlistPkg.ID) (*wishlistPkg.Wishlist, error) {
	if f.wishlist == nil || f.wishlist.ID != id {
		return nil, wishlistPkg.ErrNotFound
	}
	return f.wishlist, nil
}

func TestGetWishlistIncludesShowRating(t *testing.T) {
	for _, want := range []bool{true, false} {
		t.Run(map[bool]string{true: "enabled", false: "disabled"}[want], func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/wishlists/w1", nil)
			r = mux.SetURLVars(r, map[string]string{"id": "w1"})

			svc := &fakeWishlistService{wishlist: &wishlistPkg.Wishlist{
				ID:         "w1",
				Title:      "Wishlist",
				IsDefault:  true,
				ShowRating: want,
			}}
			result := MakeGetWishlistUsecase(nil, svc, nil)(r)
			if result.Error != nil {
				t.Fatalf("unexpected error: %+v", result.Error)
			}

			raw, err := json.Marshal(result.Payload)
			if err != nil {
				t.Fatalf("marshal payload: %v", err)
			}
			var payload struct {
				Wishlist struct {
					ShowRating *bool `json:"show_rating"`
				} `json:"wishlist"`
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatalf("unmarshal payload: %v", err)
			}
			if payload.Wishlist.ShowRating == nil {
				t.Fatalf("show_rating missing from response: %s", raw)
			}
			if *payload.Wishlist.ShowRating != want {
				t.Fatalf("show_rating = %v, want %v", *payload.Wishlist.ShowRating, want)
			}
		})
	}
}
