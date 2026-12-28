package desktop

import (
	"context"
	"errors"
	"image"
	"time"
)

// ErrNoAppWindow: the desktop, the taskbar or another shell surface is in front,
// so there is no window to look at or act in. The text is what the model reads.
var ErrNoAppWindow = errors.New("no application window is in front, only the desktop or the taskbar; open the application with open_app, or bring a window to the front with focus_window")

var ErrUnsupportedPlatform = errors.New("desktop bridge is not supported on this platform")

// ErrNoActiveWindow indicates that there is currently no usable application
// window to capture, for example after Show Desktop or while all windows are
// minimized. Capture loops should retry instead of degrading the pipeline.
var ErrNoActiveWindow = errors.New("desktop: no active application window")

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
	// Crop records the normalized 0-1000 region of the active window that this
	// frame shows. It is set for observe_region inspection frames only.
	Crop *Rect `json:"crop,omitempty"`
}

// ObservationSnapshot is the immutable screen state a tool call or verifier
// check refers to. Thumbnail is kept in memory for fast diff checks; Image is
// the full captured frame (when available) for target-local verification.
type ObservationSnapshot struct {
	Window     WindowInfo  `json:"window"`
	Frame      Frame       `json:"frame"`
	Thumbnail  Thumbnail   `json:"-"`
	Image      image.Image `json:"-"`
	CapturedAt time.Time   `json:"capturedAt"`
	Revision   uint64      `json:"revision,omitempty"`
}

// Element is one accessibility element from the active window's control tree.
// Rect uses desktop screen pixels (the same coordinate space as WindowInfo.Rect
// and Target.bounds).
type Element struct {
	ID          string `json:"id"`
	Role        string `json:"role"`
	Name        string `json:"name,omitempty"`
	Value       string `json:"value,omitempty"`
	Description string `json:"description,omitempty"`
	Identifier  string `json:"identifier,omitempty"`
	Rect        Rect   `json:"rect"`
	Enabled     bool   `json:"enabled"`
	Focused     bool   `json:"focused,omitempty"`
	Layer       string `json:"layer,omitempty"`
	Sensitive   bool   `json:"sensitive,omitempty"`
	Source      string `json:"source,omitempty"`
}

// ElementInspector is optionally implemented by platform bridges that can read
// the active window's accessibility tree.
type ElementInspector interface {
	ListElements(ctx context.Context, window WindowInfo, limit int) ([]Element, error)
}

// FocusedText is the text of the control with the keyboard focus.
type FocusedText struct {
	Role string
	Rect Rect
	// Text is the text right before the caret, or the control's whole value
	// when it does not expose a caret. It is always empty for Sensitive ones.
	Text string
	// Sensitive marks a password or other protected control.
	Sensitive bool
}

// FocusedTextReader is optionally implemented by platform bridges that can read
// back the focused control of window, to check typed text. maxChars bounds how
// much text is read before the caret.
type FocusedTextReader interface {
	ReadFocusedText(ctx context.Context, window WindowInfo, maxChars int) (FocusedText, error)
}

// ErrNoDrawingSheet: the window has no drawing sheet that can be found.
var ErrNoDrawingSheet = errors.New("no drawing sheet in this window")

// DrawingSheet is the visible part of the sheet of a paint app, in screen pixels.
type DrawingSheet struct {
	Rect Rect
	// Freehand: the brush or the pencil is the current tool.
	Freehand bool
	// Brush is the button that picks the brush, empty when it is not shown.
	Brush Rect
}

// SheetLocator is optionally implemented by platform bridges that can tell
// where the drawing sheet of a paint app is.
type SheetLocator interface {
	FindDrawingSheet(ctx context.Context, window WindowInfo) (DrawingSheet, error)
}

// WindowLister is optionally implemented by platform bridges that can enumerate
// top-level application windows.
type WindowLister interface {
	ListWindows(ctx context.Context) ([]WindowInfo, error)
}

// InstalledApp is an application the user can start.
type InstalledApp struct {
	Name string // as the user sees it
	// Launch is what an open_app action's Text starts it with.
	Launch string
}

// AppDirectory is optionally implemented by platform bridges that know the
// installed applications and which windows belong to them.
type AppDirectory interface {
	ListApps(ctx context.Context) ([]InstalledApp, error)
	// AppWindows lists app's main windows front to back, minimized ones
	// included (their Rect is empty).
	AppWindows(ctx context.Context, app InstalledApp) ([]WindowInfo, error)
}

type Action struct {
	Type     string `json:"type"`
	WindowID string `json:"windowId,omitempty"`
	NormX    int    `json:"normX,omitempty"`
	NormY    int    `json:"normY,omitempty"`
	ToNormX  int    `json:"toNormX,omitempty"`
	ToNormY  int    `json:"toNormY,omitempty"`
	// Path holds a drag's waypoints between (NormX, NormY) and (ToNormX,
	// ToNormY), in the same normalized window coordinates. With waypoints the
	// drag follows the polyline at constant speed (strokes in drawing apps).
	Path []NormPoint `json:"path,omitempty"`
	// Pixels, when set, is the whole route of a drag in native screen points. It
	// is followed instead of the normalized points above, whose steps are more
	// than a pixel apart in a large window.
	Pixels     []ScreenPoint `json:"-"`
	Button     string        `json:"button,omitempty"`
	Count      int           `json:"count,omitempty"`
	Text       string        `json:"text,omitempty"`
	Keys       []string      `json:"keys,omitempty"`
	Direction  string        `json:"direction,omitempty"`
	Amount     int           `json:"amount,omitempty"`
	DurationMs int           `json:"durationMs,omitempty"`
	GlideMs    int           `json:"glideMs,omitempty"`
	Args       []string      `json:"args,omitempty"`
	// NameLookup distinguishes open_app by display/app name from an executable path.
	NameLookup bool `json:"nameLookup,omitempty"`
}

// NormPoint is a normalized 0-1000 point in the active window.
type NormPoint struct {
	X int `json:"x"`
	Y int `json:"y"`
}

// DragScreenPath maps a drag action's start, waypoints and end to native
// screen points with toScreen, unless the action has them already.
func DragScreenPath(action Action, toScreen func(normX, normY int) (int, int)) []ScreenPoint {
	if len(action.Pixels) > 0 {
		return action.Pixels
	}
	points := make([]ScreenPoint, 0, len(action.Path)+2)
	add := func(normX, normY int) {
		x, y := toScreen(normX, normY)
		points = append(points, ScreenPoint{X: x, Y: y})
	}
	add(action.NormX, action.NormY)
	for _, point := range action.Path {
		add(point.X, point.Y)
	}
	add(action.ToNormX, action.ToNormY)
	return points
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
