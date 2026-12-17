package middleware

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	authPkg "github.com/grulex/go-wishlist/pkg/auth"
	userPkg "github.com/grulex/go-wishlist/pkg/user"
)

func authedRequest(userID string) *http.Request {
	r := httptest.NewRequest(http.MethodGet, "/api/parse_link", nil)
	ctx := authPkg.NewContext(context.Background(), &authPkg.Auth{UserID: userPkg.ID(userID)})
	return r.WithContext(ctx)
}

func TestRateLimiterTokenBucket(t *testing.T) {
	now := time.Unix(1000, 0)
	l := NewRateLimiter(60, 3) // 1 token/sec, burst 3
	l.now = func() time.Time { return now }

	for i := 0; i < 3; i++ {
		if ok, _ := l.allow("u1"); !ok {
			t.Fatalf("request %d should be allowed (burst)", i+1)
		}
	}
	if ok, retry := l.allow("u1"); ok {
		t.Fatal("4th immediate request should be limited")
	} else if retry <= 0 {
		t.Fatalf("retryAfter = %v, want > 0", retry)
	}
	// A different user has an independent bucket.
	if ok, _ := l.allow("u2"); !ok {
		t.Fatal("other user should not be limited")
	}
	// One second later one token is refilled.
	now = now.Add(time.Second)
	if ok, _ := l.allow("u1"); !ok {
		t.Fatal("request after refill should be allowed")
	}
	if ok, _ := l.allow("u1"); ok {
		t.Fatal("second request in the same second should be limited")
	}
}

func TestRateLimitHandler(t *testing.T) {
	l := NewRateLimiter(60, 1)
	l.now = func() time.Time { return time.Unix(1000, 0) }
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	})
	h := l.Handler(ok)

	// Unauthenticated requests pass through (the handler returns 401).
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/parse_link", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("no-auth status = %d, want 200 (passed through)", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, authedRequest("u1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("first status = %d, want 200", rec.Code)
	}

	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, authedRequest("u1"))
	if rec.Code != http.StatusTooManyRequests {
		t.Fatalf("second status = %d, want 429", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, want application/json", ct)
	}
	if rec.Header().Get("Retry-After") == "" {
		t.Error("Retry-After header is missing")
	}
	if !strings.Contains(rec.Body.String(), `"rate_limited"`) {
		t.Errorf("body = %s, want rate_limited error", rec.Body.String())
	}
}

func TestRateLimitFromEnvDisabled(t *testing.T) {
	t.Setenv(parseLinkRatePerMinuteEnv, "0")
	if l := RateLimitFromEnv(); l != nil {
		t.Fatal("RateLimitFromEnv should return nil when the rate is <= 0")
	}
	// A nil limiter passes requests through.
	h := (*RateLimiter)(nil).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, authedRequest("u1"))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", rec.Code)
	}
}
