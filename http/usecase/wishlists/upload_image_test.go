package wishlists

import (
	"context"
	"strings"
	"testing"
)

func TestUploadBase64ImageRejectsOversizedInput(t *testing.T) {
	// 6 MiB of base64 'A' decodes to ~4.5 MiB, above maxDecodedImageBytes.
	big := strings.Repeat("A", 6<<20)
	_, res := UploadBase64Image(context.Background(), nil, nil, big)
	if res.Error == nil {
		t.Fatal("expected an error for an oversized image")
	}
	if res.Error.ErrorKey != "image_too_large" {
		t.Fatalf("error_key = %q, want image_too_large", res.Error.ErrorKey)
	}
}
