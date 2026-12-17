package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/gorilla/mux"
	authPkg "github.com/grulex/go-wishlist/pkg/auth"
	imagePkg "github.com/grulex/go-wishlist/pkg/image"
	userPkg "github.com/grulex/go-wishlist/pkg/user"
	wishlistPkg "github.com/grulex/go-wishlist/pkg/wishlist"
	"github.com/grulex/go-wishlist/translate"
	"github.com/jmoiron/sqlx"
	"gopkg.in/guregu/null.v4"
	"log"
	httpPkg "net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type authService interface {
	Get(ctx context.Context, method authPkg.Method, socialID authPkg.SocialID) (*authPkg.Auth, error)
	MakeCreateTransaction(ctx context.Context, method authPkg.Method, socialID authPkg.SocialID) (*sqlx.Tx, error)
	GetByTransaction(ctx context.Context, tx *sqlx.Tx, method authPkg.Method, socialID authPkg.SocialID) (*authPkg.Auth, error)
	CreateByTransaction(ctx context.Context, tx *sqlx.Tx, auth *authPkg.Auth) error
}

type userService interface {
	Create(ctx context.Context, user *userPkg.User) error
	CreateByTransaction(ctx context.Context, tx *sqlx.Tx, user *userPkg.User) error
}

type wishlistService interface {
	Create(ctx context.Context, wishlist *wishlistPkg.Wishlist) error
	CreateByTransaction(ctx context.Context, tx *sqlx.Tx, wishlist *wishlistPkg.Wishlist) error
}

const defaultAvatarImageID = imagePkg.ID("0fc13627-7e95-4bde-ac63-e962969b921a")

const (
	// defaultInitDataTTL bounds how long a Telegram WebApp initData token may be
	// replayed after it was issued (auth_date).
	defaultInitDataTTL = time.Hour
	// initDataMaxFutureSkew tolerates small clock differences between Telegram
	// and the backend.
	initDataMaxFutureSkew = 5 * time.Minute
	// initDataTTLEnv optionally overrides the TTL (in seconds).
	initDataTTLEnv = "INIT_DATA_TTL_SECONDS"
)

func initDataTTL() time.Duration {
	if raw := strings.TrimSpace(os.Getenv(initDataTTLEnv)); raw != "" {
		if secs, err := strconv.ParseInt(raw, 10, 64); err == nil && secs > 0 {
			return time.Duration(secs) * time.Second
		}
	}
	return defaultInitDataTTL
}

// validateAuthDate rejects initData without auth_date, with a malformed
// timestamp, issued too far in the future, or older than ttl.
func validateAuthDate(raw string, now time.Time, ttl time.Duration) error {
	if raw == "" {
		return errors.New("auth_date is missing")
	}
	ts, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || ts <= 0 {
		return errors.New("auth_date is invalid")
	}
	authTime := time.Unix(ts, 0)
	if authTime.After(now.Add(initDataMaxFutureSkew)) {
		return errors.New("auth_date is in the future")
	}
	if now.Sub(authTime) > ttl {
		return errors.New("auth_date is too old")
	}
	return nil
}

type telegramUser struct {
	ID              int    `json:"id"`
	FirstName       string `json:"first_name"`
	LastName        string `json:"last_name"`
	Username        string `json:"username"`
	LanguageCode    string `json:"language_code"`
	IsPremium       bool   `json:"is_premium"`
	AllowsWriteToPm bool   `json:"allows_write_to_pm"`
}

func NewTelegramAuthMiddleware(
	authService authService,
	userService userService,
	wishlistService wishlistService,
	telegramBotToken string,
) mux.MiddlewareFunc {
	return func(next httpPkg.Handler) httpPkg.Handler {
		return httpPkg.HandlerFunc(func(w httpPkg.ResponseWriter, r *httpPkg.Request) {
			var query url.Values

			// auth header
			authHeader := r.Header.Get("Authorization")
			// base64 decode
			authHeaderBytes, err := base64.StdEncoding.DecodeString(authHeader)
			authHeader = string(authHeaderBytes)
			if len(authHeader) == 0 || err != nil {
				if err != nil {
					next.ServeHTTP(w, r)
					return
				}
			}

			query, err = url.ParseQuery(authHeader)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}

			hash := query.Get("hash")
			if len(hash) == 0 {
				next.ServeHTTP(w, r)
				return
			}

			authCheckString, err := getAuthCheckString(query)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}

			secretKey := getHmac256Signature([]byte("WebAppData"), []byte(telegramBotToken))
			expectedHash := getHmac256Signature(secretKey, []byte(authCheckString))
			providedHash, err := hex.DecodeString(hash)
			if err != nil || len(providedHash) != len(expectedHash) || !hmac.Equal(expectedHash, providedHash) {
				next.ServeHTTP(w, r)
				return
			}

			// initData is a bearer token: do not accept stale/replayed tokens.
			if err := validateAuthDate(query.Get("auth_date"), time.Now(), initDataTTL()); err != nil {
				next.ServeHTTP(w, r)
				return
			}

			tgUser := telegramUser{}
			err = json.Unmarshal([]byte(query.Get("user")), &tgUser)
			if err != nil {
				next.ServeHTTP(w, r)
				return
			}

			socialID := authPkg.SocialID(null.NewString(strconv.Itoa(tgUser.ID), true))
			auth, err := authService.Get(r.Context(), authPkg.MethodTelegram, socialID)
			if err != nil && !errors.Is(err, authPkg.ErrNotFound) {
				// A database failure is not an authentication failure: return
				// 503 so clients retry instead of treating the token as invalid.
				log.Printf("auth: get auth failed: %v", err)
				writeServiceUnavailable(w)
				return
			}
			if auth == nil {
				auth, err = registerTelegramUser(r.Context(), userService, authService, wishlistService, tgUser)
				if err != nil {
					log.Printf("auth: registration failed: %v", err)
					writeServiceUnavailable(w)
					return
				}
			}

			r = r.WithContext(authPkg.NewContext(r.Context(), auth))
			next.ServeHTTP(w, r)
		})
	}
}

// writeServiceUnavailable is used for internal/DB failures in the auth
// middleware. The JSON shape matches HandleError so the miniapp can parse it.
func writeServiceUnavailable(w httpPkg.ResponseWriter) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(httpPkg.StatusServiceUnavailable)
	_, _ = w.Write([]byte(`{"error":{"type":"internal","error_key":"service_unavailable","message":"Service temporarily unavailable"}}`))
}

// get alphabetic sorted query string
func getAuthCheckString(values url.Values) (string, error) {
	paramKeys := make([]string, 0)
	for key, v := range values {
		if key == "hash" {
			continue
		}
		if len(v) != 1 {
			return "", errors.New("is not a valid auth query")
		}
		paramKeys = append(paramKeys, key)
	}

	// sort keys
	sort.Strings(paramKeys)

	dataCheckArr := make([]string, len(paramKeys))
	for i, key := range paramKeys {
		dataCheckArr[i] = key + "=" + values.Get(key)
	}

	return strings.Join(dataCheckArr, "\n"), nil
}

func getHmac256Signature(secretKey []byte, data []byte) []byte {
	mac := hmac.New(sha256.New, secretKey)
	mac.Write(data)
	sum := mac.Sum(nil)
	return sum
}

// registerMu serialises registrations inside this process. In PostgreSQL mode
// the per-user advisory lock in StartCreateTransaction does the real cross-
// instance serialisation; the mutex closes the same race for the in-memory
// storage where there is no transaction/lock at all.
var registerMu sync.Mutex

func registerTelegramUser(
	ctx context.Context,
	userService userService,
	authService authService,
	wService wishlistService,
	tgUser telegramUser,
) (*authPkg.Auth, error) {
	method := authPkg.MethodTelegram
	socialID := authPkg.SocialID(null.NewString(strconv.Itoa(tgUser.ID), true))

	registerMu.Lock()
	defer registerMu.Unlock()

	translator := translate.NewTranslator("en")
	createAuthTransaction, err := authService.MakeCreateTransaction(ctx, method, socialID)
	if err != nil {
		return nil, err
	}
	defer func() {
		if createAuthTransaction != nil {
			_ = createAuthTransaction.Rollback()
		}
	}()

	// Re-check under the per-user lock: a concurrent first request (the
	// frontend sends several at once) may have registered the user while this
	// request was waiting. Returning the existing auth creates no orphan user.
	existing, err := authService.GetByTransaction(ctx, createAuthTransaction, method, socialID)
	if err == nil && existing != nil {
		return existing, nil
	}
	if err != nil && !errors.Is(err, authPkg.ErrNotFound) {
		return nil, err
	}

	user := &userPkg.User{
		FullName: tgUser.FirstName + " " + tgUser.LastName,
		Language: userPkg.Language(tgUser.LanguageCode),
	}

	err = userService.CreateByTransaction(ctx, createAuthTransaction, user)
	if err != nil {
		return nil, err
	}

	wishlistId := strconv.Itoa(tgUser.ID)
	if tgUser.Username != "" {
		wishlistId = tgUser.Username
	}

	name := tgUser.Username
	if name == "" {
		name = tgUser.FirstName
	}
	avatar := defaultAvatarImageID
	newWishlist := &wishlistPkg.Wishlist{
		ID:          wishlistPkg.ID(wishlistId),
		UserID:      user.ID,
		IsDefault:   true,
		Title:       translator.Translate(string(user.Language), "wishlist_title") + " — " + name,
		Description: translator.Translate(string(user.Language), "init_description"),
		IsArchived:  false,
		Avatar:      &avatar,
	}

	err = wService.CreateByTransaction(ctx, createAuthTransaction, newWishlist)
	if err != nil {
		return nil, err
	}

	auth := &authPkg.Auth{
		Method:   method,
		SocialID: socialID,
		UserID:   user.ID,
	}
	err = authService.CreateByTransaction(ctx, createAuthTransaction, auth)
	if err != nil {
		return nil, err
	}
	if createAuthTransaction != nil {
		if err = createAuthTransaction.Commit(); err != nil {
			return nil, err
		}
		createAuthTransaction = nil // do not roll back after a successful commit
	}

	return auth, nil
}
