package usecase

import (
	"context"
	"log"
	"net/http"
	"time"

	"github.com/grulex/go-wishlist/http/httputil"
)

type dbPinger interface {
	PingContext(ctx context.Context) error
}

// MakeHealthCheckUsecase returns {alive:true} when the DB responds to a
// short PingContext (or when no DB is configured, e.g. the in-memory mode)
// and 503 {alive:false} when the database is unavailable.
func MakeHealthCheckUsecase(pinger dbPinger) httputil.HttpUseCase {
	return func(r *http.Request) httputil.HandleResult {
		alive := true
		if pinger != nil {
			ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
			err := pinger.PingContext(ctx)
			cancel()
			if err != nil {
				alive = false
				log.Printf("health: db ping failed: %v", err)
			}
		}
		payload := struct {
			Alive bool `json:"alive"`
		}{alive}

		status := http.StatusOK
		if !alive {
			status = http.StatusServiceUnavailable
		}
		return httputil.HandleResult{
			Payload: payload,
			Type:    httputil.ResponseTypeJson,
			Status:  status,
		}
	}
}
