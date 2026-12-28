package live

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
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

// scriptedBridge fails captures according to a script, then succeeds until
// failAll is set. Successful captures delegate to the mock bridge, so every
// frame has the same hash and later captures are deduplicated.
type scriptedBridge struct {
	mock    desktop.Bridge
	mu      sync.Mutex
	script  []bool // true means this capture fails
	calls   int
	failAll atomic.Bool
}

func (b *scriptedBridge) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	return b.mock.ActiveWindow(ctx)
}
func (b *scriptedBridge) FocusWindow(ctx context.Context, id string) error {
	return b.mock.FocusWindow(ctx, id)
}
func (b *scriptedBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	b.mu.Lock()
	fail := b.failAll.Load()
	if b.calls < len(b.script) {
		fail = b.script[b.calls]
	}
	b.calls++
	b.mu.Unlock()
	if fail {
		return desktop.CaptureResult{}, errors.New("capture failed")
	}
	return b.mock.Capture(ctx, req)
}
func (b *scriptedBridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	return b.mock.Execute(ctx, action)
}
func (b *scriptedBridge) WaitForChange(ctx context.Context, req desktop.WaitRequest) (desktop.ChangeResult, error) {
	return b.mock.WaitForChange(ctx, req)
}
func (b *scriptedBridge) callCount() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.calls
}

func TestFrameSchedulerDegradesOnlyAfterConsecutiveFailures(t *testing.T) {
	// Send one frame, then fail twice, succeed (deduplicated), fail twice,
	// succeed (deduplicated): never three failures in a row.
	bridge := &scriptedBridge{
		mock:   desktop.NewMockBridge(),
		script: []bool{false, true, true, false, true, true, false},
	}
	var mu sync.Mutex
	var events []Event
	scheduler := NewFrameScheduler(
		"live_1",
		VideoConfig{Enabled: true, FPS: 10},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 10},
		bridge,
		tools.NewRunState(),
		func(context.Context, ImageFrame) error { return nil },
		func(ev Event) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scheduler.Start(ctx)

	deadline := time.Now().Add(3 * time.Second)
	for bridge.callCount() < len(bridge.script) {
		if time.Now().After(deadline) {
			t.Fatalf("scheduler made %d captures, want at least %d", bridge.callCount(), len(bridge.script))
		}
		time.Sleep(10 * time.Millisecond)
	}
	if scheduler.degraded.Load() {
		t.Fatal("scheduler degraded without three consecutive failures")
	}

	bridge.failAll.Store(true)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(events)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(events) != 1 || events[0].Type != EventError {
		t.Fatalf("expected one degrade event after three consecutive failures, got %+v", events)
	}
}

func TestFrameSchedulerPausesAutomaticFramesButForcedCaptureStillSends(t *testing.T) {
	state := tools.NewRunState()
	var mu sync.Mutex
	var sent []ImageFrame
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
		nil,
	)
	scheduler.SetPaused(true)
	if _, err := scheduler.captureOnce(context.Background(), false, true); err != nil {
		t.Fatalf("paused capture: %v", err)
	}
	mu.Lock()
	if len(sent) != 0 {
		t.Fatalf("paused automatic capture sent %d frames", len(sent))
	}
	mu.Unlock()
	if _, err := scheduler.CaptureNow(context.Background()); err != nil {
		t.Fatalf("forced capture: %v", err)
	}
	mu.Lock()
	if len(sent) != 1 {
		t.Fatalf("forced capture should send one frame, sent=%d", len(sent))
	}
	mu.Unlock()
	scheduler.lastHash = ""
	scheduler.SetPaused(false)
	if _, err := scheduler.captureOnce(context.Background(), false, true); err != nil {
		t.Fatalf("resumed capture: %v", err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(sent) != 2 {
		t.Fatalf("resumed automatic capture should send one frame, sent=%d", len(sent))
	}
}

// noActiveBridge simulates Show Desktop / all windows minimized while
// switchable back to a normal active-window bridge.
type noActiveBridge struct {
	mock     desktop.Bridge
	noActive atomic.Bool
	calls    atomic.Int32
}

func (b *noActiveBridge) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	return b.mock.ActiveWindow(ctx)
}
func (b *noActiveBridge) FocusWindow(ctx context.Context, id string) error {
	return b.mock.FocusWindow(ctx, id)
}
func (b *noActiveBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	b.calls.Add(1)
	if b.noActive.Load() {
		return desktop.CaptureResult{}, fmt.Errorf("capture active window: %w", desktop.ErrNoActiveWindow)
	}
	return b.mock.Capture(ctx, req)
}
func (b *noActiveBridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	return b.mock.Execute(ctx, action)
}
func (b *noActiveBridge) WaitForChange(ctx context.Context, req desktop.WaitRequest) (desktop.ChangeResult, error) {
	return b.mock.WaitForChange(ctx, req)
}

func TestFrameSchedulerRetriesNoActiveWindowWithoutDegrading(t *testing.T) {
	bridge := &noActiveBridge{mock: desktop.NewMockBridge()}
	bridge.noActive.Store(true)
	var mu sync.Mutex
	var events []Event
	sent := 0
	scheduler := NewFrameScheduler(
		"live_1",
		VideoConfig{Enabled: true, FPS: 10},
		Capabilities{VideoMode: VideoModeFrames, MaxFPS: 10},
		bridge,
		tools.NewRunState(),
		func(context.Context, ImageFrame) error {
			mu.Lock()
			sent++
			mu.Unlock()
			return nil
		},
		func(ev Event) {
			mu.Lock()
			events = append(events, ev)
			mu.Unlock()
		},
	)
	if _, err := scheduler.CaptureNow(context.Background()); !errors.Is(err, desktop.ErrNoActiveWindow) {
		t.Fatalf("CaptureNow error = %v, want ErrNoActiveWindow", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	scheduler.Start(ctx)

	deadline := time.Now().Add(2 * time.Second)
	for bridge.calls.Load() < 5 {
		if time.Now().After(deadline) {
			t.Fatalf("scheduler made %d captures, want at least 5", bridge.calls.Load())
		}
		time.Sleep(10 * time.Millisecond)
	}
	if scheduler.degraded.Load() {
		t.Fatal("scheduler degraded while no active window was available")
	}
	mu.Lock()
	nEvents := len(events)
	sentBefore := sent
	mu.Unlock()
	if nEvents != 0 || sentBefore != 0 {
		t.Fatalf("unexpected output while no active window: events=%d sent=%d", nEvents, sentBefore)
	}

	bridge.noActive.Store(false)
	deadline = time.Now().Add(2 * time.Second)
	for {
		mu.Lock()
		n := sent
		mu.Unlock()
		if n > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("scheduler did not resume after an active window returned")
		}
		time.Sleep(10 * time.Millisecond)
	}
	if scheduler.degraded.Load() {
		t.Fatal("scheduler should recover after no-active-window state")
	}
}
