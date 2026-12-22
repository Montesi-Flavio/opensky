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
)

type DragTool struct{}

type dragInput struct {
	From           *Target  `json:"from"`
	To             *Target  `json:"to"`
	FromX          *float64 `json:"from_x"`
	FromY          *float64 `json:"from_y"`
	ToX            *float64 `json:"to_x"`
	ToY            *float64 `json:"to_y"`
	Button         string   `json:"button"`
	DurationMs     *int     `json:"duration_ms"`
	ExpectedEffect string   `json:"expected_effect"`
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
	if opts.Grounding {
		return "Drag with a mouse button between two targets. Prefer from/to targets with query and a short 2-4 word visible label so the grounding model locates them; use point (normalized 0-1000) or bounds (desktop pixels) for known coordinates. Inspect the returned frame and verification verdict before repeating."
	}
	return "Drag with a mouse button between two targets. Use from/to targets with point (normalized 0-1000) or bounds (desktop pixels); target.query requires a configured grounding model. Inspect the returned frame and verification verdict before repeating."
}

func (DragTool) InputSchema() map[string]any {
	return (DragTool{}).InputSchemaWithOptions(DefinitionOptions{})
}

func (DragTool) InputSchemaWithOptions(opts DefinitionOptions) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"from": targetSchema(opts),
			"to":   targetSchema(opts),
			"button": map[string]any{
				"type":    "string",
				"enum":    []string{"left", "right", "middle"},
				"default": "left",
			},
			"duration_ms": map[string]any{
				"type":    "integer",
				"minimum": minDragDurationMs,
				"maximum": maxDragDurationMs,
				"default": defaultDragDurationMs,
			},
			"expected_effect": map[string]any{
				"type":        "string",
				"maxLength":   300,
				"description": "Briefly describe the visible change expected after the drag; used by the verifier.",
			},
		},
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
	duration := defaultDragDurationMs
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
	description := fmt.Sprintf("Dragged %s from (%d, %d) to (%d, %d) over %dms.", button, fromX, fromY, toX, toY, duration)
	result := executeAndObserveReported(ctx, env, desktop.Action{
		Type:       "drag",
		NormX:      fromX,
		NormY:      fromY,
		ToNormX:    toX,
		ToNormY:    toY,
		Button:     button,
		DurationMs: duration,
		GlideMs:    PointerGlideDurationMs,
	}, description, ActionReport{
		Target:     &ActionPoint{X: fromX, Y: fromY},
		To:         &ActionPoint{X: toX, Y: toY},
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
