package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	defaultDragDurationMs = 400
	minDragDurationMs     = 50
	maxDragDurationMs     = 5000
	// maxDragPathPoints bounds the waypoints between from and to.
	maxDragPathPoints = desktop.MaxDragPathPoints - 2
	// dragPathMsPerPoint sets the default duration of a path drag.
	dragPathMsPerPoint = 40
)

type dragPathPoint struct {
	X *float64 `json:"x"`
	Y *float64 `json:"y"`
}

type DragTool struct{}

type dragInput struct {
	From           *Target         `json:"from"`
	To             *Target         `json:"to"`
	FromX          *float64        `json:"from_x"`
	FromY          *float64        `json:"from_y"`
	ToX            *float64        `json:"to_x"`
	ToY            *float64        `json:"to_y"`
	Path           []dragPathPoint `json:"path"`
	Button         string          `json:"button"`
	DurationMs     *int            `json:"duration_ms"`
	ExpectedEffect string          `json:"expected_effect"`
}

func (DragTool) Name() string {
	return "drag"
}

func (DragTool) Description() string {
	return (DragTool{}).DescriptionWithOptions(DefinitionOptions{})
}

func (DragTool) DescriptionWithOptions(opts DefinitionOptions) string {
	if opts.Grounding && opts.GroundingRequireQuery {
		return "Drag with a mouse button between two targets. A grounding model is active and target.query is required: provide short 2-4 word visible labels for from/to; point/bounds are not available in this mode. Inspect the returned frame and verification verdict before repeating."
	}
	const drawing = " To draw a figure in Paint use draw, which finds the sheet and centers the figure. To draw freehand in another app (lines, curves, shapes or handwriting in a paint or whiteboard app, after picking its brush or pencil), set from.point and to.point to the stroke's ends and path to the points in between, in order, in the same normalized 0-1000 frame coordinates: the button stays pressed along the whole path. Close a shape by ending where it started; use one drag per stroke (act can run up to 8 strokes) and about 8-40 points per stroke. To write typed text in a drawing app, pick its text tool, click the canvas and use type."
	if opts.Grounding {
		return "Drag with a mouse button between two targets. Prefer from/to targets with query and a short 2-4 word visible label so the grounding model locates them; use point (normalized 0-1000) or bounds (desktop pixels) for known coordinates." + drawing + " Inspect the returned frame and verification verdict before repeating."
	}
	return "Drag with a mouse button between two targets. Use from/to targets with point (normalized 0-1000) or bounds (desktop pixels); target.query requires a configured grounding model." + drawing + " Inspect the returned frame and verification verdict before repeating."
}

func (DragTool) InputSchema() map[string]any {
	return (DragTool{}).InputSchemaWithOptions(DefinitionOptions{})
}

func (DragTool) InputSchemaWithOptions(opts DefinitionOptions) map[string]any {
	properties := map[string]any{
		"from": targetSchema(opts),
		"to":   targetSchema(opts),
		"button": map[string]any{
			"type":    "string",
			"enum":    []string{"left", "right", "middle"},
			"default": "left",
		},
		"duration_ms": map[string]any{
			"type":        "integer",
			"minimum":     minDragDurationMs,
			"maximum":     maxDragDurationMs,
			"description": fmt.Sprintf("Default %d ms, or %d ms per path point (up to %d) when path is set.", defaultDragDurationMs, dragPathMsPerPoint, maxDragDurationMs),
		},
		"expected_effect": map[string]any{
			"type":        "string",
			"maxLength":   300,
			"description": "Briefly describe the visible change expected after the drag; used by the verifier.",
		},
	}
	if !(opts.Grounding && opts.GroundingRequireQuery) {
		properties["path"] = map[string]any{
			"type":        "array",
			"maxItems":    maxDragPathPoints,
			"description": "Optional waypoints between from and to, in order, as normalized 0-1000 points of the latest frame. The button stays pressed along the polyline, so it draws freehand strokes, curves and shapes.",
			"items": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"x": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
					"y": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
				},
				"required":             []string{"x", "y"},
				"additionalProperties": false,
			},
		}
	}
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             []string{"from", "to"},
		"additionalProperties": false,
	}
}

func (DragTool) Idempotent() bool {
	return false
}

func (DragTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in dragInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	button := strings.ToLower(strings.TrimSpace(in.Button))
	if button == "" {
		button = "left"
	}
	switch button {
	case "left", "right", "middle":
	default:
		return ToolResult{OK: false, Error: fmt.Sprintf("unsupported button %q", in.Button)}
	}
	path, err := dragPath(in)
	if err != nil {
		return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
	}
	duration := defaultDragDurationMs
	if len(path) > 0 {
		duration = min(max(defaultDragDurationMs, dragPathMsPerPoint*(len(path)+1)), maxDragDurationMs)
	}
	if in.DurationMs != nil {
		duration = *in.DurationMs
	}
	if duration < minDragDurationMs || duration > maxDragDurationMs {
		return ToolResult{OK: false, Error: fmt.Sprintf("duration_ms must be between %d and %d", minDragDurationMs, maxDragDurationMs)}
	}
	var fromX, fromY, toX, toY int
	var targetROI *desktop.Rect
	var outcome *TargetOutcome
	if in.From != nil || in.To != nil {
		if in.From == nil || in.To == nil {
			return ToolResult{OK: false, Status: StatusRejected, Error: "drag requires both from and to targets"}
		}
		from, err := resolveToolTarget(ctx, in.From, nil, nil, env)
		if err != nil {
			return ToolResult{OK: false, Status: StatusRejected, Error: "from: " + err.Error()}
		}
		to, err := resolveToolTarget(ctx, in.To, nil, nil, env)
		if err != nil {
			return ToolResult{OK: false, Status: StatusRejected, Error: "to: " + err.Error()}
		}
		fromX, fromY = from.NormX, from.NormY
		toX, toY = to.NormX, to.NormY
		targetROI = unionROI(from.ROI, to.ROI)
		if targetROI == nil {
			targetROI = unionROI(from.CheckRect, to.CheckRect)
		}
		outcome = combinedTargetOutcome(from, to)
	} else {
		if in.FromX == nil || in.FromY == nil || in.ToX == nil || in.ToY == nil {
			return ToolResult{OK: false, Error: "from_x, from_y, to_x and to_y are required"}
		}
		var err error
		if fromX, err = normalizedCoordinate(*in.FromX, "from_x"); err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}
		if fromY, err = normalizedCoordinate(*in.FromY, "from_y"); err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}
		if toX, err = normalizedCoordinate(*in.ToX, "to_x"); err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}
		if toY, err = normalizedCoordinate(*in.ToY, "to_y"); err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}
	}
	points := append(append([]desktop.NormPoint{{X: fromX, Y: fromY}}, path...), desktop.NormPoint{X: toX, Y: toY})
	if err := checkStaysOnSheet(ctx, env, points); err != nil {
		return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
	}
	description := fmt.Sprintf("Dragged %s from (%d, %d) to (%d, %d) over %dms.", button, fromX, fromY, toX, toY, duration)
	var reportPath []ActionPoint
	if len(path) > 0 {
		description = fmt.Sprintf("Dragged %s from (%d, %d) through %d waypoints to (%d, %d) over %dms.", button, fromX, fromY, len(path), toX, toY, duration)
		reportPath = make([]ActionPoint, len(path))
		for i, point := range path {
			reportPath[i] = ActionPoint{X: point.X, Y: point.Y}
		}
		if env.State != nil {
			if window, _ := env.State.Observation(); window != nil {
				for _, point := range path {
					targetROI = unionROI(targetROI, targetPointPatch(point.X, point.Y, window.Rect))
				}
			}
		}
	}
	result := executeAndObserveReported(ctx, env, desktop.Action{
		Type:       "drag",
		NormX:      fromX,
		NormY:      fromY,
		ToNormX:    toX,
		ToNormY:    toY,
		Path:       path,
		Button:     button,
		DurationMs: duration,
		GlideMs:    PointerGlideDurationMs,
	}, description, ActionReport{
		Target:     &ActionPoint{X: fromX, Y: fromY},
		To:         &ActionPoint{X: toX, Y: toY},
		Path:       reportPath,
		Button:     button,
		DurationMs: duration,
		GlideMs:    PointerGlideDurationMs,
	})
	if result.OK {
		result.TargetROI = targetROI
		result.Target = outcome
	}
	return result
}

// dragPath validates the optional waypoints of a drag.
func dragPath(in dragInput) ([]desktop.NormPoint, error) {
	if len(in.Path) == 0 {
		return nil, nil
	}
	if len(in.Path) > maxDragPathPoints {
		return nil, fmt.Errorf("path accepts at most %d points; split the stroke into several drags", maxDragPathPoints)
	}
	if (in.From != nil && strings.TrimSpace(in.From.FrameID) != "") || (in.To != nil && strings.TrimSpace(in.To.FrameID) != "") {
		return nil, fmt.Errorf("path uses the latest full frame: set from/to without frame_id")
	}
	path := make([]desktop.NormPoint, len(in.Path))
	for i, point := range in.Path {
		if point.X == nil || point.Y == nil {
			return nil, fmt.Errorf("path[%d] requires x and y", i)
		}
		x, err := normalizedCoordinate(*point.X, fmt.Sprintf("path[%d].x", i))
		if err != nil {
			return nil, err
		}
		y, err := normalizedCoordinate(*point.Y, fmt.Sprintf("path[%d].y", i))
		if err != nil {
			return nil, err
		}
		path[i] = desktop.NormPoint{X: x, Y: y}
	}
	return path, nil
}

func combinedTargetOutcome(from, to ResolvedTarget) *TargetOutcome {
	if from.Source == "query" || to.Source == "query" {
		label := from.Label
		if label == "" {
			label = to.Label
		}
		confidence := from.Confidence
		if to.Confidence > 0 && (confidence == 0 || to.Confidence < confidence) {
			confidence = to.Confidence
		}
		return &TargetOutcome{Source: "query", Label: label, Confidence: confidence}
	}
	if from.Source != "" {
		return targetOutcome(from)
	}
	return targetOutcome(to)
}

func unionROI(a, b *desktop.Rect) *desktop.Rect {
	if a == nil {
		return copyRect(b)
	}
	if b == nil {
		return copyRect(a)
	}
	x0 := a.X
	if b.X < x0 {
		x0 = b.X
	}
	y0 := a.Y
	if b.Y < y0 {
		y0 = b.Y
	}
	x1 := a.X + a.Width
	if b.X+b.Width > x1 {
		x1 = b.X + b.Width
	}
	y1 := a.Y + a.Height
	if b.Y+b.Height > y1 {
		y1 = b.Y + b.Height
	}
	return &desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}
