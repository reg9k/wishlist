package usecase

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/grulex/go-wishlist/http/httputil"
)

type stubPinger struct{ err error }

func (s stubPinger) PingContext(context.Context) error { return s.err }

func TestHealthCheckDB(t *testing.T) {
	r := httptest.NewRequest(http.MethodGet, "/health", nil)

	res := MakeHealthCheckUsecase(stubPinger{})(r)
	if res.HasError() || res.Status != http.StatusOK {
		t.Fatalf("healthy: err=%v status=%d", res.Error, res.Status)
	}
	rec := httptest.NewRecorder()
	httputil.ResponseWrapper(MakeHealthCheckUsecase(stubPinger{}))(rec, r)
	if rec.Code != http.StatusOK || rec.Body.String() != `{"alive":true}` {
		t.Fatalf("healthy response: %d %s", rec.Code, rec.Body.String())
	}

	res = MakeHealthCheckUsecase(stubPinger{err: errors.New("db down")})(r)
	if res.Status != http.StatusServiceUnavailable {
		t.Fatalf("db down status = %d, want 503", res.Status)
	}
	rec = httptest.NewRecorder()
	httputil.ResponseWrapper(MakeHealthCheckUsecase(stubPinger{err: errors.New("db down")}))(rec, r)
	if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != `{"alive":false}` {
		t.Fatalf("db down response: %d %s", rec.Code, rec.Body.String())
	}

	// In-memory mode (no pinger) is always alive.
	res = MakeHealthCheckUsecase(nil)(r)
	if res.Status != http.StatusOK {
		t.Fatalf("no db status = %d, want 200", res.Status)
	}
}
