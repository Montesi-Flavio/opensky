package desktop

import (
	"context"
	"image"
	"image/color"
)

const (
	mockWindowID    = "mock-win"
	mockWindowName  = "Mock Window"
	mockImageWidth  = 320
	mockImageHeight = 180
)

// MockBridge is a deterministic in-memory desktop used for tests and mock mode.
type MockBridge struct{}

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
