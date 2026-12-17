package httputil

import "net/http"

type HttpUseCase func(r *http.Request) HandleResult
type responseType string

const (
	ResponseTypeJson responseType = "json"
	ResponseTypeHtml responseType = "html"
	ResponseTypeJpeg responseType = "jpeg"
)

type HandleResult struct {
	Payload interface{}
	Type    responseType
	Error   *HandleError
	// Status optionally overrides the HTTP status for successful responses
	// (0 means 200). Used by /health to return 503 with a JSON body.
	Status int
}

func (h HandleResult) HasError() bool {
	return h.Error != nil
}
