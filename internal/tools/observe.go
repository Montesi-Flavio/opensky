package tools

import (
	"context"
	"errors"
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
	return "Capture the active window and return its latest frame. Action tools use normalized 0-1000 coordinates relative to this frame."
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
	window, frame, err := captureFrame(ctx, env)
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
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

func captureFrame(ctx context.Context, env ToolEnv) (desktop.WindowInfo, desktop.Frame, error) {
	if err := ctx.Err(); err != nil {
		return desktop.WindowInfo{}, desktop.Frame{}, err
	}
	if env.Desktop == nil {
		return desktop.WindowInfo{}, desktop.Frame{}, errors.New("desktop bridge is not configured")
	}
	if env.Frames == nil {
		return desktop.WindowInfo{}, desktop.Frame{}, errors.New("frame store is not configured")
	}

	capture, err := env.Desktop.Capture(ctx, desktop.CaptureRequest{})
	if err != nil {
		return desktop.WindowInfo{}, desktop.Frame{}, fmt.Errorf("capture: %w", err)
	}
	if capture.Image == nil {
		return desktop.WindowInfo{}, desktop.Frame{}, errors.New("capture returned no image")
	}

	frame, err := env.Frames.Save(store.FrameMeta{
		WindowID: capture.Window.ID,
		Scale:    capture.Window.DPIScale,
	}, capture.Image)
	if err != nil {
		return desktop.WindowInfo{}, desktop.Frame{}, fmt.Errorf("save frame: %w", err)
	}

	window := capture.Window
	if env.State != nil {
		env.State.SetObservation(&window, &frame)
	}
	return window, frame, nil
}
