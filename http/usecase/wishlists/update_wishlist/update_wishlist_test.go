package update_wishlist

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/mux"
	"github.com/grulex/go-wishlist/http/httputil"
	authPkg "github.com/grulex/go-wishlist/pkg/auth"
	userPkg "github.com/grulex/go-wishlist/pkg/user"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
)

type fakeWishlistService struct {
	wishlist *wishlistPkg.Wishlist
	updates  int
}

func (f *fakeWishlistService) Get(_ context.Context, id wishlistPkg.ID) (*wishlistPkg.Wishlist, error) {
	if f.wishlist == nil || f.wishlist.ID != id {
		return nil, wishlistPkg.ErrNotFound
	}
	stored := *f.wishlist
	return &stored, nil
}

func (f *fakeWishlistService) Update(_ context.Context, w *wishlistPkg.Wishlist) error {
	f.updates++
	stored := *w
	f.wishlist = &stored
	return nil
}

func updateRequest(body, userID string) *http.Request {
	r := httptest.NewRequest(http.MethodPut, "/api/wishlists/w1", strings.NewReader(body))
	r = mux.SetURLVars(r, map[string]string{"id": "w1"})
	return r.WithContext(authPkg.NewContext(r.Context(), &authPkg.Auth{UserID: userPkg.ID(userID)}))
}

func TestUpdateWishlistShowRating(t *testing.T) {
	cases := []struct {
		name           string
		initial        bool
		showRatingJSON string
		want           bool
	}{
		{
			name:           "omitted keeps true",
			initial:        true,
			showRatingJSON: "",
			want:           true,
		},
		{
			name:           "omitted keeps false",
			initial:        false,
			showRatingJSON: "",
			want:           false,
		},
		{
			name:           "explicit true sets flag",
			initial:        false,
			showRatingJSON: `,"show_rating":true`,
			want:           true,
		},
		{
			name:           "explicit false clears flag",
			initial:        true,
			showRatingJSON: `,"show_rating":false`,
			want:           false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeWishlistService{wishlist: &wishlistPkg.Wishlist{
				ID:          "w1",
				UserID:      "u1",
				IsDefault:   false,
				ShowRating:  tc.initial,
				Title:       "Old",
				Description: "Old description",
				IsArchived:  true,
			}}
			body := fmt.Sprintf(`{"wishlist":{"title":"New","description":"New description","is_default":true,"avatar":null%s}}`, tc.showRatingJSON)

			result := MakeUpdateWishlistUsecase(svc, nil, nil)(updateRequest(body, "u1"))
			if result.Error != nil {
				t.Fatalf("unexpected error: %+v", result.Error)
			}
			if svc.updates != 1 {
				t.Fatalf("updates = %d, want 1", svc.updates)
			}
			if svc.wishlist.ShowRating != tc.want {
				t.Fatalf("show_rating = %v, want %v", svc.wishlist.ShowRating, tc.want)
			}
			if svc.wishlist.Title != "New" || svc.wishlist.Description != "New description" {
				t.Fatalf("title/description not updated: %+v", svc.wishlist)
			}
			if !svc.wishlist.IsArchived {
				t.Fatal("unrelated is_archived flag was lost")
			}
		})
	}
}

func TestUpdateWishlistRequestContract(t *testing.T) {
	accepted := []struct {
		name string
		body string
	}{
		{
			name: "legacy four fields",
			body: `{"wishlist":{"title":"T","description":"D","is_default":false,"avatar":null}}`,
		},
		{
			name: "legacy plus show_rating true",
			body: `{"wishlist":{"title":"T","description":"D","is_default":false,"avatar":null,"show_rating":true}}`,
		},
		{
			name: "legacy plus show_rating false",
			body: `{"wishlist":{"title":"T","description":"D","is_default":false,"avatar":null,"show_rating":false}}`,
		},
		{
			name: "avatar object",
			body: `{"wishlist":{"title":"T","description":"D","is_default":false,"avatar":{"id":"img-1"},"show_rating":true}}`,
		},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeWishlistService{wishlist: &wishlistPkg.Wishlist{ID: "w1", UserID: "u1"}}
			result := MakeUpdateWishlistUsecase(svc, nil, nil)(updateRequest(tc.body, "u1"))
			if result.Error != nil {
				t.Fatalf("unexpected error: %+v", result.Error)
			}
			if svc.updates != 1 {
				t.Fatalf("updates = %d, want 1", svc.updates)
			}
		})
	}

	rejected := []struct {
		name string
		body string
	}{
		{
			name: "unknown wishlist field",
			body: `{"wishlist":{"title":"T","description":"D","is_default":false,"unexpected":1}}`,
		},
		{
			name: "show_rating wrong type",
			body: `{"wishlist":{"title":"T","description":"D","is_default":false,"show_rating":"yes"}}`,
		},
		{
			name: "unknown top-level field",
			body: `{"wishlist":{"title":"T","description":"D","is_default":false},"unexpected":{}}`,
		},
	}
	for _, tc := range rejected {
		t.Run(tc.name, func(t *testing.T) {
			svc := &fakeWishlistService{wishlist: &wishlistPkg.Wishlist{ID: "w1", UserID: "u1", ShowRating: true}}
			result := MakeUpdateWishlistUsecase(svc, nil, nil)(updateRequest(tc.body, "u1"))
			if result.Error == nil {
				t.Fatal("expected an error")
			}
			if result.Error.Type != httputil.ErrorBadData {
				t.Fatalf("error type = %q, want bad_data", result.Error.Type)
			}
			if svc.updates != 0 {
				t.Fatalf("updates = %d, want 0", svc.updates)
			}
		})
	}
}

func TestUpdateWishlistRejectsNonOwner(t *testing.T) {
	svc := &fakeWishlistService{wishlist: &wishlistPkg.Wishlist{ID: "w1", UserID: "other", ShowRating: true}}
	body := `{"wishlist":{"title":"T","description":"D","is_default":false,"show_rating":false}}`

	result := MakeUpdateWishlistUsecase(svc, nil, nil)(updateRequest(body, "u1"))
	if result.Error == nil || result.Error.Type != httputil.ErrorForbidden {
		t.Fatalf("error = %+v, want forbidden", result.Error)
	}
	if svc.updates != 0 {
		t.Fatalf("updates = %d, want 0", svc.updates)
	}
	if !svc.wishlist.ShowRating {
		t.Fatal("non-owner request changed show_rating")
	}
}
