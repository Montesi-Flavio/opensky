package tools

import (
	"context"
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
)

// Target is a pointer/scroll/drag destination. Point coordinates are the same
// normalized 0..1000 frame coordinates used by the legacy x/y arguments.
type Target struct {
	Point  *Point        `json:"point,omitempty"`
	Bounds *desktop.Rect `json:"bounds,omitempty"`
	Query  string        `json:"query,omitempty"`
	ROI    *desktop.Rect `json:"roi,omitempty"`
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
	Source     string
	Label      string
	Confidence float64
}

func targetSchema(opts DefinitionOptions) map[string]any {
	if opts.Grounding && opts.GroundingRequireQuery {
		return map[string]any{
			"type":        "object",
			"description": "A grounding model is required for target selection. Provide query with the control's visible label, copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\"); it is located by accessibility name, on-screen text or the grounding model. ROI optionally restricts verification to a desktop-pixel region.",
			"properties": map[string]any{
				"roi": rectSchema(),
				"query": map[string]any{
					"type":        "string",
					"maxLength":   200,
					"description": "Short 2-4 word visible control label (for example, \"Launch button\"); the grounding model locates it.",
				},
			},
			"required":             []string{"query"},
			"additionalProperties": false,
		}
	}
	description := "Choose exactly one of point, bounds, or query. point uses normalized 0-1000 coordinates from the latest frame; bounds is a desktop-pixel rectangle; query requires a configured grounding model (unavailable in this session). ROI optionally restricts verification to a desktop-pixel region."
	queryDescription := "Natural-language target query; requires a configured grounding model."
	if opts.Grounding {
		description = "Choose exactly one of point, bounds, or query. Prefer query with the target's visible label, copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\"), when the target is visible but you are not certain of exact pixels; it is located by accessibility name, on-screen text or a grounding model. point uses normalized 0-1000 coordinates from the latest frame; bounds is a desktop-pixel rectangle. ROI optionally restricts verification to a desktop-pixel region."
		queryDescription = "The control's visible label, 1-4 words copied exactly as shown on screen in the screen's language (for example \"Pausa\" or \"Salva con nome\", not \"pause button\"). It is matched against accessibility names and on-screen text, so never translate or describe it."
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
			"bounds": rectSchema(),
			"roi":    rectSchema(),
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
		return ResolvedTarget{NormX: x, NormY: y, Source: "point"}, nil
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
	if choices == 0 {
		return ResolvedTarget{}, fmt.Errorf("target must specify point, bounds or query")
	}
	if choices > 1 {
		return ResolvedTarget{}, fmt.Errorf("target must specify exactly one of point, bounds or query")
	}
	var window *desktop.WindowInfo
	if env.State != nil {
		window, _ = env.State.Observation()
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
		return ResolvedTarget{NormX: x, NormY: y, ROI: copyRect(target.ROI), Source: "point"}, nil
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
		return ResolvedTarget{NormX: x, NormY: y, Bounds: copyRect(target.Bounds), ROI: roi, Source: "bounds"}, nil
	default:
		if env.Grounder == nil {
			return ResolvedTarget{}, fmt.Errorf("grounding_not_configured: query target requires a grounding model; use point or bounds instead")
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
		return ResolvedTarget{
			NormX:      grounded.NormX,
			NormY:      grounded.NormY,
			Bounds:     copyRect(grounded.Bounds),
			ROI:        roi,
			Source:     "query",
			Label:      grounded.Label,
			Confidence: grounded.Confidence,
		}, nil
	}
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
