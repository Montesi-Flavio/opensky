package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const maxMarkLabelLen = 80

type MarkSpec struct {
	FrameID string
	X       int
	Y       int
	Label   string
}

type MarkTool struct{}

type markInput struct {
	X     *float64 `json:"x"`
	Y     *float64 `json:"y"`
	Label string   `json:"label"`
}

func (MarkTool) Name() string {
	return "mark"
}

func (MarkTool) Description() string {
	return "Place a visual marker on the latest observed frame using normalized 0-1000 coordinates. Does not click or modify the desktop."
}

func (MarkTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"x": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
			"y": map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
			"label": map[string]any{
				"type":      "string",
				"maxLength": maxMarkLabelLen,
			},
		},
		"required":             []string{"x", "y"},
		"additionalProperties": false,
	}
}

func (MarkTool) Idempotent() bool {
	return true
}

func (MarkTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	var in markInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if in.X == nil || in.Y == nil {
		return ToolResult{OK: false, Error: "x and y are required"}
	}
	normX, err := normalizedCoordinate(*in.X, "x")
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	normY, err := normalizedCoordinate(*in.Y, "y")
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	label := strings.TrimSpace(in.Label)
	if len([]rune(label)) > maxMarkLabelLen {
		return ToolResult{OK: false, Error: fmt.Sprintf("label must be at most %d characters", maxMarkLabelLen)}
	}

	frameID := ""
	if env.State != nil {
		if _, frame := env.State.Observation(); frame != nil {
			frameID = frame.ID
		}
	}
	text := fmt.Sprintf("Marked (%d, %d)", normX, normY)
	if label != "" {
		text += ": " + label
	}
	text += "."
	return ToolResult{
		OK:   true,
		Text: text,
		Mark: &MarkSpec{
			FrameID: frameID,
			X:       normX,
			Y:       normY,
			Label:   label,
		},
	}
}
