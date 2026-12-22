package desktop

import (
	"image"
	"image/color"
	"testing"
)

func solidImage(w, h int, c color.RGBA) *image.RGBA {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

func TestCompareImageRegionsTargetROI(t *testing.T) {
	win := WindowInfo{Rect: Rect{X: 10, Y: 20, Width: 40, Height: 40}}
	before := solidImage(40, 40, color.RGBA{R: 10, G: 10, B: 10, A: 255})
	after := solidImage(40, 40, color.RGBA{R: 10, G: 10, B: 10, A: 255})
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			after.SetRGBA(x, y, color.RGBA{R: 240, G: 240, B: 240, A: 255})
		}
	}
	roi := Rect{X: 10, Y: 20, Width: 20, Height: 20}
	diff := CompareImageRegions(before, after, win, win, &roi, DefaultRegionDiffOptions())
	if !diff.Comparable || !diff.Changed {
		t.Fatalf("expected changed ROI, got %+v", diff)
	}
	outside := Rect{X: 30, Y: 40, Width: 20, Height: 20}
	diff = CompareImageRegions(before, after, win, win, &outside, DefaultRegionDiffOptions())
	if !diff.Comparable || diff.Changed {
		t.Fatalf("expected unchanged outside ROI, got %+v", diff)
	}
}
