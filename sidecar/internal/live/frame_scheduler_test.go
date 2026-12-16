package live

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type failingBridge struct{}

func (failingBridge) ActiveWindow(context.Context) (desktop.WindowInfo, error) {
	return desktop.WindowInfo{}, errors.New("no window")
}
func (failingBridge) FocusWindow(context.Context, string) error { return nil }
func (failingBridge) Capture(context.Context, desktop.CaptureRequest) (desktop.CaptureResult, error) {
	return desktop.CaptureResult{}, errors.New("capture failed")
}
func (failingBridge) Execute(context.Context, desktop.Action) (desktop.ActionResult, error) {
	return desktop.ActionResult{}, nil
}
func (failingBridge) WaitForChange(context.Context, desktop.WaitRequest) (desktop.ChangeResult, error) {
	return desktop.ChangeResult{}, nil
}

func TestFrameSchedulerCaptureNowUpdatesStateAndSends(t *testing.T) {
	state := tools.NewRunState()
	var mu sync.Mutex
	var sent []ImageFrame
	var events []Event
	scheduler := NewFrameScheduler(
		"live_1",
		VideoConfig{Enabled: true, FPS: 1},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 1},
		desktop.NewMockBridge(),
		state,
		func(_ context.Context, frame ImageFrame) error {
			mu.Lock()
			sent = append(sent, frame)
			mu.Unlock()
			return nil
		},
		func(ev Event) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	)
	if !scheduler.Enabled() {
		t.Fatal("scheduler should be enabled")
	}
	frame, err := scheduler.CaptureNow(context.Background())
	if err != nil {
		t.Fatalf("CaptureNow: %v", err)
	}
	if len(frame.JPEG) == 0 || frame.Width != 320 || frame.Height != 180 || frame.Hash == "" || frame.WindowID != "mock-win" {
		t.Fatalf("unexpected frame: %+v", frame)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 1 || sent[0].Hash != frame.Hash {
		t.Fatalf("unexpected sent frames: %d", len(sent))
	}
	if len(events) != 0 {
		t.Fatalf("unexpected events: %+v", events)
	}
	window, observed := state.Observation()
	if window == nil || window.ID != "mock-win" || observed == nil || observed.WindowID != "mock-win" {
		t.Fatalf("observation not updated: window=%+v frame=%+v", window, observed)
	}
}

func TestFrameSchedulerDedupForceAndDisabled(t *testing.T) {
	state := tools.NewRunState()
	var mu sync.Mutex
	var sent []ImageFrame
	scheduler := NewFrameScheduler(
		"live_1",
		VideoConfig{Enabled: true, FPS: 9},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 2},
		desktop.NewMockBridge(),
		state,
		func(_ context.Context, frame ImageFrame) error {
			mu.Lock()
			sent = append(sent, frame)
			mu.Unlock()
			return nil
		},
		nil,
	)
	if scheduler.interval != 500*time.Millisecond {
		t.Fatalf("interval = %s, want 500ms", scheduler.interval)
	}
	if _, err := scheduler.captureOnce(context.Background(), false, true); err != nil {
		t.Fatalf("first capture: %v", err)
	}
	if _, err := scheduler.captureOnce(context.Background(), false, true); err != nil {
		t.Fatalf("second capture: %v", err)
	}
	mu.Lock()
	firstCount := len(sent)
	mu.Unlock()
	if firstCount != 1 {
		t.Fatalf("duplicate frame should be skipped, sent=%d", firstCount)
	}
	if _, err := scheduler.captureOnce(context.Background(), true, true); err != nil {
		t.Fatalf("forced capture: %v", err)
	}
	mu.Lock()
	if len(sent) != 2 {
		t.Fatalf("forced capture should send again, sent=%d", len(sent))
	}
	mu.Unlock()

	// Video disabled: CaptureNow still updates observation but does not send.
	disabledSent := 0
	disabled := NewFrameScheduler(
		"live_2",
		VideoConfig{Enabled: false, FPS: 1},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 1},
		desktop.NewMockBridge(),
		tools.NewRunState(),
		func(context.Context, ImageFrame) error {
			disabledSent++
			return nil
		},
		nil,
	)
	if disabled.Enabled() {
		t.Fatal("disabled scheduler should not report enabled")
	}
	if _, err := disabled.CaptureNow(context.Background()); err != nil {
		t.Fatalf("disabled CaptureNow: %v", err)
	}
	if disabledSent != 0 {
		t.Fatalf("disabled scheduler sent %d frames", disabledSent)
	}
}

func TestFrameSchedulerDegradeOnce(t *testing.T) {
	var events []Event
	scheduler := NewFrameScheduler(
		"live_1",
		VideoConfig{Enabled: true, FPS: 1},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 1},
		failingBridge{},
		tools.NewRunState(),
		func(context.Context, ImageFrame) error { return nil },
		func(ev Event) { events = append(events, ev) },
	)
	if _, err := scheduler.CaptureNow(context.Background()); err == nil {
		t.Fatal("expected capture error")
	}
	scheduler.degrade(errors.New("boom"))
	scheduler.degrade(errors.New("boom again"))
	if len(events) != 1 {
		t.Fatalf("degrade should emit once, got %d: %+v", len(events), events)
	}
	if events[0].Type != EventError || events[0].Code != ErrorMedia || !events[0].Retryable {
		t.Fatalf("unexpected degrade event: %+v", events[0])
	}
}

func TestFrameSchedulerVideoModeNoneDisabled(t *testing.T) {
	scheduler := NewFrameScheduler(
		"live_1",
		VideoConfig{Enabled: true, FPS: 1},
		Capabilities{VideoMode: VideoModeNone},
		desktop.NewMockBridge(),
		tools.NewRunState(),
		func(context.Context, ImageFrame) error { return nil },
		nil,
	)
	if scheduler.Enabled() {
		t.Fatal("VideoModeNone scheduler must be disabled")
	}
}
