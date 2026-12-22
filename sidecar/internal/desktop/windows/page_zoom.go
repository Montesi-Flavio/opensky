//go:build windows

package windows

import (
	"math"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// A web page shown zoomed inside an application (WebView2) can report its
// elements where they would be without the zoom, so that a click on one lands
// beside it. The page then also reports itself larger or smaller than the pane
// that shows it, by the same factor both ways.

// webPage is a web page of a window's element list.
type webPage struct {
	index int // of the document; its elements follow
	view  desktop.Rect
	scale float64
}

// place returns where an element of the list really is.
func (p *webPage) place(index int, role string, rect desktop.Rect) desktop.Rect {
	if p == nil || index < p.index || role == "pane" {
		return rect
	}
	at := func(origin, v int) int { return origin + int(math.Round(float64(v-origin)*p.scale)) }
	x, y := at(p.view.X, rect.X), at(p.view.Y, rect.Y)
	return desktop.Rect{X: x, Y: y, Width: at(p.view.X, rect.X+rect.Width) - x, Height: at(p.view.Y, rect.Y+rect.Height) - y}
}

// pageScale compares a document with the pane around it; false unless the
// document is the whole pane at another scale.
func pageScale(pane, document desktop.Rect) (float64, bool) {
	if pane.X != document.X || pane.Y != document.Y || min(pane.Width, pane.Height) < 50 || min(document.Width, document.Height) < 50 {
		return 0, false
	}
	across := float64(pane.Width) / float64(document.Width)
	down := float64(pane.Height) / float64(document.Height)
	// Rounding to whole pixels moves either by a little.
	rounding := 2/float64(min(document.Width, document.Height)) + 0.001
	if math.Abs(across-down) > rounding*across || math.Abs(across-1) < 0.02 || across < 0.2 || across > 5 {
		return 0, false
	}
	return across, true
}

// findZoomedPage returns the first web page of array if it reports its elements
// unzoomed, else nil.
func findZoomedPage(array unsafe.Pointer, length int) *webPage {
	var pane desktop.Rect
	for i := 0; i < length; i++ {
		var elem unsafe.Pointer
		if comFailed(comCall(array, vtArrayGetElement, uintptr(i), uintptr(unsafe.Pointer(&elem)))) || elem == nil {
			continue
		}
		var controlType int32
		comCall(elem, vtCachedControlType, uintptr(unsafe.Pointer(&controlType)))
		rect, ok := cachedUIARect(elem)
		comCall(elem, vtRelease)
		switch uiaControlTypes[controlType] {
		case "pane":
			if ok && rect.Width > 0 && rect.Height > 0 {
				pane = rect
			}
		case "document":
			if scale, zoomed := pageScale(pane, rect); ok && zoomed {
				return &webPage{index: i, view: pane, scale: scale}
			}
			return nil
		}
	}
	return nil
}
