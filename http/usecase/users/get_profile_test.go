package users

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	authPkg "github.com/grulex/go-wishlist/pkg/auth"
	subscribePkg "github.com/grulex/go-wishlist/pkg/subscribe"
	userPkg "github.com/grulex/go-wishlist/pkg/user"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
)

type profileFakeSubscribeService struct{}

func (profileFakeSubscribeService) GetByUser(_ context.Context, _ userPkg.ID) ([]*subscribePkg.Subscribe, error) {
	return nil, nil
}

type profileFakeWishlistService struct {
	wishlists wishlistPkg.Wishlists
}

func (f *profileFakeWishlistService) GetByUserID(_ context.Context, _ userPkg.ID) (wishlistPkg.Wishlists, error) {
	return f.wishlists, nil
}

func TestGetProfileDefaultWishlistIncludesShowRating(t *testing.T) {
	for _, want := range []bool{true, false} {
		t.Run(map[bool]string{true: "enabled", false: "disabled"}[want], func(t *testing.T) {
			r := httptest.NewRequest(http.MethodGet, "/api/profile", nil)
			r = r.WithContext(authPkg.NewContext(r.Context(), &authPkg.Auth{UserID: userPkg.ID("u1")}))

			wService := &profileFakeWishlistService{wishlists: wishlistPkg.Wishlists{
				{
					ID:         "w1",
					UserID:     "u1",
					IsDefault:  true,
					ShowRating: want,
					Title:      "Wishlist",
				},
			}}
			result := MakeGetProfileUsecase(profileFakeSubscribeService{}, wService, nil)(r)
			if result.Error != nil {
				t.Fatalf("unexpected error: %+v", result.Error)
			}

			raw, err := json.Marshal(result.Payload)
			if err != nil {
				t.Fatalf("marshal payload: %v", err)
			}
			var payload struct {
				DefaultWishlist struct {
					ShowRating *bool `json:"show_rating"`
				} `json:"default_wishlist"`
			}
			if err := json.Unmarshal(raw, &payload); err != nil {
				t.Fatalf("unmarshal payload: %v", err)
			}
			if payload.DefaultWishlist.ShowRating == nil {
				t.Fatalf("show_rating missing from response: %s", raw)
			}
			if *payload.DefaultWishlist.ShowRating != want {
				t.Fatalf("show_rating = %v, want %v", *payload.DefaultWishlist.ShowRating, want)
			}
		})
	}
}
