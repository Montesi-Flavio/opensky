package desktop

import (
	"context"
	"errors"
	"image"
	"time"
)

var ErrUnsupportedPlatform = errors.New("desktop bridge is not supported on this platform")

type Rect struct {
	X      int `json:"x,omitempty"`
	Y      int `json:"y,omitempty"`
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

type WindowInfo struct {
	ID          string  `json:"id"`
	Title       string  `json:"title,omitempty"`
	ProcessID   uint32  `json:"processId,omitempty"`
	ProcessName string  `json:"processName,omitempty"`
	Rect        Rect    `json:"rect"`
	DPIScale    float64 `json:"dpiScale,omitempty"`
}

type CaptureRequest struct {
	WindowID string `json:"windowId,omitempty"`
}

type CaptureResult struct {
	Window WindowInfo  `json:"window"`
	Image  image.Image `json:"-"`
}

type Frame struct {
	ID       string  `json:"id"`
	WindowID string  `json:"windowId,omitempty"`
	Path     string  `json:"path,omitempty"`
	MimeType string  `json:"mimeType,omitempty"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	Scale    float64 `json:"scale,omitempty"`
	Hash     string  `json:"hash,omitempty"`
}

// ObservationSnapshot is the immutable screen state a tool call or verifier
// check refers to. Thumbnail is kept in memory for fast diff checks.
type ObservationSnapshot struct {
	Window     WindowInfo `json:"window"`
	Frame      Frame      `json:"frame"`
	Thumbnail  Thumbnail  `json:"-"`
	CapturedAt time.Time  `json:"capturedAt"`
	Revision   uint64     `json:"revision,omitempty"`
}

type Action struct {
	Type       string   `json:"type"`
	WindowID   string   `json:"windowId,omitempty"`
	NormX      int      `json:"normX,omitempty"`
	NormY      int      `json:"normY,omitempty"`
	ToNormX    int      `json:"toNormX,omitempty"`
	ToNormY    int      `json:"toNormY,omitempty"`
	Button     string   `json:"button,omitempty"`
	Count      int      `json:"count,omitempty"`
	Text       string   `json:"text,omitempty"`
	Keys       []string `json:"keys,omitempty"`
	Direction  string   `json:"direction,omitempty"`
	Amount     int      `json:"amount,omitempty"`
	DurationMs int      `json:"durationMs,omitempty"`
	GlideMs    int      `json:"glideMs,omitempty"`
	Args       []string `json:"args,omitempty"`
}

type ActionResult struct {
	OK      bool   `json:"ok"`
	Message string `json:"message,omitempty"`
}

type WaitRequest struct {
	WindowID  string `json:"windowId,omitempty"`
	TimeoutMs int    `json:"timeoutMs,omitempty"`
}

type ChangeResult struct {
	Changed bool   `json:"changed"`
	Frame   *Frame `json:"frame,omitempty"`
}

// CursorLocator is optionally implemented by platform bridges that can
// report the current system cursor position in physical screen pixels.
type CursorLocator interface {
	CursorPosition(ctx context.Context) (x int, y int, ok bool)
}

// Bridge is the boundary between the harness and the real desktop.
// Capture returns pixels plus the captured window metadata; FrameStore owns
// frame IDs, scaling, hashing, and file persistence.
type Bridge interface {
	ActiveWindow(ctx context.Context) (WindowInfo, error)
	FocusWindow(ctx context.Context, windowID string) error
	Capture(ctx context.Context, req CaptureRequest) (CaptureResult, error)
	Execute(ctx context.Context, action Action) (ActionResult, error)
	WaitForChange(ctx context.Context, req WaitRequest) (ChangeResult, error)
}
