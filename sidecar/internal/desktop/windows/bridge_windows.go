//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"image"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	dwmwaExtendedFrameBounds = 9
	dwmwaCloaked             = 14
	gwHwndNext               = 2
	srcCopy                  = 0x00CC0020
	pwRenderFullContent      = 0x00000002
	hgdiErrorHandle          = ^uintptr(0)
	processQueryLimitedInfo  = 0x1000
	defaultWaitTimeoutMs     = 3000
	waitPollInterval         = 250 * time.Millisecond
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	gdi32    = syscall.NewLazyDLL("gdi32.dll")
	dwmapi   = syscall.NewLazyDLL("dwmapi.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procGetForegroundWindow        = user32.NewProc("GetForegroundWindow")
	procGetCursorPos               = user32.NewProc("GetCursorPos")
	procGetTopWindow               = user32.NewProc("GetTopWindow")
	procGetWindow                  = user32.NewProc("GetWindow")
	procGetClassNameW              = user32.NewProc("GetClassNameW")
	procSetForegroundWindow        = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop           = user32.NewProc("BringWindowToTop")
	procShowWindow                 = user32.NewProc("ShowWindow")
	procAttachThreadInput          = user32.NewProc("AttachThreadInput")
	procGetCurrentThreadId         = kernel32.NewProc("GetCurrentThreadId")
	procIsWindowVisible            = user32.NewProc("IsWindowVisible")
	procIsIconic                   = user32.NewProc("IsIconic")
	procGetWindowTextLengthW       = user32.NewProc("GetWindowTextLengthW")
	procGetWindowTextW             = user32.NewProc("GetWindowTextW")
	procGetWindowRect              = user32.NewProc("GetWindowRect")
	procGetWindowThreadProcessId   = user32.NewProc("GetWindowThreadProcessId")
	procGetDpiForWindow            = user32.NewProc("GetDpiForWindow")
	procGetDC                      = user32.NewProc("GetDC")
	procReleaseDC                  = user32.NewProc("ReleaseDC")
	procDwmGetWindowAttribute      = dwmapi.NewProc("DwmGetWindowAttribute")
	procCreateCompatibleDC         = gdi32.NewProc("CreateCompatibleDC")
	procCreateDIBSection           = gdi32.NewProc("CreateDIBSection")
	procGdiFlush                   = gdi32.NewProc("GdiFlush")
	procSelectObject               = gdi32.NewProc("SelectObject")
	procPrintWindow                = user32.NewProc("PrintWindow")
	procBitBlt                     = gdi32.NewProc("BitBlt")
	procDeleteObject               = gdi32.NewProc("DeleteObject")
	procDeleteDC                   = gdi32.NewProc("DeleteDC")
	procOpenProcess                = kernel32.NewProc("OpenProcess")
	procQueryFullProcessImageNameW = kernel32.NewProc("QueryFullProcessImageNameW")
	procCloseHandle                = kernel32.NewProc("CloseHandle")
)

type Bridge struct{}

var (
	dpiOnce sync.Once
	dpiErr  error
)

func New() (desktop.Bridge, error) {
	if err := ensureDPIAwareness(); err != nil {
		return nil, err
	}
	return &Bridge{}, nil
}

func ensureDPIAwareness() error {
	dpiOnce.Do(func() {
		setContext := user32.NewProc("SetProcessDpiAwarenessContext")
		if setContext.Find() == nil {
			// DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2 is -4.
			const perMonitorAwareV2 = ^uintptr(3)
			ok, _, err := setContext.Call(perMonitorAwareV2)
			if ok != 0 {
				return
			}
			if errors.Is(err, syscall.Errno(5)) { // ERROR_ACCESS_DENIED: awareness already set.
				return
			}
			if fallback, fallbackErr := setProcessDPIAware(); fallbackErr == nil && fallback {
				return
			}
			dpiErr = fmt.Errorf("SetProcessDpiAwarenessContext: %w", err)
			return
		}
		ok, err := setProcessDPIAware()
		if err != nil {
			dpiErr = fmt.Errorf("SetProcessDPIAware: %w", err)
			return
		}
		if !ok {
			dpiErr = errors.New("enable DPI awareness failed")
		}
	})
	return dpiErr
}

func setProcessDPIAware() (bool, error) {
	proc := user32.NewProc("SetProcessDPIAware")
	if err := proc.Find(); err != nil {
		return false, err
	}
	ok, _, err := proc.Call()
	if ok == 0 {
		if err == nil {
			err = errors.New("call returned 0")
		}
		return false, err
	}
	return true, nil
}

func (b *Bridge) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	_, info, err := b.activeWindow(ctx)
	return info, err
}

type screenPoint struct {
	X int32
	Y int32
}

func rawCursorPosition() (int, int, bool) {
	var point screenPoint
	ok, _, _ := procGetCursorPos.Call(uintptr(unsafe.Pointer(&point)))
	if ok == 0 {
		return 0, 0, false
	}
	return int(point.X), int(point.Y), true
}

// CursorPosition reports the current system cursor position in physical
// screen pixels. It is optional (desktop.CursorLocator) and used only to give
// the overlay a matching cursor start point for its glide animation.
func (b *Bridge) CursorPosition(ctx context.Context) (int, int, bool) {
	if ctx != nil && ctx.Err() != nil {
		return 0, 0, false
	}
	return rawCursorPosition()
}

// activeWindow returns the foreground window, or recovers to the topmost
// visible application window when the foreground handle is hidden, invalid or
// otherwise unusable. A hidden foreground can remain after focus hand-off
// between the Dive Bar, a minimized window and the target application.
func (b *Bridge) activeWindow(ctx context.Context) (uintptr, desktop.WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return 0, desktop.WindowInfo{}, err
	}
	foreground, _, _ := procGetForegroundWindow.Call()
	if foreground == 0 {
		return 0, desktop.WindowInfo{}, desktop.ErrNoActiveWindow
	}
	if isShellWindowClass(windowClassName(foreground)) {
		return 0, desktop.WindowInfo{}, desktop.ErrNoAppWindow
	}
	info, err := windowInfoFromHandle(foreground)
	if err == nil && !isWindowCloaked(foreground) && !appProcesses.contains(info.ProcessID) {
		return foreground, info, nil
	}
	foregroundErr := err
	if foregroundErr == nil {
		foregroundErr = errors.New("desktop: foreground window is not a usable application window")
	}
	// Recover focus only from a real hidden, cloaked or own-process window
	// (for example after the Dive Bar took focus). Never call
	// SetForegroundWindow for shell surfaces such as the Alt+Tab switcher,
	// Start menu, taskbar or Task View: polling must stay read-only there or
	// it cancels the user's window switch.
	if fallback, fallbackInfo, ok := findFallbackWindow(appProcesses); ok {
		if err := focusWindowHandle(fallback); err != nil {
			return 0, desktop.WindowInfo{}, err
		}
		return fallback, fallbackInfo, nil
	}
	return 0, desktop.WindowInfo{}, fmt.Errorf("%w: %v", desktop.ErrNoActiveWindow, foregroundErr)
}

func isShellWindowClass(className string) bool {
	switch strings.ToLower(strings.TrimSpace(className)) {
	case "shell_traywnd", "shell_secondarytraywnd", "progman", "workerw",
		"tasklistthumbnailwnd", "tasklistoverlaywnd", "foregroundstaging",
		"taskswitcherwnd", "taskswitcheroverlaywnd", "multitaskingviewframe",
		"xamlexplorerhostislandwindow", "#32771":
		return true
	default:
		return false
	}
}

func windowClassName(hwnd uintptr) string {
	buf := make([]uint16, 256)
	copied, _, _ := procGetClassNameW.Call(
		hwnd,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if copied == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:int(copied)])
}

func isWindowCloaked(hwnd uintptr) bool {
	var cloaked uint32
	result, _, _ := procDwmGetWindowAttribute.Call(
		hwnd,
		uintptr(dwmwaCloaked),
		uintptr(unsafe.Pointer(&cloaked)),
		uintptr(unsafe.Sizeof(cloaked)),
	)
	return result == 0 && cloaked != 0
}

func usableFallbackWindow(hwnd uintptr, own *ownProcesses) (desktop.WindowInfo, bool) {
	info, err := windowInfoFromHandle(hwnd)
	if err != nil || isWindowCloaked(hwnd) || isShellWindowClass(windowClassName(hwnd)) {
		return desktop.WindowInfo{}, false
	}
	if own.contains(info.ProcessID) {
		return desktop.WindowInfo{}, false
	}
	if strings.TrimSpace(info.Title) == "" || info.Rect.Width < 160 || info.Rect.Height < 90 {
		return desktop.WindowInfo{}, false
	}
	return info, true
}

func findFallbackWindow(own *ownProcesses) (uintptr, desktop.WindowInfo, bool) {
	hwnd, _, _ := procGetTopWindow.Call(0)
	for hwnd != 0 {
		next, _, _ := procGetWindow.Call(hwnd, gwHwndNext)
		if info, ok := usableFallbackWindow(hwnd, own); ok {
			return hwnd, info, true
		}
		hwnd = next
	}
	return 0, desktop.WindowInfo{}, false
}

func focusWindowHandle(hwnd uintptr) error {
	// GetCurrentThreadId/AttachThreadInput and the focus calls are a real
	// thread-affine Win32 sequence; Go may move the goroutine between OS
	// threads at every syscall unless it is pinned.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
		return errors.New("desktop: target window is not visible")
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		procShowWindow.Call(hwnd, 9) // SW_RESTORE
	}
	currentThread, _, _ := procGetCurrentThreadId.Call()
	foreground, _, _ := procGetForegroundWindow.Call()
	attached := make([]uintptr, 0, 2)
	attach := func(target uintptr) {
		if target == 0 {
			return
		}
		thread, _, _ := procGetWindowThreadProcessId.Call(target, 0)
		if thread == 0 || thread == currentThread {
			return
		}
		if ok, _, _ := procAttachThreadInput.Call(currentThread, thread, 1); ok != 0 {
			attached = append(attached, thread)
		}
	}
	if foreground != 0 {
		attach(foreground)
	}
	attach(hwnd)
	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
	for _, thread := range attached {
		procAttachThreadInput.Call(currentThread, thread, 0)
	}
	return nil
}

func (b *Bridge) FocusWindow(ctx context.Context, windowID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	hwnd, err := parseWindowID(windowID)
	if err != nil {
		return err
	}
	return focusWindowHandle(hwnd)
}

func (b *Bridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	if err := ctx.Err(); err != nil {
		return desktop.CaptureResult{}, err
	}

	var hwnd uintptr
	var info desktop.WindowInfo
	if strings.TrimSpace(req.WindowID) != "" {
		parsed, err := parseWindowID(req.WindowID)
		if err != nil {
			return desktop.CaptureResult{}, err
		}
		hwnd = parsed
		info, err = windowInfoFromHandle(hwnd)
		if err != nil {
			return desktop.CaptureResult{}, err
		}
	} else {
		var err error
		hwnd, info, err = b.activeWindow(ctx)
		if err != nil {
			return desktop.CaptureResult{}, err
		}
	}

	img, err := captureWindow(hwnd, info.Rect)
	if err != nil {
		return desktop.CaptureResult{}, err
	}
	return desktop.CaptureResult{Window: info, Image: img}, nil
}

func (b *Bridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return desktop.ActionResult{}, err
	}
	return executeAction(ctx, action)
}

// WaitForChange polls captures of the requested window (the active window
// when WindowID is empty) until the thumbnail diff reports a visible change
// or the timeout elapses. The returned Frame is left nil: frame persistence
// and IDs are owned by the store layer, not the bridge.
func (b *Bridge) WaitForChange(ctx context.Context, req desktop.WaitRequest) (desktop.ChangeResult, error) {
	if err := ctx.Err(); err != nil {
		return desktop.ChangeResult{}, err
	}

	changed, err := pollForChange(ctx, func(ctx context.Context) (image.Image, error) {
		capture, err := b.Capture(ctx, desktop.CaptureRequest{WindowID: req.WindowID})
		if err != nil {
			return nil, err
		}
		return capture.Image, nil
	}, waitTimeout(req.TimeoutMs), waitPollInterval)
	if err != nil {
		return desktop.ChangeResult{}, err
	}
	return desktop.ChangeResult{Changed: changed}, nil
}

// waitTimeout converts a requested timeout in milliseconds to a duration,
// falling back to the default when the requested value is non-positive.
func waitTimeout(timeoutMs int) time.Duration {
	if timeoutMs <= 0 {
		return defaultWaitTimeoutMs * time.Millisecond
	}
	return time.Duration(timeoutMs) * time.Millisecond
}

// pollForChange captures a baseline frame via capture, then polls capture
// every interval (clamped to the remaining time) until a capture's thumbnail
// differs visibly from the baseline or timeout elapses. It returns true on
// the first visible change and false when the timeout elapses without one.
// Capture errors and context cancellation are propagated unchanged.
func pollForChange(ctx context.Context, capture func(context.Context) (image.Image, error), timeout, interval time.Duration) (bool, error) {
	if interval <= 0 {
		interval = waitPollInterval
	}

	baseline, err := capture(ctx)
	if err != nil {
		return false, err
	}
	baseThumb := desktop.ThumbnailFromImage(baseline)
	opts := desktop.DefaultDiffOptions()

	deadline := time.Now().Add(timeout)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return false, nil
		}
		wait := interval
		if remaining < wait {
			wait = remaining
		}
		select {
		case <-ctx.Done():
			return false, ctx.Err()
		case <-time.After(wait):
		}

		img, err := capture(ctx)
		if err != nil {
			return false, err
		}
		diff := desktop.CompareThumbnails(baseThumb, desktop.ThumbnailFromImage(img), opts)
		if diff.Changed {
			return true, nil
		}
	}
}

type winRect struct {
	Left   int32
	Top    int32
	Right  int32
	Bottom int32
}

type bitmapInfoHeader struct {
	Size          uint32
	Width         int32
	Height        int32
	Planes        uint16
	BitCount      uint16
	Compression   uint32
	SizeImage     uint32
	XPelsPerMeter int32
	YPelsPerMeter int32
	ClrUsed       uint32
	ClrImportant  uint32
}

type rgbQuad struct {
	Blue     byte
	Green    byte
	Red      byte
	Reserved byte
}

type bitmapInfo struct {
	Header bitmapInfoHeader
	Colors [1]rgbQuad
}

func windowInfoFromHandle(hwnd uintptr) (desktop.WindowInfo, error) {
	if visible, _, _ := procIsWindowVisible.Call(hwnd); visible == 0 {
		return desktop.WindowInfo{}, errors.New("desktop: window is not visible")
	}
	if iconic, _, _ := procIsIconic.Call(hwnd); iconic != 0 {
		return desktop.WindowInfo{}, errors.New("desktop: window is minimized")
	}

	rect, err := windowRect(hwnd)
	if err != nil {
		return desktop.WindowInfo{}, err
	}
	width := int(rect.Right - rect.Left)
	height := int(rect.Bottom - rect.Top)
	if width <= 0 || height <= 0 {
		return desktop.WindowInfo{}, errors.New("desktop: window has invalid dimensions")
	}

	title := windowTitle(hwnd)
	var pid uint32
	_, _, _ = procGetWindowThreadProcessId.Call(hwnd, uintptr(unsafe.Pointer(&pid)))

	dpiScale := 1.0
	if dpi, _, _ := procGetDpiForWindow.Call(hwnd); dpi != 0 {
		dpiScale = float64(dpi) / 96.0
	}

	return desktop.WindowInfo{
		ID:          formatWindowID(hwnd),
		Title:       title,
		ProcessID:   pid,
		ProcessName: processName(pid),
		Rect: desktop.Rect{
			X:      int(rect.Left),
			Y:      int(rect.Top),
			Width:  width,
			Height: height,
		},
		DPIScale: dpiScale,
	}, nil
}

func windowRect(hwnd uintptr) (winRect, error) {
	var rect winRect
	result, _, _ := procDwmGetWindowAttribute.Call(
		hwnd,
		uintptr(dwmwaExtendedFrameBounds),
		uintptr(unsafe.Pointer(&rect)),
		uintptr(unsafe.Sizeof(rect)),
	)
	if result == 0 {
		return rect, nil
	}
	ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&rect)))
	if ok == 0 {
		return winRect{}, errors.New("desktop: failed to get window rect")
	}
	return rect, nil
}

func windowTitle(hwnd uintptr) string {
	length, _, _ := procGetWindowTextLengthW.Call(hwnd)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, int(length)+1)
	copied, _, _ := procGetWindowTextW.Call(
		hwnd,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(len(buf)),
	)
	if copied == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:int(copied)])
}

func processName(pid uint32) string {
	if pid == 0 {
		return ""
	}
	handle, _, _ := procOpenProcess.Call(processQueryLimitedInfo, 0, uintptr(pid))
	if handle == 0 {
		return ""
	}
	defer procCloseHandle.Call(handle)

	buf := make([]uint16, 1024)
	size := uint32(len(buf))
	ok, _, _ := procQueryFullProcessImageNameW.Call(
		handle,
		0,
		uintptr(unsafe.Pointer(&buf[0])),
		uintptr(unsafe.Pointer(&size)),
	)
	if ok == 0 || size == 0 {
		return ""
	}
	return filepath.Base(syscall.UTF16ToString(buf[:size]))
}

// captureWindow captures a single top-level window without including
// overlapping windows such as the Dive Bar, Overlay, Confirm Pill or another
// application on top of it. PrintWindow renders the window's own content;
// BitBlt of the screen rectangle is kept as a fallback for windows that do not
// implement PrintWindow rendering.
func captureWindow(hwnd uintptr, rect desktop.Rect) (image.Image, error) {
	pixels, width, height, printErr := captureWindowPixels(hwnd, rect, true)
	if printErr == nil && hasCaptureContent(pixels) {
		img, err := bgraToRGBA(pixels, width, height)
		if err == nil {
			return img, nil
		}
	}
	pixels, width, height, fallbackErr := captureWindowPixels(hwnd, rect, false)
	if fallbackErr != nil {
		if printErr != nil {
			return nil, fmt.Errorf("desktop: PrintWindow: %v; BitBlt fallback: %w", printErr, fallbackErr)
		}
		return nil, fmt.Errorf("desktop: capture window: %w", fallbackErr)
	}
	img, err := bgraToRGBA(pixels, width, height)
	if err != nil {
		return nil, fmt.Errorf("desktop: convert pixels: %w", err)
	}
	return img, nil
}

func captureWindowPixels(hwnd uintptr, rect desktop.Rect, usePrintWindow bool) ([]byte, int, int, error) {
	width, height := rect.Width, rect.Height
	if width <= 0 || height <= 0 {
		return nil, 0, 0, errors.New("desktop: invalid capture dimensions")
	}
	if width > 16384 || height > 16384 {
		return nil, 0, 0, fmt.Errorf("desktop: capture dimensions too large: %dx%d", width, height)
	}
	if usePrintWindow && hwnd == 0 {
		return nil, 0, 0, errors.New("desktop: window handle is required")
	}
	// PrintWindow draws the whole window, invisible resize borders included,
	// from its GetWindowRect corner, while rect is the visible DWM frame. Draw
	// the full window and crop the frame out of it, so image pixels line up
	// with screen pixels (they were 7-8 px off, more on a maximized window).
	bmpWidth, bmpHeight, cropX, cropY := width, height, 0, 0
	if usePrintWindow {
		var full winRect
		if ok, _, _ := procGetWindowRect.Call(hwnd, uintptr(unsafe.Pointer(&full))); ok != 0 {
			fw, fh := int(full.Right-full.Left), int(full.Bottom-full.Top)
			ox, oy := rect.X-int(full.Left), rect.Y-int(full.Top)
			if ox >= 0 && oy >= 0 && ox+width <= fw && oy+height <= fh && fw <= 16384 && fh <= 16384 {
				bmpWidth, bmpHeight, cropX, cropY = fw, fh, ox, oy
			}
		}
	}

	// Win32 device contexts and GDI objects are thread-affine, and Go's
	// syscall wrapper may reschedule a goroutine on to another OS thread
	// after every call. Pin this entire GetDC -> ReleaseDC sequence so the
	// DC is created, used and released by the same thread.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	screenDC, _, callErr := procGetDC.Call(0)
	if screenDC == 0 {
		return nil, 0, 0, win32CallError("desktop: GetDC failed", callErr)
	}
	defer procReleaseDC.Call(0, screenDC)

	memDC, _, callErr := procCreateCompatibleDC.Call(screenDC)
	if memDC == 0 {
		return nil, 0, 0, win32CallError("desktop: CreateCompatibleDC failed", callErr)
	}
	defer procDeleteDC.Call(memDC)

	// Render directly into a top-down 32-bit DIB section. Reading its pixel
	// pointer after GdiFlush avoids the compatible-bitmap/GetDIBits round trip
	// entirely; GetDIBits returned zero scan lines on some Windows 10 systems
	// even after the bitmap was deselected.
	info := bitmapInfo{
		Header: bitmapInfoHeader{
			Size:        uint32(unsafe.Sizeof(bitmapInfoHeader{})),
			Width:       int32(bmpWidth),
			Height:      int32(-bmpHeight), // top-down DIB
			Planes:      1,
			BitCount:    32,
			Compression: 0, // BI_RGB
		},
	}
	var bits unsafe.Pointer
	dib, _, callErr := procCreateDIBSection.Call(
		screenDC,
		uintptr(unsafe.Pointer(&info)),
		0, // DIB_RGB_COLORS
		uintptr(unsafe.Pointer(&bits)),
		0,
		0,
	)
	if dib == 0 || bits == nil {
		return nil, 0, 0, win32CallError("desktop: CreateDIBSection failed", callErr)
	}
	defer procDeleteObject.Call(dib)

	old, _, callErr := procSelectObject.Call(memDC, dib)
	if old == 0 || old == hgdiErrorHandle {
		return nil, 0, 0, win32CallError("desktop: SelectObject DIBSection failed", callErr)
	}
	selected := true
	defer func() {
		if selected {
			procSelectObject.Call(memDC, old)
		}
	}()

	if usePrintWindow {
		ok, _, callErr := procPrintWindow.Call(hwnd, memDC, pwRenderFullContent)
		if ok == 0 {
			return nil, 0, 0, win32CallError("desktop: PrintWindow failed", callErr)
		}
	} else {
		ok, _, callErr := procBitBlt.Call(
			memDC,
			0,
			0,
			uintptr(width),
			uintptr(height),
			screenDC,
			uintptr(rect.X),
			uintptr(rect.Y),
			srcCopy,
		)
		if ok == 0 {
			return nil, 0, 0, win32CallError("desktop: BitBlt failed", callErr)
		}
	}

	if ok, _, callErr := procGdiFlush.Call(); ok == 0 {
		return nil, 0, 0, win32CallError("desktop: GdiFlush failed", callErr)
	}
	restored, _, callErr := procSelectObject.Call(memDC, old)
	if restored == 0 || restored == hgdiErrorHandle {
		return nil, 0, 0, win32CallError("desktop: deselect DIBSection failed", callErr)
	}
	selected = false

	// Copy out of the DIB section before cropping: it is freed on return.
	pixels := make([]byte, bmpWidth*bmpHeight*4)
	copy(pixels, unsafe.Slice((*byte)(bits), len(pixels)))
	return cropBGRA(pixels, bmpWidth, cropX, cropY, width, height), width, height, nil
}

// cropBGRA returns the width x height area at (x, y) of a BGRA buffer whose
// rows are stride pixels wide; the buffer itself when nothing is cut.
func cropBGRA(pixels []byte, stride, x, y, width, height int) []byte {
	if x == 0 && y == 0 && stride == width && len(pixels) == width*height*4 {
		return pixels
	}
	out := make([]byte, width*height*4)
	for row := 0; row < height; row++ {
		src := ((y+row)*stride + x) * 4
		copy(out[row*width*4:(row+1)*width*4], pixels[src:src+width*4])
	}
	return out
}

// win32CallError formats a failed Win32 call with its last-error code when the
// syscall layer reported one. Successful calls may leave a stale error, so
// callers only use this on failure paths.
func win32CallError(prefix string, err error) error {
	if errno, ok := err.(syscall.Errno); ok && errno == 0 {
		err = nil
	}
	if err == nil {
		return errors.New(prefix)
	}
	return fmt.Errorf("%s: %w", prefix, err)
}

// hasCaptureContent reports whether a BGRA buffer has any non-black pixel.
// PrintWindow can succeed while producing an empty buffer for windows that do
// not support it; callers fall back to screen BitBlt in that case.
func hasCaptureContent(pixels []byte) bool {
	for i := 0; i+3 < len(pixels); i += 4 {
		if pixels[i] != 0 || pixels[i+1] != 0 || pixels[i+2] != 0 {
			return true
		}
	}
	return false
}

// ListWindows enumerates visible top-level application windows in Z-order.
func (b *Bridge) ListWindows(ctx context.Context) ([]desktop.WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	out := make([]desktop.WindowInfo, 0, 16)
	hwnd, _, _ := procGetTopWindow.Call(0)
	for hwnd != 0 && len(out) < 50 {
		next, _, _ := procGetWindow.Call(hwnd, gwHwndNext)
		if info, ok := usableFallbackWindow(hwnd, appProcesses); ok {
			out = append(out, info)
		}
		hwnd = next
	}
	return out, nil
}

func formatWindowID(hwnd uintptr) string {
	return fmt.Sprintf("0x%X", hwnd)
}

func parseWindowID(id string) (uintptr, error) {
	trimmed := strings.TrimSpace(id)
	trimmed = strings.TrimPrefix(trimmed, "0x")
	trimmed = strings.TrimPrefix(trimmed, "0X")
	value, err := strconv.ParseUint(trimmed, 16, 64)
	if err != nil || value == 0 {
		return 0, fmt.Errorf("desktop: invalid window id %q", id)
	}
	return uintptr(value), nil
}
