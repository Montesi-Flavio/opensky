package tools

import (
	"context"
	"fmt"

	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
	"github.com/icodehq/icode-dive/internal/store"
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
	if env.Frames == nil {
		return ToolResult{OK: false, Error: "frame store is not configured"}
	}

	capture, err := env.Desktop.Capture(ctx, desktop.CaptureRequest{})
	if err != nil {
		return ToolResult{OK: false, Error: fmt.Sprintf("capture: %v", err)}
	}
	if capture.Image == nil {
		return ToolResult{OK: false, Error: "capture returned no image"}
	}

	frame, err := env.Frames.Save(store.FrameMeta{
		WindowID: capture.Window.ID,
		Scale:    capture.Window.DPIScale,
	}, capture.Image)
	if err != nil {
		return ToolResult{OK: false, Error: fmt.Sprintf("save frame: %v", err)}
	}

	window := capture.Window
	if env.State != nil {
		env.State.SetObservation(&window, &frame)
	}

	title := window.Title
	if title == "" {
		title = window.ID
	}
	return ToolResult{
		OK:     true,
		Text:   fmt.Sprintf("Captured frame %s of window %q (%dx%d).", frame.ID, title, frame.Width, frame.Height),
		Frame:  &frame,
		Window: &window,
	}
}
