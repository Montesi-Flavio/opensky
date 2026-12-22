//go:build windows

package windows

import (
	"math"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func TestPageScale(t *testing.T) {
	pane := desktop.Rect{X: 351, Y: 120, Width: 1904, Height: 1087}
	for name, tc := range map[string]struct {
		document desktop.Rect
		want     float64 // 0: as it is
	}{
		"DG Presenze at 90%": {desktop.Rect{X: 351, Y: 120, Width: 2116, Height: 1208}, 0.9},
		"at 150%":            {desktop.Rect{X: 351, Y: 120, Width: 1269, Height: 725}, 1.5},
		"no zoom":            {pane, 0},
		"wide page":          {desktop.Rect{X: 351, Y: 120, Width: 2116, Height: 1087}, 0},
		"long page":          {desktop.Rect{X: 351, Y: 120, Width: 1904, Height: 5000}, 0},
		"elsewhere":          {desktop.Rect{X: 0, Y: 120, Width: 2116, Height: 1208}, 0},
		"empty":              {desktop.Rect{X: 351, Y: 120}, 0},
	} {
		scale, ok := pageScale(pane, tc.document)
		if ok != (tc.want != 0) || math.Abs(scale-tc.want) > 0.002 {
			t.Errorf("%s: %v %v, want %v", name, scale, ok, tc.want)
		}
	}
}

func TestWebPagePlace(t *testing.T) {
	page := &webPage{index: 3, view: desktop.Rect{X: 100, Y: 100, Width: 1000, Height: 800}, scale: 0.5}
	button := desktop.Rect{X: 300, Y: 500, Width: 40, Height: 20}
	if got := page.place(5, "button", button); got != (desktop.Rect{X: 200, Y: 300, Width: 20, Height: 10}) {
		t.Errorf("page element at %+v", got)
	}
	for name, got := range map[string]desktop.Rect{
		"title bar": page.place(1, "button", button),
		"pane":      page.place(9, "pane", button),
		"no page":   (*webPage)(nil).place(5, "button", button),
	} {
		if got != button {
			t.Errorf("%s moved to %+v", name, got)
		}
	}
}
