package httputil

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestResponseErrorSetsContentTypeAndHandlesNilErr(t *testing.T) {
	for _, tc := range []struct {
		typ    errorType
		status int
	}{
		{ErrorNotFound, http.StatusNotFound},
		{ErrorBadData, http.StatusBadRequest},
		{ErrorBadAuth, http.StatusUnauthorized},
		{ErrorForbidden, http.StatusForbidden},
		{ErrorTooManyRequests, http.StatusTooManyRequests},
		{ErrorBadGateway, http.StatusBadGateway},
		{ErrorGatewayTimeout, http.StatusGatewayTimeout},
	} {
		rec := httptest.NewRecorder()
		// Err is deliberately nil: logging must not panic on it.
		responseError(&HandleError{Type: tc.typ, ErrorKey: "k", Message: "m"}, rec)
		if rec.Code != tc.status {
			t.Errorf("%s: status = %d, want %d", tc.typ, rec.Code, tc.status)
		}
		if ct := rec.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
			t.Errorf("%s: Content-Type = %q, want application/json", tc.typ, ct)
		}
		if !strings.Contains(rec.Body.String(), `"error_key":"k"`) {
			t.Errorf("%s: body = %s", tc.typ, rec.Body.String())
		}
	}
}

func TestResponseErrorNilHandleErrorDoesNotPanic(t *testing.T) {
	rec := httptest.NewRecorder()
	responseError(nil, rec)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", rec.Code)
	}
}

func TestResponseOkCustomStatus(t *testing.T) {
	rec := httptest.NewRecorder()
	responseOk(HandleResult{Payload: struct {
		Alive bool `json:"alive"`
	}{false}, Type: ResponseTypeJson, Status: http.StatusServiceUnavailable}, rec)
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503", rec.Code)
	}
	if !strings.Contains(rec.Body.String(), `"alive":false`) {
		t.Fatalf("body = %s", rec.Body.String())
	}
}

func TestDecodeJSONBody(t *testing.T) {
	type payload struct {
		A string `json:"a"`
	}
	req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"a":"x","extra":1}`))
	var p payload
	if err := DecodeJSONBody(req, &p, false); err != nil || p.A != "x" {
		t.Fatalf("non-strict decode: %v, %+v", err, p)
	}

	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"a":"x","extra":1}`))
	if err := DecodeJSONBody(req, &p, true); err == nil {
		t.Fatal("strict decode should reject unknown field")
	}

	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"a":"x"} {"a":"y"}`))
	if err := DecodeJSONBody(req, &p, false); err == nil {
		t.Fatal("decode should reject trailing JSON value")
	}

	req = httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"a":"x"}`))
	if err := DecodeJSONBody(req, &p, true); err != nil {
		t.Fatalf("valid strict decode: %v", err)
	}
}
