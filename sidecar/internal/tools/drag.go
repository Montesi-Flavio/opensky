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
	FromX      *float64 `json:"from_x"`
	FromY      *float64 `json:"from_y"`
	ToX        *float64 `json:"to_x"`
	ToY        *float64 `json:"to_y"`
	Button     string   `json:"button"`
	DurationMs *int     `json:"duration_ms"`
}

func (DragTool) Name() string {
	return "drag"
}

func (DragTool) Description() string {
	return "Drag with a mouse button between two normalized 0-1000 coordinates inside the active window. Returns a new observation frame."
}

func (DragTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"from_x": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
			"from_y": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
			"to_x":   map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
			"to_y":   map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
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
		},
		"required":             []string{"from_x", "from_y", "to_x", "to_y"},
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
	if in.FromX == nil || in.FromY == nil || in.ToX == nil || in.ToY == nil {
		return ToolResult{OK: false, Error: "from_x, from_y, to_x and to_y are required"}
	}
	fromX, err := normalizedCoordinate(*in.FromX, "from_x")
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	fromY, err := normalizedCoordinate(*in.FromY, "from_y")
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	toX, err := normalizedCoordinate(*in.ToX, "to_x")
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	toY, err := normalizedCoordinate(*in.ToY, "to_y")
	if err != nil {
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
	description := fmt.Sprintf("Dragged %s from (%d, %d) to (%d, %d) over %dms.", button, fromX, fromY, toX, toY, duration)
	return executeAndObserve(ctx, env, desktop.Action{
		Type:       "drag",
		NormX:      fromX,
		NormY:      fromY,
		ToNormX:    toX,
		ToNormY:    toY,
		Button:     button,
		DurationMs: duration,
	}, description)
}
