package desktop

import (
	"image"
	"math"
)

// RegionDiffOptions controls precise raw-pixel comparison over a window region.
type RegionDiffOptions struct {
	PixelThreshold int
	MinRatio       float64
	MinPixels      int
}

// DefaultRegionDiffOptions is tuned for screenshot-to-screenshot comparisons:
// ignore tiny codec/rendering noise, but count a real control change.
func DefaultRegionDiffOptions() RegionDiffOptions {
	return RegionDiffOptions{
		PixelThreshold: 8,
		MinRatio:       0.001,
		MinPixels:      2,
	}
}

// RegionDiff is the result of comparing two raw captures over a region.
type RegionDiff struct {
	Comparable bool
	Changed    bool
	Ratio      float64
	ChangedPx  int
	TotalPx    int
}

// CompareImageRegions compares before and after over roi (desktop pixels). When
// roi is nil the whole window is compared. It returns Comparable=false when
// the captures are missing or cannot be mapped to the window geometry.
func CompareImageRegions(before, after image.Image, beforeWindow, afterWindow WindowInfo, roi *Rect, opts RegionDiffOptions) RegionDiff {
	if before == nil || after == nil {
		return RegionDiff{}
	}
	if beforeWindow.Rect.Width <= 0 || beforeWindow.Rect.Height <= 0 ||
		afterWindow.Rect.Width <= 0 || afterWindow.Rect.Height <= 0 {
		return RegionDiff{}
	}
	if beforeWindow.Rect != afterWindow.Rect {
		return RegionDiff{}
	}
	win := beforeWindow.Rect
	region := win
	if roi != nil {
		region = clampRect(*roi, win)
	}
	if region.Width <= 0 || region.Height <= 0 {
		return RegionDiff{}
	}

	b := before.Bounds()
	a := after.Bounds()
	if b.Dx() <= 0 || b.Dy() <= 0 || a.Dx() <= 0 || a.Dy() <= 0 {
		return RegionDiff{}
	}
	if b.Dx() != a.Dx() || b.Dy() != a.Dy() {
		return RegionDiff{Comparable: false}
	}

	x0 := (region.X - win.X) * b.Dx() / win.Width
	x1 := ceilDiv((region.X+region.Width-win.X)*b.Dx(), win.Width)
	y0 := (region.Y - win.Y) * b.Dy() / win.Height
	y1 := ceilDiv((region.Y+region.Height-win.Y)*b.Dy(), win.Height)
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > b.Dx() {
		x1 = b.Dx()
	}
	if y1 > b.Dy() {
		y1 = b.Dy()
	}
	if x1 <= x0 || y1 <= y0 {
		return RegionDiff{}
	}

	if opts.PixelThreshold <= 0 {
		opts.PixelThreshold = 8
	}
	if opts.MinRatio <= 0 {
		opts.MinRatio = 0.001
	}
	if opts.MinPixels <= 0 {
		opts.MinPixels = 2
	}

	diff := RegionDiff{Comparable: true}
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			diff.TotalPx++
			if pixelDelta(before.At(b.Min.X+x, b.Min.Y+y), after.At(a.Min.X+x, a.Min.Y+y)) > opts.PixelThreshold {
				diff.ChangedPx++
			}
		}
	}
	if diff.TotalPx == 0 {
		return RegionDiff{}
	}
	diff.Ratio = float64(diff.ChangedPx) / float64(diff.TotalPx)
	diff.Changed = diff.ChangedPx >= opts.MinPixels && diff.Ratio >= opts.MinRatio
	return diff
}

func ceilDiv(n, d int) int {
	if n <= 0 || d <= 0 {
		return 0
	}
	return (n + d - 1) / d
}

func clampRect(r, bounds Rect) Rect {
	x0 := r.X
	y0 := r.Y
	x1 := r.X + r.Width
	y1 := r.Y + r.Height
	if x0 < bounds.X {
		x0 = bounds.X
	}
	if y0 < bounds.Y {
		y0 = bounds.Y
	}
	if x1 > bounds.X+bounds.Width {
		x1 = bounds.X + bounds.Width
	}
	if y1 > bounds.Y+bounds.Height {
		y1 = bounds.Y + bounds.Height
	}
	if x1 <= x0 || y1 <= y0 {
		return Rect{}
	}
	return Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

func pixelDelta(a, b interface {
	RGBA() (uint32, uint32, uint32, uint32)
}) int {
	ar, ag, ab, _ := a.RGBA()
	br, bg, bb, _ := b.RGBA()
	dr := absInt(int(ar>>8) - int(br>>8))
	dg := absInt(int(ag>>8) - int(bg>>8))
	db := absInt(int(ab>>8) - int(bb>>8))
	return int(math.Max(float64(dr), math.Max(float64(dg), float64(db))))
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
