package http

import (
	"context"
	"errors"
	"github.com/gorilla/mux"
	"github.com/grulex/go-wishlist/config"
	"github.com/grulex/go-wishlist/container"
	httpUtil "github.com/grulex/go-wishlist/http/httputil"
	"github.com/grulex/go-wishlist/http/middleware"
	"github.com/grulex/go-wishlist/http/usecase"
	"github.com/grulex/go-wishlist/http/usecase/images"
	"github.com/grulex/go-wishlist/http/usecase/parselink"
	"github.com/grulex/go-wishlist/http/usecase/users"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/add_product_to_wishlist"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/book_wishlist_item"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/get_wishlist"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/get_wishlist_items"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/remove_product_from_wishlist"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/subscribe_wishlist"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/unbook_wishlist_item"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/unsubscribe_wishlist"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/update_wishlist"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/update_wishlist_item"
	"github.com/grulex/go-wishlist/http/usecase/wishlists/update_wishlist_item_position"
	"net/http"
	"time"
)

type Server struct {
	httpServer *http.Server
}

func NewServer(listenAddr string, container *container.ServiceContainer, config *config.Config) *Server {
	r := mux.NewRouter()
	// Cap every request body (base64 images included) before it reaches a handler.
	r.Use(middleware.BodyLimit(middleware.MaxRequestBodyBytes))
	r.HandleFunc("/health", httpUtil.ResponseWrapper(usecase.MakeHealthCheckUsecase(container.Health))).Methods("GET")

	apiRouter := r.PathPrefix("/api").Subrouter()
	authMiddleware := middleware.NewTelegramAuthMiddleware(container.Auth, container.User, container.Wishlist, config.TelegramBotToken)
	apiRouter.Use(authMiddleware)

	apiRouter.HandleFunc("/images/{link_base64}", httpUtil.ResponseWrapper(
		images.MakeGetImageFileHandler(container.File),
	)).Methods("GET", "HEAD")

	// Expensive endpoint: launches a real browser on the parser host. Limit it
	// per authenticated user (default 10/min, burst 10; env-configurable).
	parseLimiter := middleware.RateLimitFromEnv()
	apiRouter.Handle("/parse_link", parseLimiter.Handler(httpUtil.ResponseWrapper(
		parselink.MakeParseLinkUsecase(),
	))).Methods("GET")

	apiRouter.HandleFunc("/profile", httpUtil.ResponseWrapper(
		users.MakeGetProfileUsecase(container.Subscribe, container.Wishlist, container.Image),
	)).Methods("GET")

	apiRouter.HandleFunc("/wishlists/{id}", httpUtil.ResponseWrapper(
		get_wishlist.MakeGetWishlistUsecase(container.Subscribe, container.Wishlist, container.Image),
	)).Methods("GET")

	apiRouter.HandleFunc("/wishlists/{id}", httpUtil.ResponseWrapper(
		update_wishlist.MakeUpdateWishlistUsecase(container.Wishlist, container.File, container.Image),
	)).Methods("PUT")

	apiRouter.HandleFunc("/wishlists/{id}/subscribe", httpUtil.ResponseWrapper(
		subscribe_wishlist.MakeSubscribeWishlistUsecase(container.Wishlist, container.Subscribe),
	)).Methods("POST")

	apiRouter.HandleFunc("/wishlists/{id}/unsubscribe", httpUtil.ResponseWrapper(
		unsubscribe_wishlist.MakeUnSubscribeWishlistUsecase(container.Wishlist, container.Subscribe),
	)).Methods("POST")

	apiRouter.HandleFunc("/wishlists/{id}/items", httpUtil.ResponseWrapper(
		get_wishlist_items.MakeGetWishlistItemsUsecase(container.Wishlist, container.Product, container.Image),
	)).Methods("GET")

	apiRouter.HandleFunc("/wishlists/{id}/items", httpUtil.ResponseWrapper(
		add_product_to_wishlist.MakeAddProductToWishlistUsecase(container.Wishlist, container.Product, container.File, container.Image, container.Tx),
	)).Methods("POST")

	apiRouter.HandleFunc("/wishlists/{id}/items/{productId}", httpUtil.ResponseWrapper(
		update_wishlist_item.MakeUpdateWishlistItemUsecase(container.Wishlist, container.Product, container.File, container.Image, container.Tx),
	)).Methods("PUT")

	apiRouter.HandleFunc("/wishlists/{id}/items/{productId}/position", httpUtil.ResponseWrapper(
		update_wishlist_item_position.MakeUpdateWishlistItemPositionUsecase(container.Wishlist),
	)).Methods("PUT")

	apiRouter.HandleFunc("/wishlists/{id}/items/{productId}/book", httpUtil.ResponseWrapper(
		book_wishlist_item.MakeBookWishlistItemUsecase(container.Wishlist),
	)).Methods("PUT")

	apiRouter.HandleFunc("/wishlists/{id}/items/{productId}/book", httpUtil.ResponseWrapper(
		unbook_wishlist_item.MakeUnBookWishlistItemUsecase(container.Wishlist),
	)).Methods("DELETE")

	apiRouter.HandleFunc("/wishlists/{id}/items/{productId}", httpUtil.ResponseWrapper(
		remove_product_from_wishlist.MakeRemoveProductFromWishlistUsecase(container.Wishlist),
	)).Methods("DELETE")

	server := &http.Server{
		Addr:    listenAddr,
		Handler: r,
		// ReadHeaderTimeout/ReadTimeout/IdleTimeout bound slow clients and idle
		// keep-alive connections (BE-10).
		ReadHeaderTimeout: time.Second * 10,
		ReadTimeout:       time.Second * 30,
		IdleTimeout:       time.Second * 60,
		// Must stay above the parser client timeout (90s, BE-11) plus fallback
		// work: the SSE/miniapp has its own 60s timeout.
		WriteTimeout: time.Second * 130,
	}
	return &Server{
		httpServer: server,
	}
}

func (s *Server) Run() error {
	if err := s.httpServer.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func (s *Server) Shutdown(ctx context.Context) error {
	return s.httpServer.Shutdown(ctx)
}
