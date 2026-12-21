//go:build windows

package local

import (
	"context"
	"errors"

	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
)

func newPlatform() grounding.Grounder {
	return &windowsGrounder{ocr: NewOCR(), uia: NewUIA()}
}

// windowsGrounder trusts OCR for positions and UI Automation for identity.
// OCR measures where text is drawn. UI Automation names controls reliably,
// but its rectangles can be off when a page is zoomed: Chromium reports
// unzoomed rectangles, and DG Presenze's were 10% too large. So:
//   - one OCR match: use it;
//   - several OCR matches: use the one nearest the UI Automation control;
//   - no OCR match (icons, unreadable text): use UI Automation alone.
type windowsGrounder struct {
	ocr *OCRGrounder
	uia *UIAGrounder
}

func (*windowsGrounder) Name() string { return "windows-ocr → ui-automation" }

func (g *windowsGrounder) Locate(ctx context.Context, req grounding.Request) (grounding.Result, error) {
	places, ocrErr := g.ocr.places(ctx, req)
	if ocrErr == nil && len(places) == 1 {
		return resultFor(ocrSource, places[0], req.Window.Rect), nil
	}
	if err := ctx.Err(); err != nil {
		return grounding.Result{}, err
	}
	uiaResult, uiaErr := g.uia.Locate(ctx, req)
	if ocrErr == nil && len(places) > 1 {
		if uiaErr != nil || uiaResult.Bounds == nil {
			return grounding.Result{}, ambiguous(ocrSource, req.Query, len(places))
		}
		cx, cy := center(*uiaResult.Bounds)
		chosen := nearestPlace(places, cx, cy)
		result := resultFor(ocrSource+", disambiguated by accessibility", chosen, req.Window.Rect)
		return result, nil
	}
	if uiaErr == nil {
		return uiaResult, nil
	}
	// Report the more useful failure: ambiguity, then "not found", then the
	// accessibility error.
	if errors.Is(uiaErr, grounding.ErrLowConfidence) || ocrErr == nil {
		return grounding.Result{}, uiaErr
	}
	if errors.Is(ocrErr, grounding.ErrNotFound) && !errors.Is(uiaErr, grounding.ErrNotFound) {
		return grounding.Result{}, ocrErr
	}
	return grounding.Result{}, uiaErr
}
