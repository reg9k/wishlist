package parselink

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/grulex/go-wishlist/http/httputil"
	"github.com/grulex/go-wishlist/marketparse"
)

func TestParserErrorMapping(t *testing.T) {
	res := parserError(marketparse.ErrInvalidURL)
	if res.Error == nil || res.Error.Type != httputil.ErrorBadData || res.Error.ErrorKey != "invalid_url" {
		t.Fatalf("invalid url mapping: %+v", res.Error)
	}
	if res.Error.GetHttpStatus() != http.StatusBadRequest {
		t.Fatalf("invalid url status = %d, want 400", res.Error.GetHttpStatus())
	}

	timeout := &marketparse.BrowserParseError{Host: "ozon.ru", Err: context.DeadlineExceeded}
	res = parserError(timeout)
	if res.Error == nil || res.Error.Type != httputil.ErrorGatewayTimeout || res.Error.ErrorKey != "parser_timeout" {
		t.Fatalf("timeout mapping: %+v", res.Error)
	}
	if res.Error.GetHttpStatus() != http.StatusGatewayTimeout {
		t.Fatalf("timeout status = %d, want 504", res.Error.GetHttpStatus())
	}

	res = parserError(errors.New("browser parser status 502"))
	if res.Error == nil || res.Error.Type != httputil.ErrorBadGateway || res.Error.ErrorKey != "parser_unavailable" {
		t.Fatalf("upstream failure mapping: %+v", res.Error)
	}
	if res.Error.GetHttpStatus() != http.StatusBadGateway {
		t.Fatalf("upstream failure status = %d, want 502", res.Error.GetHttpStatus())
	}
}
