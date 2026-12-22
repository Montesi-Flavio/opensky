package tools

import (
	"context"
	"errors"
	"fmt"
	"image"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

type ObserveTool struct{}

type captureOutcome struct {
	Window desktop.WindowInfo
	Frame  desktop.Frame
	Thumb  desktop.Thumbnail
	Diff   *desktop.DiffResult
	Image  image.Image
}

func (ObserveTool) Name() string {
	return "observe"
}

func (ObserveTool) Description() string {
	return "Capture the active window and return its latest frame. When accessibility is available, also returns a numbered element table; prefer target.element_id for controls shown in that table. Action tools otherwise use normalized 0-1000 coordinates relative to this frame."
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
	outcome, err := captureFrame(ctx, env)
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}

	title := outcome.Window.Title
	if title == "" {
		title = outcome.Window.ID
	}
	result := ToolResult{
		OK:     true,
		Text:   fmt.Sprintf("Captured frame %s of window %q (%dx%d).", outcome.Frame.ID, title, outcome.Frame.Width, outcome.Frame.Height),
		Frame:  &outcome.Frame,
		Window: &outcome.Window,
	}
	if env.State != nil {
		env.State.SetElements(outcome.Frame.ID, nil)
	}
	if elements, ok := inspectElements(ctx, env, outcome.Window); ok {
		if env.State != nil {
			env.State.SetElements(outcome.Frame.ID, elements)
		}
		if len(elements) > 0 {
			result.Elements = elementInfoList(elements, outcome.Window)
			result.Text += fmt.Sprintf(" Accessibility table has %d elements; use target.element_id for a listed control.", len(result.Elements))
		}
	}
	if outcome.Diff != nil {
		changed := outcome.Diff.Changed
		result.Changed = &changed
		result.ChangeRatio = outcome.Diff.Ratio
	}
	return result
}

func captureDesktop(ctx context.Context, env ToolEnv) (desktop.CaptureResult, desktop.Thumbnail, error) {
	if err := ctx.Err(); err != nil {
		return desktop.CaptureResult{}, desktop.Thumbnail{}, err
	}
	if env.Desktop == nil {
		return desktop.CaptureResult{}, desktop.Thumbnail{}, errors.New("desktop bridge is not configured")
	}
	capture, err := env.Desktop.Capture(ctx, desktop.CaptureRequest{})
	if err != nil {
		return desktop.CaptureResult{}, desktop.Thumbnail{}, fmt.Errorf("capture: %w", err)
	}
	if capture.Image == nil {
		return desktop.CaptureResult{}, desktop.Thumbnail{}, errors.New("capture returned no image")
	}
	return capture, desktop.ThumbnailFromImage(capture.Image), nil
}

func saveCapture(
	env ToolEnv,
	capture desktop.CaptureResult,
	thumb desktop.Thumbnail,
	diff *desktop.DiffResult,
) (desktop.WindowInfo, desktop.Frame, error) {
	if env.Frames == nil {
		return desktop.WindowInfo{}, desktop.Frame{}, errors.New("frame store is not configured")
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
		var diffCopy *desktop.DiffResult
		if diff != nil {
			copied := *diff
			copied.DirtyRects = append([]desktop.DirtyRect(nil), diff.DirtyRects...)
			diffCopy = &copied
		}
		env.State.RecordObservationWithImage(&window, &frame, &thumb, diffCopy, capture.Image)
	}
	return window, frame, nil
}

func captureFrame(ctx context.Context, env ToolEnv) (captureOutcome, error) {
	// Read the comparison baseline before capturing. The frame scheduler may
	// update RunState concurrently, and reading state after the capture would
	// compare the new frame with itself.
	var prev *desktop.Thumbnail
	if env.State != nil {
		prev = env.State.Thumbnail()
	}
	return captureFrameWithBaseline(ctx, env, prev)
}

func captureFrameWithBaseline(ctx context.Context, env ToolEnv, prev *desktop.Thumbnail) (captureOutcome, error) {
	if env.Frames == nil {
		return captureOutcome{}, errors.New("frame store is not configured")
	}
	capture, thumb, err := captureDesktop(ctx, env)
	if err != nil {
		return captureOutcome{}, err
	}

	var diff *desktop.DiffResult
	if prev != nil {
		result := desktop.CompareThumbnails(*prev, thumb, desktop.DefaultDiffOptions())
		diff = &result
	}

	window, frame, err := saveCapture(env, capture, thumb, diff)
	if err != nil {
		return captureOutcome{}, err
	}
	return captureOutcome{
		Window: window,
		Frame:  frame,
		Thumb:  thumb,
		Diff:   diff,
		Image:  capture.Image,
	}, nil
}
