package update_wishlist_item_position

import (
	"context"
	"errors"
	"github.com/gorilla/mux"
	"github.com/grulex/go-wishlist/http/httputil"
	"github.com/grulex/go-wishlist/http/usecase/wishlists"
	authPkg "github.com/grulex/go-wishlist/pkg/auth"
	productPkg "github.com/grulex/go-wishlist/pkg/product"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
	"net/http"
)

type wishlistService interface {
	Get(ctx context.Context, id wishlistPkg.ID) (*wishlistPkg.Wishlist, error)
	SetItemPosition(ctx context.Context, itemID wishlistPkg.ItemID, afterProductID, beforeProductID *productPkg.ID) (float64, error)
}

type requestJson struct {
	AfterProductID  *string `json:"after_product_id"`
	BeforeProductID *string `json:"before_product_id"`
}

func MakeUpdateWishlistItemPositionUsecase(wService wishlistService) httputil.HttpUseCase {
	return func(r *http.Request) httputil.HandleResult {
		auth, ok := authPkg.FromContext(r.Context())
		if !ok {
			return httputil.HandleResult{
				Error: &httputil.HandleError{
					Message: "Unauthorized",
					Type:    httputil.ErrorBadAuth,
				},
			}
		}

		vars := mux.Vars(r)
		wishlistID, hasWishlistID := vars["id"]
		productID, hasProductID := vars["productId"]
		if !hasWishlistID || !hasProductID {
			return httputil.HandleResult{
				Error: &httputil.HandleError{
					Type:     httputil.ErrorNotFound,
					ErrorKey: "not_found",
					Message:  "incorrect path parameter",
					Err:      nil,
				},
			}
		}

		// only the wishlist owner can change item order
		handleResult, valid := wishlists.IsValidWishlistAccess(r.Context(), wService, wishlistID, auth)
		if !valid {
			return handleResult
		}

		request := requestJson{}
		// Strict: only after_product_id/before_product_id are part of the contract.
		if err := httputil.DecodeJSONBody(r, &request, true); err != nil {
			return httputil.HandleResult{
				Error: &httputil.HandleError{
					Type:     httputil.ErrorBadData,
					ErrorKey: "bad_item_json",
					Message:  "incorrect data in request body",
					Err:      nil,
				},
			}
		}

		var afterProductID, beforeProductID *productPkg.ID
		if request.AfterProductID != nil && *request.AfterProductID != "" {
			id := productPkg.ID(*request.AfterProductID)
			afterProductID = &id
		}
		if request.BeforeProductID != nil && *request.BeforeProductID != "" {
			id := productPkg.ID(*request.BeforeProductID)
			beforeProductID = &id
		}

		itemID := wishlistPkg.ItemID{
			WishlistID: wishlistPkg.ID(wishlistID),
			ProductID:  productPkg.ID(productID),
		}

		position, err := wService.SetItemPosition(r.Context(), itemID, afterProductID, beforeProductID)
		if err != nil {
			if errors.Is(err, wishlistPkg.ErrItemNotFound) {
				return httputil.HandleResult{
					Error: &httputil.HandleError{
						Type:     httputil.ErrorNotFound,
						ErrorKey: "not_found",
						Message:  "wishlist item not found",
						Err:      err,
					},
				}
			}
			if errors.Is(err, wishlistPkg.ErrInvalidPosition) {
				return httputil.HandleResult{
					Error: &httputil.HandleError{
						Type:     httputil.ErrorBadData,
						ErrorKey: "bad_position",
						Message:  "incorrect neighbors order",
						Err:      err,
					},
				}
			}
			return httputil.HandleResult{
				Error: &httputil.HandleError{
					Type:    httputil.ErrorInternal,
					Message: "Error updating wishlist item position",
					Err:     err,
				},
			}
		}

		payload := struct {
			Position float64 `json:"position"`
		}{
			Position: position,
		}

		return httputil.HandleResult{
			Payload: payload,
			Type:    httputil.ResponseTypeJson,
		}
	}
}
