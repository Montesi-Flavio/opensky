// Package grounding resolves natural-language viewport targets against a
// fresh screenshot using a configured vision model. Grounding is optional and
// fails closed when no model is configured or the answer is not trustworthy.
package grounding

import (
	"context"
	"errors"
	"image"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

var (
	ErrNotFound        = errors.New("target_not_found")
	ErrLowConfidence   = errors.New("target_low_confidence")
	ErrInvalidResponse = errors.New("invalid_grounding_response")
)

// Request is one visual ground request against the active window.
type Request struct {
	Query   string
	Image   image.Image
	Window  desktop.WindowInfo
	ROI     *desktop.Rect
	FrameID string
}

// Result is a validated grounding answer. Point coordinates are normalized
// 0..1000 relative to the full active window; Bounds are desktop pixels.
type Result struct {
	NormX      int
	NormY      int
	Bounds     *desktop.Rect
	Confidence float64
	Label      string
}

// Grounder resolves a natural-language target query to window coordinates.
type Grounder interface {
	Locate(ctx context.Context, req Request) (Result, error)
}

// ClampNorm maps a desktop pixel to the harness's 0..1000 normalized frame
// coordinate space.
func ClampNorm(pixel, windowOrigin, windowSpan int) int {
	if windowSpan <= 0 {
		return 0
	}
	value := (pixel - windowOrigin) * 1000 / windowSpan
	if value < 0 {
		return 0
	}
	if value > 1000 {
		return 1000
	}
	return value
}
