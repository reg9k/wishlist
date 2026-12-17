package wishlists

import (
	"bytes"
	"context"
	"encoding/base64"
	"github.com/corona10/goimagehash"
	"github.com/grulex/go-wishlist/http/httputil"
	filePkg "github.com/grulex/go-wishlist/pkg/file"
	imagePkg "github.com/grulex/go-wishlist/pkg/image"
	"image"
	_ "image/png"
	"io"
)

type fileService interface {
	UploadPhoto(ctx context.Context, reader io.Reader) ([]filePkg.ImageSize, error)
}

type imageService interface {
	Create(ctx context.Context, image *imagePkg.Image) error
}

const (
	// maxDecodedImageBytes / maxImagePixels / maxImageDimension bound the
	// base64 image input: the HTTP body limit alone does not stop a
	// decompression bomb (small file, huge width*height).
	maxDecodedImageBytes = 4 << 20 // 4 MiB decoded
	maxImagePixels       = 25_000_000
	maxImageDimension    = 10000
)

func UploadBase64Image(ctx context.Context, fService fileService, iService imageService, base64image string) (*imagePkg.Image, httputil.HandleResult) {
	if base64.StdEncoding.DecodedLen(len(base64image)) > maxDecodedImageBytes {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:     httputil.ErrorBadData,
				ErrorKey: "image_too_large",
				Message:  "image is too large",
			},
		}
	}
	decodedSrc, err := base64.StdEncoding.DecodeString(base64image)
	if err != nil {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:    httputil.ErrorBadData,
				Message: "invalid base64 image",
				Err:     err,
			},
		}
	}
	if len(decodedSrc) > maxDecodedImageBytes {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:     httputil.ErrorBadData,
				ErrorKey: "image_too_large",
				Message:  "image is too large",
			},
		}
	}
	// Check dimensions before decoding all pixels: guards against
	// decompression bombs.
	cfg, _, err := image.DecodeConfig(bytes.NewReader(decodedSrc))
	if err != nil {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:    httputil.ErrorBadData,
				Message: "invalid jpeg image",
				Err:     err,
			},
		}
	}
	if cfg.Width <= 0 || cfg.Height <= 0 ||
		cfg.Width > maxImageDimension || cfg.Height > maxImageDimension ||
		int64(cfg.Width)*int64(cfg.Height) > maxImagePixels {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:     httputil.ErrorBadData,
				ErrorKey: "image_too_large",
				Message:  "image dimensions are too large",
			},
		}
	}
	imageObject, _, err := image.Decode(bytes.NewReader(decodedSrc))
	if err != nil {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:    httputil.ErrorBadData,
				Message: "invalid jpeg image",
				Err:     err,
			},
		}
	}
	aHash, err := goimagehash.AverageHash(imageObject)
	if err != nil {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:    httputil.ErrorBadData,
				Message: "invalid jpeg image",
				Err:     err,
			},
		}
	}
	pHash, err := goimagehash.PerceptionHash(imageObject)
	if err != nil {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:    httputil.ErrorBadData,
				Message: "invalid jpeg image",
				Err:     err,
			},
		}
	}
	dHash, err := goimagehash.DifferenceHash(imageObject)
	if err != nil {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:    httputil.ErrorBadData,
				Message: "invalid jpeg image",
				Err:     err,
			},
		}
	}

	imageSizes, err := fService.UploadPhoto(ctx, bytes.NewReader(decodedSrc))
	if err != nil {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:    httputil.ErrorInternal,
				Message: "Error uploading avatar",
				Err:     err,
			},
		}
	}
	sizes := make([]imagePkg.Size, len(imageSizes))
	for i, size := range imageSizes {
		sizes[i] = imagePkg.Size{
			Width:    size.Width,
			Height:   size.Height,
			FileLink: size.Link,
		}
	}
	newImage := &imagePkg.Image{
		FileLink: imageSizes[len(imageSizes)-1].Link,
		Width:    uint(imageObject.Bounds().Dx()),
		Height:   uint(imageObject.Bounds().Dy()),
		Hash: imagePkg.Hash{
			AHash: aHash.ToString(),
			DHash: dHash.ToString(),
			PHash: pHash.ToString(),
		},
		Sizes: sizes,
	}
	err = iService.Create(ctx, newImage)
	if err != nil {
		return nil, httputil.HandleResult{
			Error: &httputil.HandleError{
				Type:    httputil.ErrorInternal,
				Message: "Error creating image",
				Err:     err,
			},
		}
	}

	return newImage, httputil.HandleResult{}
}
