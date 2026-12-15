package tools

import (
	"context"
	"fmt"

	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
)

type ObserveTool struct{}

func (ObserveTool) Name() string {
	return "observe"
}

func (ObserveTool) Description() string {
	return "Capture the active window and return its latest frame for visual inspection."
}

func (ObserveTool) InputSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{},
		"additionalProperties": false,
	}
}

func (ObserveTool) Idempotent() bool {
	return true
}

func (ObserveTool) Execute(ctx context.Context, _ model.ToolCall, env ToolEnv) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if env.Desktop == nil {
		return ToolResult{OK: false, Error: "desktop bridge is not configured"}
	}

	window, err := env.Desktop.ActiveWindow(ctx)
	if err != nil {
		return ToolResult{OK: false, Error: fmt.Sprintf("active window: %v", err)}
	}
	frame, err := env.Desktop.Capture(ctx, desktop.CaptureRequest{WindowID: window.ID})
	if err != nil {
		return ToolResult{OK: false, Error: fmt.Sprintf("capture: %v", err)}
	}

	return ToolResult{
		OK:     true,
		Text:   fmt.Sprintf("Captured frame %s of window %q (%dx%d).", frame.ID, window.Title, frame.Width, frame.Height),
		Frame:  &frame,
		Window: &window,
	}
}
