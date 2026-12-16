package store

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	DefaultFrameMaxDimension = 1280
	DefaultFrameJPEGQuality  = 80
)

type FrameMeta struct {
	WindowID string
	Scale    float64
}

type FrameStore interface {
	Save(meta FrameMeta, img image.Image) (desktop.Frame, error)
	Resolve(frameID string) (desktop.Frame, error)
}

type FileFrameStoreOptions struct {
	Dir          string
	MaxDimension int
	JPEGQuality  int
}

type FileFrameStore struct {
	mu           sync.Mutex
	dir          string
	maxDimension int
	jpegQuality  int
	seq          int
	frames       map[string]desktop.Frame
}

func NewFileFrameStore(opts FileFrameStoreOptions) (*FileFrameStore, error) {
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		return nil, errors.New("frame store directory is empty")
	}
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolve frame store directory: %w", err)
	}
	if err := os.MkdirAll(absDir, 0o755); err != nil {
		return nil, fmt.Errorf("create frame store directory: %w", err)
	}
	maxDimension := opts.MaxDimension
	if maxDimension <= 0 {
		maxDimension = DefaultFrameMaxDimension
	}
	quality := opts.JPEGQuality
	if quality <= 0 {
		quality = DefaultFrameJPEGQuality
	}
	if quality > 100 {
		quality = 100
	}
	return &FileFrameStore{
		dir:          absDir,
		maxDimension: maxDimension,
		jpegQuality:  quality,
		frames:       make(map[string]desktop.Frame),
	}, nil
}

// Save scales the image to fit maxDimension, encodes it as JPEG, writes it to
// the frame directory, and returns the resulting frame metadata. The hash is
// the SHA-256 of the encoded JPEG bytes.
func (s *FileFrameStore) Save(meta FrameMeta, img image.Image) (desktop.Frame, error) {
	if img == nil {
		return desktop.Frame{}, errors.New("frame image is nil")
	}
	bounds := img.Bounds()
	if bounds.Dx() <= 0 || bounds.Dy() <= 0 {
		return desktop.Frame{}, errors.New("frame image is empty")
	}

	scaled := scaleToFit(img, s.maxDimension)
	var encoded bytes.Buffer
	if err := jpeg.Encode(&encoded, scaled, &jpeg.Options{Quality: s.jpegQuality}); err != nil {
		return desktop.Frame{}, fmt.Errorf("encode frame JPEG: %w", err)
	}
	data := encoded.Bytes()
	sum := sha256.Sum256(data)

	s.mu.Lock()
	defer s.mu.Unlock()

	s.seq++
	id := fmt.Sprintf("f_%d", s.seq)
	path := filepath.Join(s.dir, id+".jpg")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return desktop.Frame{}, fmt.Errorf("write frame %s: %w", id, err)
	}
	frame := desktop.Frame{
		ID:       id,
		WindowID: meta.WindowID,
		Path:     path,
		MimeType: "image/jpeg",
		Width:    scaled.Bounds().Dx(),
		Height:   scaled.Bounds().Dy(),
		Scale:    meta.Scale,
		Hash:     hex.EncodeToString(sum[:]),
	}
	s.frames[id] = frame
	return frame, nil
}

func (s *FileFrameStore) Resolve(frameID string) (desktop.Frame, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	frame, ok := s.frames[frameID]
	if !ok {
		return desktop.Frame{}, fmt.Errorf("frame %q not found", frameID)
	}
	return frame, nil
}

// ScaleToFit scales src to fit within maxDimension preserving aspect ratio.
func ScaleToFit(src image.Image, maxDimension int) image.Image {
	return scaleToFit(src, maxDimension)
}

func scaleToFit(src image.Image, maxDimension int) image.Image {
	bounds := src.Bounds()
	width, height := bounds.Dx(), bounds.Dy()
	if maxDimension <= 0 || (width <= maxDimension && height <= maxDimension) {
		return src
	}

	scale := math.Min(float64(maxDimension)/float64(width), float64(maxDimension)/float64(height))
	newWidth := int(math.Round(float64(width) * scale))
	newHeight := int(math.Round(float64(height) * scale))
	if newWidth < 1 {
		newWidth = 1
	}
	if newHeight < 1 {
		newHeight = 1
	}

	rgba := toZeroBasedRGBA(src)
	dst := image.NewRGBA(image.Rect(0, 0, newWidth, newHeight))

	for y := 0; y < newHeight; y++ {
		sy := (float64(y)+0.5)*float64(height)/float64(newHeight) - 0.5
		y0 := int(math.Floor(sy))
		fy := sy - float64(y0)
		y1 := y0 + 1
		y0 = clampIndex(y0, height)
		y1 = clampIndex(y1, height)

		for x := 0; x < newWidth; x++ {
			sx := (float64(x)+0.5)*float64(width)/float64(newWidth) - 0.5
			x0 := int(math.Floor(sx))
			fx := sx - float64(x0)
			x1 := x0 + 1
			x0 = clampIndex(x0, width)
			x1 = clampIndex(x1, width)

			c00 := rgba.RGBAAt(x0, y0)
			c10 := rgba.RGBAAt(x1, y0)
			c01 := rgba.RGBAAt(x0, y1)
			c11 := rgba.RGBAAt(x1, y1)

			w00 := (1 - fx) * (1 - fy)
			w10 := fx * (1 - fy)
			w01 := (1 - fx) * fy
			w11 := fx * fy

			dst.SetRGBA(x, y, color.RGBA{
				R: uint8(math.Round(float64(c00.R)*w00 + float64(c10.R)*w10 + float64(c01.R)*w01 + float64(c11.R)*w11)),
				G: uint8(math.Round(float64(c00.G)*w00 + float64(c10.G)*w10 + float64(c01.G)*w01 + float64(c11.G)*w11)),
				B: uint8(math.Round(float64(c00.B)*w00 + float64(c10.B)*w10 + float64(c01.B)*w01 + float64(c11.B)*w11)),
				A: uint8(math.Round(float64(c00.A)*w00 + float64(c10.A)*w10 + float64(c01.A)*w01 + float64(c11.A)*w11)),
			})
		}
	}
	return dst
}

func toZeroBasedRGBA(src image.Image) *image.RGBA {
	if rgba, ok := src.(*image.RGBA); ok && rgba.Rect.Min.X == 0 && rgba.Rect.Min.Y == 0 {
		return rgba
	}
	bounds := src.Bounds()
	dst := image.NewRGBA(image.Rect(0, 0, bounds.Dx(), bounds.Dy()))
	draw.Draw(dst, dst.Bounds(), src, bounds.Min, draw.Src)
	return dst
}

func clampIndex(v, n int) int {
	if v < 0 {
		return 0
	}
	if v >= n {
		return n - 1
	}
	return v
}
