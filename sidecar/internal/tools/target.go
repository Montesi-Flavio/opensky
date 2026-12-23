package tools

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
)

// Target is a pointer/scroll/drag destination. Point coordinates are the same
// normalized 0..1000 frame coordinates used by the legacy x/y arguments.
type Target struct {
	Point     *Point        `json:"point,omitempty"`
	Bounds    *desktop.Rect `json:"bounds,omitempty"`
	Query     string        `json:"query,omitempty"`
	ElementID string        `json:"element_id,omitempty"`
	FrameID   string        `json:"frame_id,omitempty"`
	ROI       *desktop.Rect `json:"roi,omitempty"`
}

type Point struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
}

type ResolvedTarget struct {
	NormX      int
	NormY      int
	Bounds     *desktop.Rect
	ROI        *desktop.Rect
	CheckRect  *desktop.Rect
	Element    *desktop.Element
	Source     string
	Label      string
	Confidence float64
}

func targetSchema(opts DefinitionOptions) map[string]any {
	elementProperty := map[string]any{
		"type":        "string",
		"maxLength":   32,
		"description": "Element id from the latest observe element table (for example e3). Preferred when the table contains the control; the harness revalidates it before acting.",
	}
	if opts.Grounding && opts.GroundingRequireQuery {
		return map[string]any{
			"type":        "object",
			"description": "Choose element_id when the latest observe table contains the control, otherwise query with the control's visible label, copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\"); it is located by accessibility name, on-screen text or the grounding model. ROI optionally restricts verification to a desktop-pixel region.",
			"properties": map[string]any{
				"roi":        rectSchema(),
				"element_id": elementProperty,
				"query": map[string]any{
					"type":        "string",
					"maxLength":   200,
					"description": "Exact visible control label (for example, \"Save button\" or \"内容管理\"). Only for controls not present in the accessibility element table; never use placeholder or cursor terms.",
				},
			},
			"additionalProperties": false,
		}
	}
	description := "Choose exactly one of element_id, point, bounds, or query. Prefer element_id when the latest observe returned an element table. point uses normalized 0-1000 coordinates from the latest frame (or from a crop when frame_id is set); bounds is a desktop-pixel rectangle; query requires a configured grounding model (unavailable in this session). ROI optionally restricts verification to a desktop-pixel region."
	queryDescription := "Exact visible control label; only for controls not in the accessibility element table. Never use placeholder or cursor terms."
	if opts.Grounding {
		description = "Choose exactly one of element_id, point, bounds, or query. Prefer element_id when the latest observe returned an element table; otherwise prefer query with the control's visible label, copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\"), when the target is visible but you are not certain of exact pixels; it is located by accessibility name, on-screen text or a grounding model. point uses normalized 0-1000 coordinates from the latest frame (or from a crop when frame_id is set); bounds is a desktop-pixel rectangle. ROI optionally restricts verification to a desktop-pixel region."
		queryDescription = "The control's visible label, 1-4 words copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\"). It is matched against accessibility names and on-screen text, so never translate or describe it. Only for controls not in the accessibility element table; never use placeholder or cursor terms."
	}
	return map[string]any{
		"type":        "object",
		"description": description,
		"properties": map[string]any{
			"point": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"x": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
					"y": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
				},
				"required":             []string{"x", "y"},
				"additionalProperties": false,
			},
			"bounds":     rectSchema(),
			"roi":        rectSchema(),
			"element_id": elementProperty,
			"frame_id": map[string]any{
				"type":        "string",
				"maxLength":   64,
				"description": "Only with point: the observation_id of a cropped observe_region frame. point x/y are normalized to that crop and mapped back to the full window before acting.",
			},
			"query": map[string]any{
				"type":        "string",
				"maxLength":   200,
				"description": queryDescription,
			},
		},
		"additionalProperties": false,
	}
}
func rectSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"x":      map[string]any{"type": "integer"},
			"y":      map[string]any{"type": "integer"},
			"width":  map[string]any{"type": "integer", "minimum": 1},
			"height": map[string]any{"type": "integer", "minimum": 1},
		},
		"required":             []string{"x", "y", "width", "height"},
		"additionalProperties": false,
	}
}

func resolveToolTarget(ctx context.Context, target *Target, legacyX, legacyY *float64, env ToolEnv) (ResolvedTarget, error) {
	var window *desktop.WindowInfo
	if env.State != nil {
		window, _ = env.State.Observation()
	}
	if target == nil {
		if legacyX == nil || legacyY == nil {
			return ResolvedTarget{}, fmt.Errorf("target or x and y are required")
		}
		x, err := normalizedCoordinate(*legacyX, "x")
		if err != nil {
			return ResolvedTarget{}, err
		}
		y, err := normalizedCoordinate(*legacyY, "y")
		if err != nil {
			return ResolvedTarget{}, err
		}
		resolved := ResolvedTarget{NormX: x, NormY: y, Source: "point"}
		if window != nil {
			resolved.CheckRect = targetPointPatch(x, y, window.Rect)
			if err := validateTargetStillFresh(ctx, env, &resolved, *window); err != nil {
				return ResolvedTarget{}, err
			}
		}
		return resolved, nil
	}
	choices := 0
	if target.Point != nil {
		choices++
	}
	if target.Bounds != nil {
		choices++
	}
	if strings.TrimSpace(target.Query) != "" {
		choices++
	}
	if strings.TrimSpace(target.ElementID) != "" {
		choices++
	}
	if choices == 0 {
		return ResolvedTarget{}, fmt.Errorf("target must specify element_id, point, bounds or query")
	}
	if choices > 1 {
		return ResolvedTarget{}, fmt.Errorf("target must specify exactly one of element_id, point, bounds or query")
	}
	if strings.TrimSpace(target.FrameID) != "" && target.Point == nil {
		return ResolvedTarget{}, fmt.Errorf("target.frame_id is only supported with target.point")
	}
	if target.ROI != nil {
		if window == nil {
			return ResolvedTarget{}, fmt.Errorf("no current observation; call observe first")
		}
		if err := validateROI(*target.ROI, window.Rect); err != nil {
			return ResolvedTarget{}, err
		}
	}
	switch {
	case target.Point != nil:
		if target.Point.X == nil || target.Point.Y == nil {
			return ResolvedTarget{}, fmt.Errorf("target.point x and y are required")
		}
		x, err := normalizedCoordinate(*target.Point.X, "target.point.x")
		if err != nil {
			return ResolvedTarget{}, err
		}
		y, err := normalizedCoordinate(*target.Point.Y, "target.point.y")
		if err != nil {
			return ResolvedTarget{}, err
		}
		if frameID := strings.TrimSpace(target.FrameID); frameID != "" {
			if env.State == nil {
				return ResolvedTarget{}, fmt.Errorf("target.frame_id=%s is unknown; call observe_region again", frameID)
			}
			crop, ok := env.State.Crop(frameID)
			if !ok {
				return ResolvedTarget{}, fmt.Errorf("target.frame_id=%s is unknown; use the observation_id returned by observe_region", frameID)
			}
			x = mapCropCoordinate(x, crop.X, crop.Width)
			y = mapCropCoordinate(y, crop.Y, crop.Height)
		}
		resolved := ResolvedTarget{NormX: x, NormY: y, ROI: copyRect(target.ROI), Source: "point"}
		if window != nil {
			resolved.CheckRect = targetPointPatch(x, y, window.Rect)
			if err := validateTargetStillFresh(ctx, env, &resolved, *window); err != nil {
				return ResolvedTarget{}, err
			}
		}
		return resolved, nil
	case target.Bounds != nil:
		if window == nil {
			return ResolvedTarget{}, fmt.Errorf("no current observation; call observe first")
		}
		if err := validateBounds(*target.Bounds, window.Rect); err != nil {
			return ResolvedTarget{}, err
		}
		x, y := boundsCenterNormalized(*target.Bounds, window.Rect)
		roi := copyRect(target.ROI)
		if roi == nil {
			roi = expandBounds(*target.Bounds, 24, window.Rect)
		}
		resolved := ResolvedTarget{
			NormX: x, NormY: y, Bounds: copyRect(target.Bounds), ROI: roi,
			CheckRect: expandBounds(*target.Bounds, 8, window.Rect), Source: "bounds",
		}
		if err := validateTargetStillFresh(ctx, env, &resolved, *window); err != nil {
			return ResolvedTarget{}, err
		}
		return resolved, nil
	case strings.TrimSpace(target.ElementID) != "":
		if window == nil || env.State == nil {
			return ResolvedTarget{}, fmt.Errorf("no current observation; call observe first")
		}
		elements := env.seenElements()
		if len(elements) == 0 {
			return ResolvedTarget{}, fmt.Errorf("stale_element: no accessibility element table; call observe again")
		}
		var found *desktop.Element
		for i := range elements {
			if elements[i].ID == strings.TrimSpace(target.ElementID) {
				copied := elements[i]
				found = &copied
				break
			}
		}
		if found == nil {
			return ResolvedTarget{}, fmt.Errorf("stale_element: element %s is not in the current observation; call observe again", strings.TrimSpace(target.ElementID))
		}
		x, y := elementCenterNormalized(found.Rect, window.Rect)
		roi := copyRect(target.ROI)
		if roi == nil {
			roi = expandBounds(found.Rect, 8, window.Rect)
		}
		label := strings.TrimSpace(strings.TrimSpace(found.Role) + " " + found.Name)
		resolved := ResolvedTarget{
			NormX: x, NormY: y, Bounds: copyRect(&found.Rect), ROI: roi,
			CheckRect: expandBounds(found.Rect, 12, window.Rect),
			Element:   found, Source: "element", Label: label, Confidence: 1,
		}
		if err := validateTargetStillFresh(ctx, env, &resolved, *window); err != nil {
			return ResolvedTarget{}, err
		}
		return resolved, nil
	default:
		query := strings.TrimSpace(target.Query)
		if isInvalidElementQuery(query) {
			return ResolvedTarget{}, fmt.Errorf("target_invalid: %q is not a specific visible control; use element_id or a concrete visible label", query)
		}
		if window != nil && env.State != nil {
			_, elements := env.State.Elements()
			if matched, confidence, ok := matchElementByQuery(elementsInROI(elements, target.ROI), query); ok {
				x, y := elementCenterNormalized(matched.Rect, window.Rect)
				roi := copyRect(target.ROI)
				if roi == nil {
					roi = expandBounds(matched.Rect, 8, window.Rect)
				}
				label := strings.TrimSpace(strings.TrimSpace(matched.Role) + " " + matched.Name)
				resolved := ResolvedTarget{
					NormX: x, NormY: y, Bounds: copyRect(&matched.Rect), ROI: roi,
					CheckRect: expandBounds(matched.Rect, 12, window.Rect),
					Element:   &matched, Source: "element", Label: label, Confidence: confidence,
				}
				if err := validateTargetStillFresh(ctx, env, &resolved, *window); err != nil {
					return ResolvedTarget{}, err
				}
				return resolved, nil
			}
		}
		if env.Grounder == nil {
			return ResolvedTarget{}, fmt.Errorf("grounding_not_configured: query target requires a grounding model; use element_id, point or bounds instead")
		}
		if window == nil {
			return ResolvedTarget{}, fmt.Errorf("no current observation; call observe first")
		}
		capture, _, err := captureDesktop(ctx, env)
		if err != nil {
			return ResolvedTarget{}, fmt.Errorf("grounding capture failed: %w", err)
		}
		frameID := ""
		if _, frame := env.State.Observation(); frame != nil {
			frameID = frame.ID
		}
		grounded, err := env.Grounder.Locate(ctx, grounding.Request{
			Query:   strings.TrimSpace(target.Query),
			Image:   capture.Image,
			Window:  capture.Window,
			ROI:     copyRect(target.ROI),
			FrameID: frameID,
		})
		if err != nil {
			if errors.Is(err, grounding.ErrNotFound) {
				return ResolvedTarget{}, fmt.Errorf("target_not_found: %q is not visible in the current frame; scroll or observe, then retry", strings.TrimSpace(target.Query))
			}
			if errors.Is(err, grounding.ErrLowConfidence) {
				return ResolvedTarget{}, fmt.Errorf("target_low_confidence: %v", err)
			}
			return ResolvedTarget{}, fmt.Errorf("grounding failed: %w", err)
		}
		if grounded.NormX < 0 || grounded.NormX > desktop.MaxNormalizedCoordinate ||
			grounded.NormY < 0 || grounded.NormY > desktop.MaxNormalizedCoordinate {
			return ResolvedTarget{}, fmt.Errorf("grounding returned out-of-range point (%d,%d)", grounded.NormX, grounded.NormY)
		}
		if grounded.Bounds != nil {
			if err := validateBounds(*grounded.Bounds, capture.Window.Rect); err != nil {
				return ResolvedTarget{}, fmt.Errorf("grounded bounds invalid: %w", err)
			}
		}
		roi := copyRect(target.ROI)
		if roi == nil && grounded.Bounds != nil {
			roi = expandBounds(*grounded.Bounds, 24, capture.Window.Rect)
		}
		resolved := ResolvedTarget{
			NormX:      grounded.NormX,
			NormY:      grounded.NormY,
			Bounds:     copyRect(grounded.Bounds),
			ROI:        roi,
			Source:     "query",
			Label:      grounded.Label,
			Confidence: grounded.Confidence,
		}
		if resolved.ROI != nil {
			resolved.CheckRect = resolved.ROI
		} else if resolved.Bounds != nil {
			resolved.CheckRect = expandBounds(*resolved.Bounds, 24, window.Rect)
		} else {
			resolved.CheckRect = targetPointPatch(resolved.NormX, resolved.NormY, window.Rect)
		}
		if err := validateTargetStillFresh(ctx, env, &resolved, *window); err != nil {
			return ResolvedTarget{}, err
		}
		return resolved, nil
	}
}

func mapCropCoordinate(v, origin, extent int) int {
	mapped := int(math.Round(float64(origin) + float64(v)*float64(extent)/float64(desktop.MaxNormalizedCoordinate)))
	if mapped < 0 {
		return 0
	}
	if mapped > desktop.MaxNormalizedCoordinate {
		return desktop.MaxNormalizedCoordinate
	}
	return mapped
}

func targetPointPatch(normX, normY int, window desktop.Rect) *desktop.Rect {
	if window.Width <= 0 || window.Height <= 0 {
		return nil
	}
	px := window.X + int(math.Round(float64(normX)*float64(window.Width-1)/float64(desktop.MaxNormalizedCoordinate)))
	py := window.Y + int(math.Round(float64(normY)*float64(window.Height-1)/float64(desktop.MaxNormalizedCoordinate)))
	const patch = 48
	rect := desktop.Rect{X: px - patch/2, Y: py - patch/2, Width: patch, Height: patch}
	if rect.X < window.X {
		rect.X = window.X
	}
	if rect.Y < window.Y {
		rect.Y = window.Y
	}
	if rect.X+rect.Width > window.X+window.Width {
		rect.Width = window.X + window.Width - rect.X
	}
	if rect.Y+rect.Height > window.Y+window.Height {
		rect.Height = window.Y + window.Height - rect.Y
	}
	if rect.Width <= 0 || rect.Height <= 0 {
		return nil
	}
	return &rect
}

func validateTargetStillFresh(ctx context.Context, env ToolEnv, resolved *ResolvedTarget, window desktop.WindowInfo) error {
	if resolved == nil || env.Desktop == nil || env.State == nil {
		return nil
	}
	if resolved.Element != nil {
		inspector, ok := env.Desktop.(desktop.ElementInspector)
		if !ok {
			return nil
		}
		fresh, err := inspector.ListElements(ctx, window, maxObservedElements)
		if err != nil {
			return fmt.Errorf("stale_target: could not revalidate element %s %q: %v; call observe again", resolved.Element.Role, resolved.Element.Name, err)
		}
		fresh = normalizeElements(fresh, window, maxObservedElements)
		matched, ok := findElementMatch(fresh, *resolved.Element)
		if !ok {
			return fmt.Errorf("stale_target: element %s %q changed or disappeared; call observe again", resolved.Element.Role, resolved.Element.Name)
		}
		x, y := elementCenterNormalized(matched.Rect, window.Rect)
		resolved.Element = &matched
		resolved.NormX, resolved.NormY = x, y
		resolved.Bounds = copyRect(&matched.Rect)
		resolved.ROI = expandBounds(matched.Rect, 8, window.Rect)
		resolved.CheckRect = expandBounds(matched.Rect, 12, window.Rect)
		return nil
	}
	// Prefer the exact frame the model saw. If the renderer is not running
	// (direct tool tests) fall back to the latest recorded observation image.
	var baseline image.Image
	if env.Scene != nil {
		baseline = env.Scene.Image
	} else if sent := env.State.LastSent(); sent != nil {
		baseline = sent.Image
	}
	if baseline == nil {
		baseline = env.State.Image()
	}
	if baseline == nil {
		return nil
	}
	capture, _, err := captureDesktop(ctx, env)
	if err != nil {
		return fmt.Errorf("target verification capture failed: %w", err)
	}
	if capture.Window.ID != window.ID || capture.Window.Rect != window.Rect {
		return fmt.Errorf("stale_target: active window changed; call observe again")
	}
	check := resolved.CheckRect
	if check == nil {
		check = resolved.ROI
	}
	if check == nil && resolved.Bounds != nil {
		check = expandBounds(*resolved.Bounds, 8, window.Rect)
	}
	if check == nil {
		check = targetPointPatch(resolved.NormX, resolved.NormY, window.Rect)
	}
	if check == nil {
		return nil
	}
	if env.anyContent {
		return nil
	}
	diff := desktop.CompareImageRegions(baseline, capture.Image, window, capture.Window, check, desktop.RegionDiffOptions{
		PixelThreshold: 8,
		MinRatio:       0.01,
		MinPixels:      4,
	})
	if diff.Comparable && diff.Changed {
		return fmt.Errorf("stale_target: the target area changed since the last observation; call observe again")
	}
	return nil
}
func targetOutcome(resolved ResolvedTarget) *TargetOutcome {
	if resolved.Source == "" {
		return nil
	}
	return &TargetOutcome{
		Source:     resolved.Source,
		Label:      resolved.Label,
		Confidence: resolved.Confidence,
	}
}

func validateBounds(bounds, window desktop.Rect) error {
	if bounds.Width <= 0 || bounds.Height <= 0 {
		return fmt.Errorf("target bounds must have positive width and height")
	}
	if window.Width <= 0 || window.Height <= 0 {
		return fmt.Errorf("active window has no geometry")
	}
	if bounds.X < window.X || bounds.Y < window.Y ||
		bounds.X+bounds.Width > window.X+window.Width ||
		bounds.Y+bounds.Height > window.Y+window.Height {
		return fmt.Errorf("target bounds must stay inside the active window")
	}
	return nil
}

func validateROI(roi, window desktop.Rect) error {
	if roi.Width <= 0 || roi.Height <= 0 {
		return fmt.Errorf("target ROI must have positive width and height")
	}
	if window.Width <= 0 || window.Height <= 0 {
		return fmt.Errorf("active window has no geometry")
	}
	if roi.X < window.X || roi.Y < window.Y ||
		roi.X+roi.Width > window.X+window.Width ||
		roi.Y+roi.Height > window.Y+window.Height {
		return fmt.Errorf("target ROI must stay inside the active window")
	}
	return nil
}

func boundsCenterNormalized(bounds, window desktop.Rect) (int, int) {
	cx := float64(bounds.X-window.X) + float64(bounds.Width-1)/2
	cy := float64(bounds.Y-window.Y) + float64(bounds.Height-1)/2
	nx := int(math.Round(cx * desktop.MaxNormalizedCoordinate / math.Max(1, float64(window.Width-1))))
	ny := int(math.Round(cy * desktop.MaxNormalizedCoordinate / math.Max(1, float64(window.Height-1))))
	if nx < 0 {
		nx = 0
	}
	if nx > desktop.MaxNormalizedCoordinate {
		nx = desktop.MaxNormalizedCoordinate
	}
	if ny < 0 {
		ny = 0
	}
	if ny > desktop.MaxNormalizedCoordinate {
		ny = desktop.MaxNormalizedCoordinate
	}
	return nx, ny
}

func expandBounds(bounds desktop.Rect, margin int, window desktop.Rect) *desktop.Rect {
	if bounds.Width <= 0 || bounds.Height <= 0 {
		return nil
	}
	padX := margin
	padY := margin
	x0 := bounds.X - padX
	y0 := bounds.Y - padY
	x1 := bounds.X + bounds.Width + padX
	y1 := bounds.Y + bounds.Height + padY
	if x0 < window.X {
		x0 = window.X
	}
	if y0 < window.Y {
		y0 = window.Y
	}
	if x1 > window.X+window.Width {
		x1 = window.X + window.Width
	}
	if y1 > window.Y+window.Height {
		y1 = window.Y + window.Height
	}
	if x1 <= x0 || y1 <= y0 {
		return nil
	}
	return &desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

func copyRect(rect *desktop.Rect) *desktop.Rect {
	if rect == nil {
		return nil
	}
	copied := *rect
	return &copied
}
