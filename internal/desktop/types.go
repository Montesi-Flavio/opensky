package desktop

import "context"

type Rect struct {
	X      int `json:"x,omitempty"`
	Y      int `json:"y,omitempty"`
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

type WindowInfo struct {
	ID       string  `json:"id"`
	Title    string  `json:"title,omitempty"`
	Rect     Rect    `json:"rect"`
	DPIScale float64 `json:"dpiScale,omitempty"`
}

type CaptureRequest struct {
	WindowID string `json:"windowId,omitempty"`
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

type Action struct {
	Type string `json:"type"`
	X    int    `json:"x,omitempty"`
	Y    int    `json:"y,omitempty"`
	Text string `json:"text,omitempty"`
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

// Bridge is the boundary between the harness and the real desktop.
// Phase 0A provides only a deterministic mock implementation.
type Bridge interface {
	ActiveWindow(ctx context.Context) (WindowInfo, error)
	Capture(ctx context.Context, req CaptureRequest) (Frame, error)
	Execute(ctx context.Context, action Action) (ActionResult, error)
	WaitForChange(ctx context.Context, req WaitRequest) (ChangeResult, error)
}
