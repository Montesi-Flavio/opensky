package tools

import (
	"context"
	"fmt"
	"math"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

type ObserveRegionTool struct{}

type observeRegionInput struct {
	X      *float64 `json:"x"`
	Y      *float64 `json:"y"`
	Width  *float64 `json:"width"`
	Height *float64 `json:"height"`
}

func (ObserveRegionTool) Name() string {
	return "observe_region"
}

func (ObserveRegionTool) Description() string {
	return "Capture and crop a normalized 0-1000 rectangular region of the active window for closer inspection. Does not change the action coordinate frame."
}

func (ObserveRegionTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"x":      map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
			"y":      map[string]any{"type": "number", "minimum": 0, "maximum": 1000},
			"width":  map[string]any{"type": "number", "minimum": 1, "maximum": 1000},
			"height": map[string]any{"type": "number", "minimum": 1, "maximum": 1000},
		},
		"required":             []string{"x", "y", "width", "height"},
		"additionalProperties": false,
	}
}

func (ObserveRegionTool) Idempotent() bool {
	return true
}

func (ObserveRegionTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	if err := ctx.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	var in observeRegionInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if in.X == nil || in.Y == nil || in.Width == nil || in.Height == nil {
		return ToolResult{OK: false, Error: "x, y, width and height are required"}
	}
	x, y, width, height, err := validateRegion(*in.X, *in.Y, *in.Width, *in.Height)
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	if env.Frames == nil {
		return ToolResult{OK: false, Error: "frame store is not configured"}
	}
	if env.Desktop == nil {
		return ToolResult{OK: false, Error: "desktop bridge is not configured"}
	}
	capture, _, err := captureDesktop(ctx, env)
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	cropped := desktop.CropNormalized(capture.Image, x, y, width, height)
	if cropped == nil || cropped.Bounds().Dx() <= 0 || cropped.Bounds().Dy() <= 0 {
		return ToolResult{OK: false, Error: "invalid crop region"}
	}
	frame, err := env.Frames.Save(store.FrameMeta{
		WindowID: capture.Window.ID,
		Scale:    capture.Window.DPIScale,
	}, cropped)
	if err != nil {
		return ToolResult{OK: false, Error: fmt.Sprintf("save frame: %v", err)}
	}
	crop := desktop.Rect{X: x, Y: y, Width: width, Height: height}
	frame.Crop = &crop
	if env.State != nil {
		env.State.RecordCrop(frame.ID, crop)
	}
	window := capture.Window
	return ToolResult{
		OK: true,
		Text: fmt.Sprintf(
			"Cropped inspection frame %s (region %d,%d %dx%d). Action coordinates remain normalized 0-1000 relative to the full window; to act in this crop's coordinates, pass target.frame_id=%s with point coordinates normalized to the crop. Call observe for a full view if needed.",
			frame.ID, x, y, width, height, frame.ID,
		),
		Frame:  &frame,
		Window: &window,
	}
}

func validateRegion(rawX, rawY, rawWidth, rawHeight float64) (int, int, int, int, error) {
	if math.IsNaN(rawX) || math.IsInf(rawX, 0) || math.IsNaN(rawY) || math.IsInf(rawY, 0) ||
		math.IsNaN(rawWidth) || math.IsInf(rawWidth, 0) || math.IsNaN(rawHeight) || math.IsInf(rawHeight, 0) {
		return 0, 0, 0, 0, fmt.Errorf("region values must be finite")
	}
	if rawX < 0 || rawX > desktop.MaxNormalizedCoordinate || rawY < 0 || rawY > desktop.MaxNormalizedCoordinate {
		return 0, 0, 0, 0, fmt.Errorf("x and y must be between 0 and %d", desktop.MaxNormalizedCoordinate)
	}
	if rawWidth <= 0 || rawWidth > desktop.MaxNormalizedCoordinate || rawHeight <= 0 || rawHeight > desktop.MaxNormalizedCoordinate {
		return 0, 0, 0, 0, fmt.Errorf("width and height must be between 1 and %d", desktop.MaxNormalizedCoordinate)
	}
	if rawX+rawWidth > desktop.MaxNormalizedCoordinate || rawY+rawHeight > desktop.MaxNormalizedCoordinate {
		return 0, 0, 0, 0, fmt.Errorf("region must stay within normalized 0-%d bounds", desktop.MaxNormalizedCoordinate)
	}
	x := int(math.Round(rawX))
	y := int(math.Round(rawY))
	width := int(math.Round(rawWidth))
	height := int(math.Round(rawHeight))
	if width < 1 || height < 1 || x+width > desktop.MaxNormalizedCoordinate || y+height > desktop.MaxNormalizedCoordinate {
		return 0, 0, 0, 0, fmt.Errorf("invalid normalized region")
	}
	return x, y, width, height, nil
}
