package add_product_to_wishlist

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

type wishlistService interface {
	Get(ctx context.Context, id wishlistPkg.ID) (*wishlistPkg.Wishlist, error)
	AddWishlistItem(ctx context.Context, item *wishlistPkg.Item) error
}

type productService interface {
	Create(ctx context.Context, product *productPkg.Product) error
	Get(ctx context.Context, id productPkg.ID) (*productPkg.Product, error)
}

type fileService interface {
	UploadPhoto(ctx context.Context, reader io.Reader) ([]filePkg.ImageSize, error)
}

type imageService interface {
	Create(ctx context.Context, image *imagePkg.Image) error
}

type requestJson struct {
	Product            types.Product `json:"product"`
	IsBookingAvailable bool          `json:"is_booking_available,omitempty"`
}

// errRollback is an internal sentinel: the handler result is already prepared
// in failure, the transaction only needs to roll back.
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

func MakeAddProductToWishlistUsecase(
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
		wishlistID, ok := vars["id"]
		if !ok {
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

		request := requestJson{}
		// Not strict: the miniapp sends price_from with an extra "amount" field
		// alongside "number"/"currency"; unknown-field rejection would break it.
		if err := httputil.DecodeJSONBody(r, &request, false); err != nil {
			return httputil.HandleResult{
				Error: &httputil.HandleError{
					Type:     httputil.ErrorBadData,
					ErrorKey: "bad_item_json",
					Message:  "incorrect data in request body",
					Err:      nil,
				},
			}
		}

		// Image/file rows, product row and wishlist item are written in one
		// transaction (BE-12): a failure at any step rolls everything back, so
		// no orphan product/image/file rows are left behind.
		var failure *httputil.HandleResult
		err := txManager.WithTx(r.Context(), func(ctx context.Context) error {
			product := &productPkg.Product{
				Title:       request.Product.Title,
				Price:       request.Product.PriceFrom,
				Description: request.Product.Description,
				Url:         request.Product.Url,
			}

			if request.Product.Image != nil && request.Product.Image.Src != "" {
				image, result := wishlists.UploadBase64Image(ctx, fService, iService, request.Product.Image.Src)
				if result.Error != nil {
					log.Printf("Error uploading image: %v, %+v\n", result.Error, request.Product.Image)
					failure = &result
					return errRollback
				}
				product.ImageID = &image.ID
			}

			// for "copy to my wishlist" feature
			if request.Product.ID != nil && *request.Product.ID != "" {
				// todo "cloned from" field
				p, err := pService.Get(ctx, *request.Product.ID)
				if err != nil {
					if errors.Is(err, productPkg.ErrNotFound) {
						failure = &httputil.HandleResult{
							Error: &httputil.HandleError{
								Type:     httputil.ErrorNotFound,
								ErrorKey: "not_found",
								Message:  "product not found",
								Err:      err,
							},
						}
					} else {
						res := internalError("Error getting product", err)
						failure = &res
					}
					return errRollback
				}

				product.Title = p.Title
				product.Price = p.Price
				product.Description = p.Description
				product.Url = p.Url
				product.ImageID = p.ImageID
			}

			if err := pService.Create(ctx, product); err != nil {
				res := internalError("Error creating product", err)
				failure = &res
				return errRollback
			}

			item := &wishlistPkg.Item{
				ID: wishlistPkg.ItemID{
					WishlistID: wishlistPkg.ID(wishlistID),
					ProductID:  product.ID,
				},
				IsBookingAvailable: request.IsBookingAvailable,
				IsBookedBy:         nil,
			}
			if err := wService.AddWishlistItem(ctx, item); err != nil {
				res := internalError("Error adding wishlist item", err)
				failure = &res
				return errRollback
			}
			return nil
		})
		if failure != nil {
			return *failure
		}
		if err != nil {
			return internalError("Error saving wishlist item", err)
		}
		return httputil.HandleResult{}
	}
}
