package parselink

import (
	"context"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strings"

	"github.com/grulex/go-wishlist/http/httputil"
	"github.com/grulex/go-wishlist/marketparse"
	authPkg "github.com/grulex/go-wishlist/pkg/auth"
)

type priceResponse struct {
	Amount   string `json:"amount"`
	Currency string `json:"currency"`
}

type parseLinkResponse struct {
	Source      string         `json:"source"`
	URL         string         `json:"url"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Price       *priceResponse `json:"price"`
	ImageBase64 string         `json:"image_base64"`
}

// parserError maps parser failures: an invalid/blocked URL stays 400
// invalid_url, an upstream parser timeout is 504 parser_timeout, any other
// parser/relay failure is 502 parser_unavailable. Previously every error was
// reported as 400 invalid_url, and browser-parser failures were swallowed into
// a degraded 200 response.
func parserError(err error) httputil.HandleResult {
	if errors.Is(err, marketparse.ErrInvalidURL) {
		return httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:     httputil.ErrorBadData,
				ErrorKey: "invalid_url",
				Message:  "invalid url",
				Err:      err,
			},
		}
	}
	key := "parser_unavailable"
	typ := httputil.ErrorBadGateway
	message := "parser is unavailable"
	var netErr net.Error
	if errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &netErr) && netErr.Timeout()) {
		key = "parser_timeout"
		typ = httputil.ErrorGatewayTimeout
		message = "parser timed out"
	}
	return httputil.HandleResult{
		Error: &httputil.HandleError{
			Type:     typ,
			ErrorKey: key,
			Message:  message,
			Err:      err,
		},
	}
}

func MakeParseLinkUsecase() httputil.HttpUseCase {
	return func(r *http.Request) httputil.HandleResult {
		if _, ok := authPkg.FromContext(r.Context()); !ok {
			return httputil.HandleResult{
				Error: &httputil.HandleError{
					Type:     httputil.ErrorBadAuth,
					ErrorKey: "unauthorized",
					Message:  "Unauthorized",
				},
			}
		}

		rawURL := strings.TrimSpace(r.URL.Query().Get("url"))
		if rawURL == "" {
			return httputil.HandleResult{
				Error: &httputil.HandleError{
					Type:     httputil.ErrorBadData,
					ErrorKey: "url_required",
					Message:  "url query parameter is required",
				},
			}
		}

		parsed, err := marketparse.ParseContext(r.Context(), rawURL)
		if err != nil {
			return parserError(err)
		}
		if parsed == nil {
			return parserError(errors.New("parser returned an empty result"))
		}
		if parsed.BrowserErr != nil {
			// The browser parser failed; the result is only a degraded fallback.
			// Report the upstream failure instead of returning partial data.
			return parserError(parsed.BrowserErr)
		}

		payload := parseLinkResponse{
			Source:      parsed.Source,
			URL:         rawURL,
			Title:       parsed.Title,
			Description: parsed.Description,
			ImageBase64: base64.StdEncoding.EncodeToString(parsed.ImageBytes),
		}
		if parsed.PriceAmount != "" {
			payload.Price = &priceResponse{
				Amount:   parsed.PriceAmount,
				Currency: parsed.PriceCurrency,
			}
		}

		return httputil.HandleResult{
			Payload: payload,
			Type:    httputil.ResponseTypeJson,
		}
	}
}
