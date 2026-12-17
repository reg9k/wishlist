package httputil

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// DecodeJSONBody decodes a single JSON value from the request body and rejects
// trailing garbage. When strict is true unknown fields are rejected too (only
// enable it where the miniapp contract is known to send exactly the declared
// fields; add/update item payloads carry extra price_from.amount for
// compatibility, so they use strict=false).
func DecodeJSONBody(r *http.Request, dst interface{}, strict bool) error {
	dec := json.NewDecoder(r.Body)
	if strict {
		dec.DisallowUnknownFields()
	}
	if err := dec.Decode(dst); err != nil {
		return err
	}
	if err := dec.Decode(&struct{}{}); !errors.Is(err, io.EOF) {
		if err == nil {
			return errors.New("unexpected trailing JSON value")
		}
		return err
	}
	return nil
}
