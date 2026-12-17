package middleware

import "net/http"

// MaxRequestBodyBytes is the hard limit for API request bodies. It has to fit
// a base64-encoded image of up to 4 MiB (~5.6 MiB) plus JSON overhead.
const MaxRequestBodyBytes = 8 << 20 // 8 MiB

// BodyLimit wraps r.Body with http.MaxBytesReader so oversized request bodies
// cannot exhaust memory. GET/HEAD requests have no body and are left alone.
func BodyLimit(maxBytes int64) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Body != nil && r.Method != http.MethodGet && r.Method != http.MethodHead {
				r.Body = http.MaxBytesReader(w, r.Body, maxBytes)
			}
			next.ServeHTTP(w, r)
		})
	}
}
