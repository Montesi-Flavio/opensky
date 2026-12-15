package tools

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

type changingBridge struct {
	*desktop.MockBridge
	mu    sync.Mutex
	calls int
}

func (b *changingBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	b.mu.Lock()
	call := b.calls
	b.calls++
	b.mu.Unlock()

	result, err := b.MockBridge.Capture(ctx, req)
	if err != nil {
		return desktop.CaptureResult{}, err
	}
	if call >= 1 {
		img := image.NewRGBA(image.Rect(0, 0, 320, 180))
		for y := 0; y < 180; y++ {
			for x := 0; x < 320; x++ {
				img.SetRGBA(x, y, color.RGBA{R: 255, G: 255, B: 255, A: 255})
			}
		}
		result.Image = img
	}
	return result, nil
}

func TestWaitForChangeDetectsChange(t *testing.T) {
	bridge := &changingBridge{MockBridge: desktop.NewMockBridge()}
	env := newTestEnv(t, bridge)
	ctx := context.Background()

	baseline := (ObserveTool{}).Execute(ctx, model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env)
	if !baseline.OK || baseline.Frame == nil || baseline.Frame.ID != "f_1" {
		t.Fatalf("baseline observe failed: %+v", baseline)
	}

	result := (WaitForChangeTool{}).Execute(ctx, model.ToolCall{
		Name:  "wait_for_change",
		Input: json.RawMessage(`{"timeout_ms":1000}`),
	}, env)
	if !result.OK {
		t.Fatalf("wait_for_change failed: %s", result.Error)
	}
	if result.Frame == nil || result.Frame.ID != "f_2" {
		t.Fatalf("unexpected changed frame: %+v", result.Frame)
	}
	if result.Changed == nil || !*result.Changed {
		t.Fatalf("expected changed=true, got %+v", result.Changed)
	}
	if !strings.Contains(result.Text, "Screen changed") || !strings.Contains(result.Text, "f_2") {
		t.Fatalf("unexpected wait text: %q", result.Text)
	}
	if _, err := os.Stat(result.Frame.Path); err != nil {
		t.Fatalf("changed frame file missing: %v", err)
	}
	_, stateFrame := env.State.Observation()
	if stateFrame == nil || stateFrame.ID != "f_2" {
		t.Fatalf("state frame = %+v, want f_2", stateFrame)
	}
}

func TestWaitForChangeTimeout(t *testing.T) {
	env := newTestEnv(t, desktop.NewMockBridge())
	ctx := context.Background()
	baseline := (ObserveTool{}).Execute(ctx, model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env)
	if !baseline.OK {
		t.Fatalf("baseline observe failed: %s", baseline.Error)
	}

	result := (WaitForChangeTool{}).Execute(ctx, model.ToolCall{
		Name:  "wait_for_change",
		Input: json.RawMessage(`{"timeout_ms":100}`),
	}, env)
	if !result.OK {
		t.Fatalf("wait_for_change failed: %s", result.Error)
	}
	if result.Frame != nil {
		t.Fatalf("timeout should not return a frame: %+v", result.Frame)
	}
	if result.Changed == nil || *result.Changed {
		t.Fatalf("expected changed=false, got %+v", result.Changed)
	}
	if result.Text != "No visible change detected within 100ms." {
		t.Fatalf("unexpected timeout text: %q", result.Text)
	}
	_, stateFrame := env.State.Observation()
	if stateFrame == nil || stateFrame.ID != "f_1" {
		t.Fatalf("state frame changed on timeout: %+v", stateFrame)
	}
}

func TestWaitForChangeValidation(t *testing.T) {
	env := newTestEnv(t, desktop.NewMockBridge())
	ctx := context.Background()

	cases := []string{
		`{"timeout_ms":50}`,
		`{"timeout_ms":40000}`,
		`{"threshold":0.0001}`,
		`{"threshold":0.5}`,
		`not-json`,
	}
	for _, input := range cases {
		result := (WaitForChangeTool{}).Execute(ctx, model.ToolCall{
			Name:  "wait_for_change",
			Input: json.RawMessage(input),
		}, env)
		if result.OK || result.Error == "" {
			t.Errorf("input %s: expected validation error, got %+v", input, result)
		}
	}
	if env.State.Thumbnail() != nil {
		t.Fatal("invalid inputs should not capture a baseline")
	}
}
