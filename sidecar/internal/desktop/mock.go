package desktop

import (
	"context"
	"image"
	"image/color"
	"sync"
)

const (
	mockWindowID    = "mock-win"
	mockWindowName  = "Mock Window"
	mockImageWidth  = 320
	mockImageHeight = 180
)

// MockBridge is a deterministic in-memory desktop used for tests and mock mode.
type MockBridge struct {
	mu      sync.Mutex
	actions []Action
}

func NewMockBridge() *MockBridge {
	return &MockBridge{}
}

func mockWindow() WindowInfo {
	return WindowInfo{
		ID:          mockWindowID,
		Title:       mockWindowName,
		ProcessID:   4242,
		ProcessName: "mock-app.exe",
		Rect: Rect{
			X:      0,
			Y:      0,
			Width:  mockImageWidth,
			Height: mockImageHeight,
		},
		DPIScale: 1,
	}
}

func mockImage() image.Image {
	img := image.NewRGBA(image.Rect(0, 0, mockImageWidth, mockImageHeight))
	for y := 0; y < mockImageHeight; y++ {
		for x := 0; x < mockImageWidth; x++ {
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(x % 256),
				G: uint8(y % 256),
				B: 160,
				A: 255,
			})
		}
	}
	return img
}

func (b *MockBridge) ActiveWindow(ctx context.Context) (WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return WindowInfo{}, err
	}
	return mockWindow(), nil
}

func (b *MockBridge) FocusWindow(ctx context.Context, _ string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	return nil
}

func (b *MockBridge) Capture(ctx context.Context, req CaptureRequest) (CaptureResult, error) {
	if err := ctx.Err(); err != nil {
		return CaptureResult{}, err
	}
	window := mockWindow()
	if req.WindowID != "" {
		window.ID = req.WindowID
	}
	return CaptureResult{
		Window: window,
		Image:  mockImage(),
	}, nil
}

func (b *MockBridge) Execute(ctx context.Context, action Action) (ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return ActionResult{}, err
	}
	b.mu.Lock()
	b.actions = append(b.actions, cloneAction(action))
	b.mu.Unlock()
	return ActionResult{OK: true, Message: "mock action executed"}, nil
}

func (b *MockBridge) Actions() []Action {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]Action, len(b.actions))
	for i, action := range b.actions {
		out[i] = cloneAction(action)
	}
	return out
}

func cloneAction(action Action) Action {
	if action.Keys != nil {
		action.Keys = append([]string(nil), action.Keys...)
	}
	if action.Args != nil {
		action.Args = append([]string(nil), action.Args...)
	}
	return action
}

func (b *MockBridge) WaitForChange(ctx context.Context, _ WaitRequest) (ChangeResult, error) {
	if err := ctx.Err(); err != nil {
		return ChangeResult{}, err
	}
	return ChangeResult{Changed: false}, nil
}

// ListElements implements ElementInspector with a small deterministic tree.
func (b *MockBridge) ListElements(ctx context.Context, window WindowInfo, limit int) ([]Element, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 {
		limit = 150
	}
	base := window.Rect
	if base.Width <= 0 || base.Height <= 0 {
		base = mockWindow().Rect
	}
	elements := []Element{
		{
			Role: "textfield", Name: "Search", Rect: Rect{X: base.X + 12, Y: base.Y + 24, Width: 150, Height: 28},
			Enabled: true, Source: "mock",
		},
		{
			Role: "button", Name: "Save", Rect: Rect{X: base.X + 172, Y: base.Y + 24, Width: 56, Height: 28},
			Enabled: true, Source: "mock",
		},
		{
			Role: "button", Name: "Cancel", Rect: Rect{X: base.X + 236, Y: base.Y + 24, Width: 56, Height: 28},
			Enabled: true, Source: "mock",
		},
	}
	if limit < len(elements) {
		elements = elements[:limit]
	}
	return elements, nil
}

// ListWindows implements WindowLister for tests.
func (b *MockBridge) ListWindows(ctx context.Context) ([]WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	return []WindowInfo{mockWindow()}, nil
}
