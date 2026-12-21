package tools

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"strings"
	"sync"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

type schedulerRaceBridge struct {
	desktop.Bridge
	state *RunState
	mu    sync.Mutex
	post  bool
}

func solidCaptureImage(width, height int, c color.RGBA) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for y := 0; y < height; y++ {
		for x := 0; x < width; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

// Execute simulates the frame scheduler recording a post-action observation
// into shared RunState before the tool's own post-action capture runs.
func (b *schedulerRaceBridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	result, err := b.Bridge.Execute(ctx, action)
	if err != nil || !result.OK {
		return result, err
	}
	window, err := b.Bridge.ActiveWindow(ctx)
	if err != nil {
		return result, err
	}
	img := solidCaptureImage(320, 180, color.RGBA{R: 255, G: 255, B: 255, A: 255})
	thumb := desktop.ThumbnailFromImage(img)
	frame := desktop.Frame{WindowID: window.ID, MimeType: "image/jpeg", Width: 320, Height: 180}
	b.state.RecordObservation(&window, &frame, &thumb, nil)
	b.mu.Lock()
	b.post = true
	b.mu.Unlock()
	return result, nil
}

func (b *schedulerRaceBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	b.mu.Lock()
	post := b.post
	b.mu.Unlock()
	if !post {
		return b.Bridge.Capture(ctx, req)
	}
	window, err := b.Bridge.ActiveWindow(ctx)
	if err != nil {
		return desktop.CaptureResult{}, err
	}
	if req.WindowID != "" {
		window.ID = req.WindowID
	}
	return desktop.CaptureResult{
		Window: window,
		Image:  solidCaptureImage(320, 180, color.RGBA{R: 255, G: 255, B: 255, A: 255}),
	}, nil
}

func TestActionDiffUsesPreActionBaselineDuringSchedulerRace(t *testing.T) {
	mock := desktop.NewMockBridge()
	env := newTestEnv(t, mock)
	observe := ObserveTool{}.Execute(context.Background(), model.ToolCall{
		Name:  "observe",
		Input: json.RawMessage(`{}`),
	}, env)
	if !observe.OK {
		t.Fatalf("initial observe failed: %s", observe.Error)
	}
	env.Desktop = &schedulerRaceBridge{Bridge: mock, state: env.State}
	result := TypeTool{}.Execute(context.Background(), model.ToolCall{
		Name:  "type",
		Input: json.RawMessage(`{"text":"长沙"}`),
	}, env)
	if !result.OK {
		t.Fatalf("type failed: %s", result.Error)
	}
	if result.Changed == nil || !*result.Changed {
		t.Fatalf("post-action diff must use pre-action baseline: changed=%v text=%q", result.Changed, result.Text)
	}
	if strings.Contains(result.Text, "No visible change detected.") {
		t.Fatalf("changed action reported no visible change: %q", result.Text)
	}
}
