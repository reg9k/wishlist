package update_wishlist_item

import (
	"context"
	"errors"
	"github.com/gorilla/mux"
	"github.com/grulex/go-wishlist/http/httputil"
	"github.com/grulex/go-wishlist/http/usecase/types"
	"github.com/grulex/go-wishlist/http/usecase/wishlists"
	authPkg "github.com/grulex/go-wishlist/pkg/auth"
	filePkg "github.com/grulex/go-wishlist/pkg/file"
	imagePkg "github.com/grulex/go-wishlist/pkg/image"
	productPkg "github.com/grulex/go-wishlist/pkg/product"
	"github.com/grulex/go-wishlist/pkg/txctx"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
	"io"
	"log"
	"net/http"
)

type requestJson struct {
	Product            types.Product `json:"product"`
	IsBookingAvailable bool          `json:"is_booking_available,omitempty"`
}

type wishlistService interface {
	Get(ctx context.Context, id wishlistPkg.ID) (*wishlistPkg.Wishlist, error)
	SetBookingAvailabilityForItem(ctx context.Context, itemID wishlistPkg.ItemID, isAvailable bool) error
	GetWishlistItem(ctx context.Context, itemID wishlistPkg.ItemID) (*wishlistPkg.Item, error)
}

type productService interface {
	Get(ctx context.Context, id productPkg.ID) (*productPkg.Product, error)
	Update(ctx context.Context, product *productPkg.Product) error
}

type fileService interface {
	UploadPhoto(ctx context.Context, reader io.Reader) ([]filePkg.ImageSize, error)
}

type imageService interface {
	Create(ctx context.Context, image *imagePkg.Image) error
}

var errRollback = errors.New("rollback")

func internalError(message string, err error) httputil.HandleResult {
	return httputil.HandleResult{
		Error: &httputil.HandleError{
			Type:    httputil.ErrorInternal,
			Message: message,
			Err:     err,
		},
	}
}

func notFound(message string, err error) httputil.HandleResult {
	return httputil.HandleResult{
		Error: &httputil.HandleError{
			Type:     httputil.ErrorNotFound,
			ErrorKey: "not_found",
			Message:  message,
			Err:      err,
		},
	}
}

func MakeUpdateWishlistItemUsecase(
	wService wishlistService,
	pService productService,
	fService fileService,
	iService imageService,
	txManager txctx.Runner,
) httputil.HttpUseCase {
	if txManager == nil {
		txManager = txctx.NoopRunner{}
	}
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

		handleResult, valid := wishlists.IsValidWishlistAccess(r.Context(), wService, wishlistID, auth)
		if !valid {
			return handleResult
		}

		jsonRequest := requestJson{}
		// Not strict: miniapp sends price_from.amount alongside number/currency.
		if err := httputil.DecodeJSONBody(r, &jsonRequest, false); err != nil {
			return httputil.HandleResult{
				Error: &httputil.HandleError{
					Type:    httputil.ErrorBadData,
					Message: "Error decoding json request",
					Err:     err,
				},
			}
		}

		itemID := wishlistPkg.ItemID{
			WishlistID: wishlistPkg.ID(wishlistID),
			ProductID:  productPkg.ID(productID),
		}

		// Booking flag, optional new image and product update are saved in one
		// transaction so a failure cannot leave an uploaded file/image or a
		// half-applied update behind.
		var failure *httputil.HandleResult
		err := txManager.WithTx(r.Context(), func(ctx context.Context) error {
			if _, err := wService.GetWishlistItem(ctx, itemID); err != nil {
				if errors.Is(err, wishlistPkg.ErrItemNotFound) {
					res := notFound("wishlist item not found", err)
					failure = &res
				} else {
					res := internalError("Error getting wishlist item", err)
					failure = &res
				}
				return errRollback
			}
			if err := wService.SetBookingAvailabilityForItem(ctx, itemID, jsonRequest.IsBookingAvailable); err != nil {
				if errors.Is(err, wishlistPkg.ErrItemNotFound) {
					res := notFound("wishlist item not found", err)
					failure = &res
				} else {
					res := internalError("Error setting booking availability for item", err)
					failure = &res
				}
				return errRollback
			}

			product, err := pService.Get(ctx, productPkg.ID(productID))
			if err != nil {
				if errors.Is(err, productPkg.ErrNotFound) {
					res := notFound("product not found", err)
					failure = &res
				} else {
					res := internalError("Error getting product", err)
					failure = &res
				}
				return errRollback
			}
			product.Title = jsonRequest.Product.Title
			product.Description = jsonRequest.Product.Description
			product.Url = jsonRequest.Product.Url
			product.Price = jsonRequest.Product.PriceFrom
			if jsonRequest.Product.Image != nil && jsonRequest.Product.Image.ID == "" {
				newImage, result := wishlists.UploadBase64Image(ctx, fService, iService, jsonRequest.Product.Image.Src)
				if result.Error != nil {
					log.Printf("Error uploading image: %v, %+v\n", result.Error, jsonRequest.Product.Image)
					failure = &result
					return errRollback
				}
				product.ImageID = &newImage.ID
			}
			if err := pService.Update(ctx, product); err != nil {
				res := internalError("Error updating product", err)
				failure = &res
				return errRollback
			}
			return nil
		})
		if failure != nil {
			return *failure
		}
		if err != nil {
			return internalError("Error updating wishlist item", err)
		}
		return httputil.HandleResult{}
	}
}
