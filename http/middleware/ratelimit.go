package middleware

import (
	"encoding/json"
	"math"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	authPkg "github.com/grulex/go-wishlist/pkg/auth"
	userPkg "github.com/grulex/go-wishlist/pkg/user"
)

// Rate limiter for expensive endpoints (GET /api/parse_link launches a real
// browser). Per-user token bucket; defaults: 10 requests/minute, burst 10.
// The limits are configurable through PARSE_LINK_RATE_PER_MINUTE and
// PARSE_LINK_RATE_BURST; a non-positive rate disables the limiter.
const (
	parseLinkRatePerMinuteEnv = "PARSE_LINK_RATE_PER_MINUTE"
	parseLinkRateBurstEnv     = "PARSE_LINK_RATE_BURST"
	defaultParseRatePerMinute = 10.0
	defaultParseRateBurst     = 10
)

type tokenBucket struct {
	tokens float64
	last   time.Time
}

// RateLimiter is a per-user token bucket.
type RateLimiter struct {
	mu      sync.Mutex
	buckets map[userPkg.ID]*tokenBucket
	perSec  float64
	burst   float64
	now     func() time.Time
}

func NewRateLimiter(perMinute float64, burst int) *RateLimiter {
	if burst <= 0 {
		burst = int(math.Ceil(perMinute))
		if burst <= 0 {
			burst = 1
		}
	}
	return &RateLimiter{
		buckets: make(map[userPkg.ID]*tokenBucket),
		perSec:  perMinute / 60,
		burst:   float64(burst),
		now:     time.Now,
	}
}

// RateLimitFromEnv builds the limiter from environment variables. It returns
// nil when rate limiting is disabled.
func RateLimitFromEnv() *RateLimiter {
	perMinute := defaultParseRatePerMinute
	if raw := strings.TrimSpace(os.Getenv(parseLinkRatePerMinuteEnv)); raw != "" {
		if v, err := strconv.ParseFloat(raw, 64); err == nil {
			perMinute = v
		}
	}
	burst := defaultParseRateBurst
	if raw := strings.TrimSpace(os.Getenv(parseLinkRateBurstEnv)); raw != "" {
		if v, err := strconv.Atoi(raw); err == nil {
			burst = v
		}
	}
	if perMinute <= 0 {
		return nil
	}
	return NewRateLimiter(perMinute, burst)
}

func (l *RateLimiter) allow(id userPkg.ID) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.perSec <= 0 {
		return true, 0
	}
	now := l.now()
	b, ok := l.buckets[id]
	if !ok {
		b = &tokenBucket{tokens: l.burst, last: now}
		l.buckets[id] = b
		if len(l.buckets) > 4096 {
			l.cleanupLocked(now)
		}
	}
	if elapsed := now.Sub(b.last).Seconds(); elapsed > 0 {
		b.tokens = math.Min(l.burst, b.tokens+elapsed*l.perSec)
	}
	b.last = now
	if b.tokens >= 1 {
		b.tokens--
		return true, 0
	}
	wait := time.Duration(math.Ceil((1-b.tokens)/l.perSec)) * time.Second
	return false, wait
}

func (l *RateLimiter) cleanupLocked(now time.Time) {
	for id, b := range l.buckets {
		if now.Sub(b.last) > 10*time.Minute {
			delete(l.buckets, id)
		}
	}
	if len(l.buckets) > 16384 {
		// Extreme case: drop the map instead of growing without bound.
		l.buckets = make(map[userPkg.ID]*tokenBucket)
	}
}

// Handler rejects requests over the limit with 429. Requests without an
// authenticated user are passed through (the handler itself returns 401).
// A nil limiter passes everything through.
func (l *RateLimiter) Handler(next http.Handler) http.Handler {
	if l == nil {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth, ok := authPkg.FromContext(r.Context())
		if !ok {
			next.ServeHTTP(w, r)
			return
		}
		allowed, retryAfter := l.allow(auth.UserID)
		if !allowed {
			w.Header().Set("Content-Type", "application/json")
			if retryAfter > 0 {
				w.Header().Set("Retry-After", strconv.Itoa(int(math.Ceil(retryAfter.Seconds()))))
			}
			w.WriteHeader(http.StatusTooManyRequests)
			_ = json.NewEncoder(w).Encode(map[string]interface{}{
				"error": map[string]string{
					"type":      "too_many_requests",
					"error_key": "rate_limited",
					"message":   "too many parse requests, try again later",
				},
			})
			return
		}
		next.ServeHTTP(w, r)
	})
}
