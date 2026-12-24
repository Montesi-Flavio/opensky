package execution

import (
	"context"
	"encoding/json"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

const (
	motionCaptures = 3
	motionInterval = 120 * time.Millisecond
)

// sceneHolds reports whether call may run although the screen may have changed
// since the model saw before. Anywhere but in the same window at the same place
// it may not. In it, a change counts unless the call does not depend on what
// changed, or it is something that keeps moving, such as a video.
func (e *Executor) sceneHolds(ctx context.Context, call model.ToolCall, before, current desktop.ObservationSnapshot) bool {
	if SceneFresh(before, current) {
		return true
	}
	if !sameWindow(before, current) {
		return false
	}
	if windowlessTools[call.Name] {
		return true
	}
	var in struct {
		Target *tools.Target `json:"target"`
	}
	if json.Unmarshal(call.Input, &in) != nil {
		return false
	}
	switch call.Name {
	case "scroll":
		if in.Target != nil && in.Target.Point != nil {
			return true
		}
	case "type", "press":
		if in.Target == nil {
			if tools.FocusHolds(ctx, e.env, current.Window, e.sceneElements) {
				return true
			}
		} else if el, ok := tools.SeenElement(e.seenElements, strings.TrimSpace(in.Target.ElementID)); ok && call.Name == "type" && tools.TextFieldHolds(before, current, el) {
			return true
		}
	}
	return e.onlyMotion(ctx, before, current)
}

// onlyMotion watches the screen for a moment and compares it with before
// leaving out the areas that move.
func (e *Executor) onlyMotion(ctx context.Context, before, current desktop.ObservationSnapshot) bool {
	thumbs := []desktop.Thumbnail{current.Thumbnail}
	for i := 1; i < motionCaptures; i++ {
		select {
		case <-ctx.Done():
			return false
		case <-time.After(motionInterval):
		}
		capture, err := e.deps.Bridge.Capture(ctx, desktop.CaptureRequest{})
		if err != nil || capture.Image == nil || capture.Window.ID != current.Window.ID || capture.Window.Rect != current.Window.Rect {
			return false
		}
		thumbs = append(thumbs, desktop.ThumbnailFromImage(capture.Image))
	}
	return sameButForMotion(before.Thumbnail, thumbs)
}

// maxMovingShare is how much of the window may move: with more there is too
// little left to tell that it is still the same page.
const maxMovingShare = 0.6

// sameButForMotion compares before with the first of the thumbs, taken in a row,
// ignoring the box around each group of cells that change between them.
func sameButForMotion(before desktop.Thumbnail, thumbs []desktop.Thumbnail) bool {
	now := thumbs[0]
	w, h := now.Width, now.Height
	if w <= 0 || h <= 0 || before.Width != w || before.Height != h || len(before.Gray) != w*h {
		return false
	}
	moving := make([]bool, w*h)
	for _, thumb := range thumbs[1:] {
		if thumb.Width != w || thumb.Height != h || len(thumb.Gray) != w*h {
			return false
		}
		for i := range moving {
			delta := int(thumb.Gray[i]) - int(now.Gray[i])
			moving[i] = moving[i] || max(delta, -delta) > 2 // less than what counts as a change
		}
	}
	masked := append([]byte(nil), now.Gray...)
	covered := make([]bool, w*h)
	share := 0
	for start := range moving {
		if !moving[start] {
			continue
		}
		// Cells up to two apart belong together.
		x0, y0, x1, y1 := w, h, 0, 0
		moving[start] = false
		for queue := []int{start}; len(queue) > 0; queue = queue[1:] {
			x, y := queue[0]%w, queue[0]/w
			x0, y0, x1, y1 = min(x0, x), min(y0, y), max(x1, x), max(y1, y)
			for ny := max(0, y-2); ny <= min(h-1, y+2); ny++ {
				for nx := max(0, x-2); nx <= min(w-1, x+2); nx++ {
					if i := ny*w + nx; moving[i] {
						moving[i] = false
						queue = append(queue, i)
					}
				}
			}
		}
		for y := max(0, y0-1); y <= min(h-1, y1+1); y++ {
			for x := max(0, x0-1); x <= min(w-1, x1+1); x++ {
				if i := y*w + x; !covered[i] {
					covered[i] = true
					masked[i] = before.Gray[i]
					share++
				}
			}
		}
	}
	if share == 0 || float64(share) > maxMovingShare*float64(w*h) {
		return false
	}
	opts := desktop.DefaultDiffOptions()
	opts.ChangeThreshold = sceneDriftThreshold
	return !desktop.CompareThumbnails(before, desktop.Thumbnail{Width: w, Height: h, Gray: masked}, opts).Changed
}

func sameWindow(before, current desktop.ObservationSnapshot) bool {
	return before.Window.ID == current.Window.ID &&
		before.Window.Rect == current.Window.Rect &&
		before.Window.DPIScale == current.Window.DPIScale
}
