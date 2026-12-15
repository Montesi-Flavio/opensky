package desktop

import (
	"context"
	"fmt"
	"sync"
)

// MockBridge is a deterministic in-memory desktop used by Phase 0A.
type MockBridge struct {
	mu     sync.Mutex
	frames int
}

func NewMockBridge() *MockBridge {
	return &MockBridge{}
}

func (b *MockBridge) ActiveWindow(ctx context.Context) (WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return WindowInfo{}, err
	}
	return WindowInfo{
		ID:       "mock-win",
		Title:    "Mock Window",
		Rect:     Rect{X: 0, Y: 0, Width: 1280, Height: 720},
		DPIScale: 1,
	}, nil
}

func (b *MockBridge) Capture(ctx context.Context, req CaptureRequest) (Frame, error) {
	if err := ctx.Err(); err != nil {
		return Frame{}, err
	}
	b.mu.Lock()
	b.frames++
	id := fmt.Sprintf("f_%d", b.frames)
	b.mu.Unlock()

	windowID := req.WindowID
	if windowID == "" {
		windowID = "mock-win"
	}
	return Frame{
		ID:       id,
		WindowID: windowID,
		Path:     "mock://" + id,
		MimeType: "image/jpeg",
		Width:    1280,
		Height:   720,
		Scale:    1,
		Hash:     "mock-hash-" + id,
	}, nil
}

func (b *MockBridge) Execute(ctx context.Context, _ Action) (ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return ActionResult{}, err
	}
	return ActionResult{OK: true, Message: "mock action executed"}, nil
}

func (b *MockBridge) WaitForChange(ctx context.Context, _ WaitRequest) (ChangeResult, error) {
	if err := ctx.Err(); err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{Changed: false}, nil
}
