package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/jpeg"

	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

const (
	DefaultMaxDimension = 1280
	DefaultQuality      = 70
)

type FrameOptions struct {
	MaxDimension int
	Quality      int
}

type EncodedFrame struct {
	JPEG   []byte
	Width  int
	Height int
	Hash   string
}

// EncodeFrame scales an image to fit MaxDimension and encodes it as JPEG
// without writing anything to disk. The hash is the SHA-256 of the JPEG bytes.
func EncodeFrame(img image.Image, opts FrameOptions) (EncodedFrame, error) {
	if img == nil {
		return EncodedFrame{}, errors.New("live media: image is nil")
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return EncodedFrame{}, errors.New("live media: image is empty")
	}
	maxDimension := opts.MaxDimension
	if maxDimension <= 0 {
		maxDimension = DefaultMaxDimension
	}
	quality := opts.Quality
	if quality <= 0 {
		quality = DefaultQuality
	}
	if quality > 100 {
		quality = 100
	}
	scaled := store.ScaleToFit(img, maxDimension)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, scaled, &jpeg.Options{Quality: quality}); err != nil {
		return EncodedFrame{}, err
	}
	data := encoded.Bytes()
	sum := sha256.Sum256(data)
	return EncodedFrame{
		JPEG:   data,
		Width:  scaled.Bounds().Dx(),
		Height: scaled.Bounds().Dy(),
		Hash:   hex.EncodeToString(sum[:]),
	}, nil
}

// FitJPEGToBase64Limit returns the original JPEG when its standard base64
// encoding fits within maxBase64 bytes. Otherwise it decodes the JPEG and
// re-encodes progressively lower-quality and smaller frames until the encoded
// payload fits. Providers with per-image payload limits use this to keep
// detailed screenshots (for example maps) flowing instead of dropping frames.
func FitJPEGToBase64Limit(data []byte, maxBase64 int) ([]byte, error) {
	if len(data) == 0 {
		return nil, errors.New("live media: image frame is empty")
	}
	if maxBase64 <= 0 || base64.StdEncoding.EncodedLen(len(data)) <= maxBase64 {
		return data, nil
	}
	img, err := jpeg.Decode(bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("live media: decode oversized jpeg: %w", err)
	}
	bounds := img.Bounds()
	maxDimension := bounds.Dx()
	if bounds.Dy() > maxDimension {
		maxDimension = bounds.Dy()
	}
	if maxDimension <= 0 {
		return nil, errors.New("live media: decoded image is empty")
	}
	for _, quality := range []int{60, 50, 40} {
		var encoded bytes.Buffer
		if err := jpeg.Encode(&encoded, img, &jpeg.Options{Quality: quality}); err != nil {
			return nil, fmt.Errorf("live media: re-encode jpeg: %w", err)
		}
		if base64.StdEncoding.EncodedLen(encoded.Len()) <= maxBase64 {
			return encoded.Bytes(), nil
		}
	}
	for _, percent := range []int{82, 67, 55, 45, 37, 30, 25} {
		dimension := maxDimension * percent / 100
		if dimension < 1 {
			dimension = 1
		}
		scaled := store.ScaleToFit(img, dimension)
		var encoded bytes.Buffer
		if err := jpeg.Encode(&encoded, scaled, &jpeg.Options{Quality: 50}); err != nil {
			return nil, fmt.Errorf("live media: re-encode jpeg: %w", err)
		}
		if base64.StdEncoding.EncodedLen(encoded.Len()) <= maxBase64 {
			return encoded.Bytes(), nil
		}
	}
	return nil, fmt.Errorf("live media: jpeg cannot fit within %d base64 bytes", maxBase64)
}
