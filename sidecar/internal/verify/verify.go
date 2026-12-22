// Package verify evaluates whether an executed desktop action produced the
// expected visible result. Verification is evidence for the model and the
// journal; it never executes actions itself.
package verify

import (
	"context"
	"fmt"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

type VerdictKind string

const (
	VerdictConfirmed    VerdictKind = "confirmed"
	VerdictContradicted VerdictKind = "contradicted"
	VerdictUncertain    VerdictKind = "uncertain"
)

// DefaultChangeThreshold is the fraction of thumbnail cells that must change
// before the OS verifier reports a visible change. It filters capture noise
// while keeping small UI updates detectable.
const DefaultChangeThreshold = 0.002

type Verdict struct {
	Kind       VerdictKind `json:"kind"`
	Source     string      `json:"source"`
	Reason     string      `json:"reason"`
	Confidence float64     `json:"confidence,omitempty"`
	ElapsedMs  int64       `json:"elapsedMs"`
}

type Check struct {
	ToolName       string
	Before         desktop.ObservationSnapshot
	After          desktop.ObservationSnapshot
	ExpectedEffect string
	StopCondition  string
	TargetROI      *desktop.Rect
}

type Verifier interface {
	Assess(ctx context.Context, check Check) Verdict
}

// OS is the deterministic local verifier used by default. It compares window
// identity/geometry and a fixed-size thumbnail; no model or network is used.
type OS struct {
	ChangeThreshold float64
}

func NewOS() *OS {
	return &OS{ChangeThreshold: DefaultChangeThreshold}
}

func (o *OS) Assess(ctx context.Context, check Check) Verdict {
	started := time.Now()
	finish := func(kind VerdictKind, reason string, confidence float64) Verdict {
		return Verdict{
			Kind:       kind,
			Source:     "os",
			Reason:     reason,
			Confidence: confidence,
			ElapsedMs:  time.Since(started).Milliseconds(),
		}
	}
	if ctx != nil && ctx.Err() != nil {
		return finish(VerdictUncertain, "verification cancelled: "+ctx.Err().Error(), 0)
	}
	effect := check.ExpectedEffect
	if effect == "" {
		effect = "the action changed the screen"
	}

	// A focus/window change is direct evidence that an action (for example
	// open_app/open_url or a button that launches a window) had an effect.
	before, after := check.Before, check.After
	if before.Window.ID != "" && after.Window.ID != "" {
		if before.Window.ID != after.Window.ID ||
			before.Window.ProcessName != after.Window.ProcessName ||
			before.Window.Rect != after.Window.Rect ||
			before.Window.DPIScale != after.Window.DPIScale {
			return finish(VerdictConfirmed, effect+" — active window or geometry changed", 0.95)
		}
	}

	if changed, ratio, ok := rawRegionDiff(before, after, check.TargetROI); ok {
		if changed {
			confidence := 0.65 + ratio
			if confidence > 1 {
				confidence = 1
			}
			if check.TargetROI != nil {
				return finish(VerdictConfirmed, fmt.Sprintf("%s — visible change inside target region %.2f%%", effect, ratio*100), confidence)
			}
			return finish(VerdictConfirmed, fmt.Sprintf("%s — visible screen change %.2f%%", effect, ratio*100), confidence)
		}
		if check.TargetROI != nil {
			return finish(VerdictContradicted, fmt.Sprintf("%s — no visible change inside target region", effect), 0.8)
		}
		return finish(VerdictContradicted, fmt.Sprintf("%s — no visible screen change detected", effect), 0.8)
	}

	if len(before.Thumbnail.Gray) == 0 || len(after.Thumbnail.Gray) == 0 ||
		before.Thumbnail.Width <= 0 || before.Thumbnail.Height <= 0 {
		return finish(VerdictUncertain, effect+" — screen snapshot was unavailable", 0)
	}
	opts := desktop.DefaultDiffOptions()
	if o != nil && o.ChangeThreshold > 0 {
		opts.ChangeThreshold = o.ChangeThreshold
	} else {
		opts.ChangeThreshold = DefaultChangeThreshold
	}
	if check.TargetROI != nil {
		if changed, ratio, ok := roiDiff(before, after, *check.TargetROI, opts); ok {
			if changed {
				confidence := 0.65 + ratio
				if confidence > 1 {
					confidence = 1
				}
				return finish(VerdictConfirmed, fmt.Sprintf("%s — visible change inside target region %.2f%%", effect, ratio*100), confidence)
			}
			return finish(VerdictContradicted, fmt.Sprintf("%s — no visible change inside target region", effect), 0.8)
		}
	}
	diff := desktop.CompareThumbnails(before.Thumbnail, after.Thumbnail, opts)
	if diff.Changed {
		confidence := 0.6 + diff.Ratio
		if confidence > 1 {
			confidence = 1
		}
		return finish(VerdictConfirmed, fmt.Sprintf("%s — visible screen change %.2f%%", effect, diff.Ratio*100), confidence)
	}
	return finish(VerdictContradicted, fmt.Sprintf("%s — no visible screen change detected", effect), 0.8)
}

// roiDiff compares only the thumbnail cells covered by a desktop-pixel ROI.
// ok is false when the ROI cannot be mapped to valid thumbnail cells.
func roiDiff(before, after desktop.ObservationSnapshot, roi desktop.Rect, opts desktop.DiffOptions) (bool, float64, bool) {
	if roi.Width <= 0 || roi.Height <= 0 {
		return false, 0, false
	}
	tw, th := before.Thumbnail.Width, before.Thumbnail.Height
	if tw <= 0 || th <= 0 || after.Thumbnail.Width != tw || after.Thumbnail.Height != th ||
		len(before.Thumbnail.Gray) != tw*th || len(after.Thumbnail.Gray) != tw*th {
		return false, 0, false
	}
	window := before.Window.Rect
	if window.Width <= 0 || window.Height <= 0 {
		return false, 0, false
	}
	if roi.X < window.X || roi.Y < window.Y ||
		roi.X+roi.Width > window.X+window.Width ||
		roi.Y+roi.Height > window.Y+window.Height {
		return false, 0, false
	}
	x0 := (roi.X - window.X) * tw / window.Width
	y0 := (roi.Y - window.Y) * th / window.Height
	x1 := ((roi.X - window.X) + roi.Width) * tw / window.Width
	y1 := ((roi.Y - window.Y) + roi.Height) * th / window.Height
	if x1 <= x0 {
		x1 = x0 + 1
	}
	if y1 <= y0 {
		y1 = y0 + 1
	}
	if x0 < 0 {
		x0 = 0
	}
	if y0 < 0 {
		y0 = 0
	}
	if x1 > tw {
		x1 = tw
	}
	if y1 > th {
		y1 = th
	}
	if x1 <= x0 || y1 <= y0 {
		return false, 0, false
	}
	total := 0
	changed := 0
	for y := y0; y < y1; y++ {
		for x := x0; x < x1; x++ {
			i := y*tw + x
			diff := int(before.Thumbnail.Gray[i]) - int(after.Thumbnail.Gray[i])
			if diff < 0 {
				diff = -diff
			}
			total++
			if diff > opts.PixelThreshold {
				changed++
			}
		}
	}
	if total == 0 {
		return false, 0, false
	}
	ratio := float64(changed) / float64(total)
	return ratio >= opts.ChangeThreshold, ratio, true
}

func rawRegionDiff(before, after desktop.ObservationSnapshot, roi *desktop.Rect) (bool, float64, bool) {
	if before.Image == nil || after.Image == nil {
		return false, 0, false
	}
	diff := desktop.CompareImageRegions(before.Image, after.Image, before.Window, after.Window, roi, desktop.RegionDiffOptions{
		PixelThreshold: 8,
		MinRatio:       0.001,
		MinPixels:      2,
	})
	if !diff.Comparable {
		return false, 0, false
	}
	return diff.Changed, diff.Ratio, true
}
