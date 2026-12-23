package tools

import (
	"context"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// A page with a video or an ad never looks the same twice. These checks tell
// whether input still goes where the model meant when the screen as a whole has
// changed.

// SeenElement returns the element with id in the table the model was given.
func SeenElement(seen []desktop.Element, id string) (desktop.Element, bool) {
	for _, el := range seen {
		if el.ID == id {
			return el, true
		}
	}
	return desktop.Element{}, false
}

// TextFieldHolds reports whether el is a text field that still looks as in
// before. The type tool finds it again by role, name and place on its own.
func TextFieldHolds(before, current desktop.ObservationSnapshot, el desktop.Element) bool {
	if !isTextRole(el.Role) {
		return false
	}
	diff := desktop.CompareImageRegions(before.Image, current.Image, before.Window, current.Window, &el.Rect, desktop.RegionDiffOptions{
		PixelThreshold: 40, // not a highlight under the mouse
		MinRatio:       0.2,
		MinPixels:      4,
	})
	return diff.Comparable && !diff.Changed
}

// FocusHolds reports whether the keyboard focus is where it was in the table
// seen, so that keys go where the model expects.
func FocusHolds(ctx context.Context, env ToolEnv, window desktop.WindowInfo, seen []desktop.Element) bool {
	var focused []desktop.Element
	for _, el := range seen {
		if el.Focused {
			focused = append(focused, el)
		}
	}
	if len(focused) == 0 {
		return false
	}
	fresh, ok := inspectElements(ctx, env, window)
	if !ok {
		return false
	}
	still := fresh[:0]
	for _, el := range fresh {
		if el.Focused {
			still = append(still, el)
		}
	}
	if len(still) != len(focused) {
		return false
	}
	for _, el := range focused {
		if _, ok := findElementMatch(still, el); !ok {
			return false
		}
	}
	return true
}
