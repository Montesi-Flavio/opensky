package tools

import (
	"context"
	"math"
	"sort"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	maxObservedElements = 150
	elementMatchTolPx   = 8
)

func inspectElements(ctx context.Context, env ToolEnv, window desktop.WindowInfo) ([]desktop.Element, bool) {
	inspector, ok := env.Desktop.(desktop.ElementInspector)
	if !ok {
		return nil, false
	}
	if ctx == nil {
		ctx = context.Background()
	}
	raw, err := inspector.ListElements(ctx, window, maxObservedElements)
	if err != nil {
		return nil, false
	}
	return normalizeElements(raw, window, maxObservedElements), true
}

func normalizeElements(raw []desktop.Element, window desktop.WindowInfo, limit int) []desktop.Element {
	if limit <= 0 {
		limit = maxObservedElements
	}
	out := make([]desktop.Element, 0, len(raw))
	for _, el := range raw {
		el.Role = strings.ToLower(strings.TrimSpace(el.Role))
		el.Name = strings.TrimSpace(el.Name)
		el.Value = strings.TrimSpace(el.Value)
		el.Description = strings.TrimSpace(el.Description)
		el.Identifier = strings.TrimSpace(el.Identifier)
		el.Layer = strings.ToLower(strings.TrimSpace(el.Layer))
		if el.Role == "" || el.Rect.Width <= 0 || el.Rect.Height <= 0 {
			continue
		}
		if window.Rect.Width > 0 && window.Rect.Height > 0 {
			cx := el.Rect.X + el.Rect.Width/2
			cy := el.Rect.Y + el.Rect.Height/2
			if cx < window.Rect.X || cx >= window.Rect.X+window.Rect.Width ||
				cy < window.Rect.Y || cy >= window.Rect.Y+window.Rect.Height {
				continue
			}
			el.Rect = clampElementRect(el.Rect, window.Rect)
			if el.Rect.Width <= 0 || el.Rect.Height <= 0 {
				continue
			}
		}
		if el.Sensitive {
			el.Value = ""
		}
		out = append(out, el)
	}
	sort.SliceStable(out, func(i, j int) bool {
		li := elementLayerRank(out[i].Layer)
		lj := elementLayerRank(out[j].Layer)
		if li != lj {
			return li > lj
		}
		if out[i].Rect.Y != out[j].Rect.Y {
			return out[i].Rect.Y < out[j].Rect.Y
		}
		if out[i].Rect.X != out[j].Rect.X {
			return out[i].Rect.X < out[j].Rect.X
		}
		return out[i].Name < out[j].Name
	})
	if len(out) > limit {
		out = out[:limit]
	}
	for i := range out {
		out[i].ID = "e" + itoa(i+1)
	}
	return out
}

func elementLayerRank(layer string) int {
	switch strings.ToLower(strings.TrimSpace(layer)) {
	case "dialog":
		return 4
	case "sheet":
		return 3
	case "popover":
		return 2
	case "menu":
		return 1
	default:
		return 0
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	return string(buf[i:])
}

func clampElementRect(rect, bounds desktop.Rect) desktop.Rect {
	x0 := maxInt(rect.X, bounds.X)
	y0 := maxInt(rect.Y, bounds.Y)
	x1 := minInt(rect.X+rect.Width, bounds.X+bounds.Width)
	y1 := minInt(rect.Y+rect.Height, bounds.Y+bounds.Height)
	if x1 <= x0 || y1 <= y0 {
		return desktop.Rect{}
	}
	return desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func elementCenterNormalized(rect, window desktop.Rect) (int, int) {
	if window.Width <= 0 || window.Height <= 0 {
		return 0, 0
	}
	// Reuse the same center and normalized coordinate math as bounds targets.
	return boundsCenterNormalized(rect, window)
}

func elementInfoList(elements []desktop.Element, window desktop.WindowInfo) []ElementInfo {
	if len(elements) == 0 {
		return nil
	}
	out := make([]ElementInfo, 0, len(elements))
	for _, el := range elements {
		x, y := elementCenterNormalized(el.Rect, window.Rect)
		out = append(out, ElementInfo{
			ID:          el.ID,
			Role:        el.Role,
			Name:        el.Name,
			Value:       el.Value,
			Description: el.Description,
			Enabled:     el.Enabled,
			Focused:     el.Focused,
			Layer:       el.Layer,
			Sensitive:   el.Sensitive,
			X:           x,
			Y:           y,
		})
	}
	return out
}

// findElementMatch re-finds an element after a fresh accessibility scan. IDs
// are presentation-local, so matching uses stable identity first and then
// role/name/layer with a bounded center tolerance.
func findElementMatch(fresh []desktop.Element, want desktop.Element) (desktop.Element, bool) {
	if len(fresh) == 0 {
		return desktop.Element{}, false
	}
	wantCenterX, wantCenterY := rectCenter(want.Rect)
	if want.Identifier != "" {
		for _, el := range fresh {
			if el.Identifier == want.Identifier && strings.EqualFold(el.Role, want.Role) &&
				strings.EqualFold(el.Name, want.Name) {
				if centerDistance(el.Rect, wantCenterX, wantCenterY) <= elementMatchTolPx {
					return el, true
				}
			}
		}
	}
	bestIdx := -1
	bestDist := math.MaxFloat64
	for i, el := range fresh {
		if !strings.EqualFold(el.Role, want.Role) {
			continue
		}
		if !strings.EqualFold(el.Name, want.Name) {
			continue
		}
		if want.Layer != "" && el.Layer != want.Layer {
			continue
		}
		dist := centerDistance(el.Rect, wantCenterX, wantCenterY)
		if dist <= elementMatchTolPx && dist < bestDist {
			bestIdx = i
			bestDist = dist
		}
	}
	if bestIdx < 0 {
		return desktop.Element{}, false
	}
	return fresh[bestIdx], true
}

func rectCenter(r desktop.Rect) (int, int) {
	return r.X + r.Width/2, r.Y + r.Height/2
}

func centerDistance(r desktop.Rect, x, y int) float64 {
	cx, cy := rectCenter(r)
	return math.Hypot(float64(cx-x), float64(cy-y))
}
