package media

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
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
