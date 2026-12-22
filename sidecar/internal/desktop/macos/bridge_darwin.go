//go:build darwin && cgo

package macos

/*
#cgo darwin LDFLAGS: -framework ApplicationServices -framework CoreGraphics -framework CoreFoundation
#include <ApplicationServices/ApplicationServices.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreFoundation/CoreFoundation.h>
#include <stdbool.h>
#include <stdint.h>
#include <stdlib.h>
#include <string.h>

typedef struct {
	uint32_t window_id;
	int32_t pid;
	double x;
	double y;
	double width;
	double height;
	char title[512];
	char owner[256];
} mac_window_info;

static void mac_copy_cfstring(CFStringRef str, char *dst, size_t dstSize) {
	if (dstSize == 0) return;
	dst[0] = '\0';
	if (!str) return;
	CFStringGetCString(str, dst, (CFIndex)dstSize, kCFStringEncodingUTF8);
}

static int mac_read_window_dict(CFDictionaryRef dict, mac_window_info *out) {
	if (!dict || !out) return 0;
	memset(out, 0, sizeof(*out));

	CFNumberRef number = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowNumber);
	if (!number || !CFNumberGetValue(number, kCFNumberSInt32Type, &out->window_id)) return 0;
	number = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowOwnerPID);
	if (!number || !CFNumberGetValue(number, kCFNumberSInt32Type, &out->pid)) return 0;

	CFDictionaryRef bounds = (CFDictionaryRef)CFDictionaryGetValue(dict, kCGWindowBounds);
	if (!bounds) return 0;
	CGRect rect;
	if (!CGRectMakeWithDictionaryRepresentation(bounds, &rect)) return 0;
	out->x = rect.origin.x;
	out->y = rect.origin.y;
	out->width = rect.size.width;
	out->height = rect.size.height;
	if (out->width <= 0 || out->height <= 0) return 0;

	CFStringRef owner = (CFStringRef)CFDictionaryGetValue(dict, kCGWindowOwnerName);
	mac_copy_cfstring(owner, out->owner, sizeof(out->owner));
	CFStringRef title = (CFStringRef)CFDictionaryGetValue(dict, kCGWindowName);
	mac_copy_cfstring(title, out->title, sizeof(out->title));
	if (out->title[0] == '\0') {
		mac_copy_cfstring(owner, out->title, sizeof(out->title));
	}
	return 1;
}

static int mac_active_window_info(int32_t exclude_pid, mac_window_info *out) {
	CFArrayRef windows = CGWindowListCopyWindowInfo(kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
	if (!windows) return 0;
	int found = 0;
	CFIndex count = CFArrayGetCount(windows);
	for (CFIndex i = 0; i < count; i++) {
		CFDictionaryRef dict = (CFDictionaryRef)CFArrayGetValueAtIndex(windows, i);
		if (!dict) continue;
		CFNumberRef layerNum = (CFNumberRef)CFDictionaryGetValue(dict, kCGWindowLayer);
		int32_t layer = 0;
		if (layerNum) CFNumberGetValue(layerNum, kCFNumberSInt32Type, &layer);
		if (layer != 0) continue;
		mac_window_info info;
		if (!mac_read_window_dict(dict, &info)) continue;
		if (exclude_pid != 0 && info.pid == exclude_pid) continue;
		if (info.width < 64 || info.height < 40) continue;
		if (info.title[0] == '\0') continue;
		*out = info;
		found = 1;
		break;
	}
	CFRelease(windows);
	return found;
}

static int mac_window_info_by_id(uint32_t window_id, mac_window_info *out) {
	CFArrayRef windows = CGWindowListCopyWindowInfo(kCGWindowListOptionAll, kCGNullWindowID);
	if (!windows) return 0;
	int found = 0;
	CFIndex count = CFArrayGetCount(windows);
	for (CFIndex i = 0; i < count; i++) {
		CFDictionaryRef dict = (CFDictionaryRef)CFArrayGetValueAtIndex(windows, i);
		if (!dict) continue;
		mac_window_info info;
		if (!mac_read_window_dict(dict, &info)) continue;
		if (info.window_id == window_id) {
			*out = info;
			found = 1;
			break;
		}
	}
	CFRelease(windows);
	return found;
}

static int mac_ax_trusted(int prompt) {
	if (prompt) {
		const void *keys[] = { kAXTrustedCheckOptionPrompt };
		const void *values[] = { kCFBooleanTrue };
		CFDictionaryRef options = CFDictionaryCreate(NULL, keys, values, 1, &kCFTypeDictionaryKeyCallBacks, &kCFTypeDictionaryValueCallBacks);
		Boolean trusted = AXIsProcessTrustedWithOptions(options);
		CFRelease(options);
		return trusted ? 1 : 0;
	}
	return AXIsProcessTrusted() ? 1 : 0;
}

static int mac_screen_capture_allowed(int prompt) {
	if (CGPreflightScreenCaptureAccess()) return 1;
	if (prompt) CGRequestScreenCaptureAccess();
	return 0;
}

static int mac_focus_window(uint32_t window_id, int32_t pid, const char *title) {
	(void)window_id;
	AXUIElementRef app = AXUIElementCreateApplication((pid_t)pid);
	if (!app) return 0;
	AXError frontErr = AXUIElementSetAttributeValue(app, kAXFrontmostAttribute, kCFBooleanTrue);
	CFTypeRef windowsValue = NULL;
	if (AXUIElementCopyAttributeValue(app, kAXWindowsAttribute, &windowsValue) == kAXErrorSuccess && windowsValue) {
		if (CFGetTypeID(windowsValue) == CFArrayGetTypeID()) {
			CFArrayRef windows = (CFArrayRef)windowsValue;
			CFIndex count = CFArrayGetCount(windows);
			AXUIElementRef chosen = NULL;
			for (CFIndex i = 0; i < count; i++) {
				AXUIElementRef win = (AXUIElementRef)CFArrayGetValueAtIndex(windows, i);
				CFTypeRef titleValue = NULL;
				if (AXUIElementCopyAttributeValue(win, kAXTitleAttribute, &titleValue) == kAXErrorSuccess && titleValue) {
					char buf[512];
					buf[0] = '\0';
					if (CFGetTypeID(titleValue) == CFStringGetTypeID()) {
						CFStringGetCString((CFStringRef)titleValue, buf, sizeof(buf), kCFStringEncodingUTF8);
					}
					if (title && title[0] != '\0' && strcmp(buf, title) == 0) {
						chosen = win;
					}
					CFRelease(titleValue);
					if (chosen) break;
				}
			}
			if (!chosen && count > 0) {
				chosen = (AXUIElementRef)CFArrayGetValueAtIndex(windows, 0);
			}
			if (chosen) {
				AXUIElementSetAttributeValue(app, kAXFocusedWindowAttribute, chosen);
				AXUIElementPerformAction(chosen, kAXRaiseAction);
			}
		}
		CFRelease(windowsValue);
	}
	CFRelease(app);
	return frontErr == kAXErrorSuccess ? 1 : 0;
}

static void mac_mouse_move(double x, double y) {
	CGEventRef ev = CGEventCreateMouseEvent(NULL, kCGEventMouseMoved, CGPointMake(x, y), kCGMouseButtonLeft);
	if (!ev) return;
	CGEventPost(kCGHIDEventTap, ev);
	CFRelease(ev);
}

static int mac_cursor_position(double *x, double *y) {
	if (!x || !y) return 0;
	CGEventRef ev = CGEventCreate(NULL);
	if (!ev) return 0;
	CGPoint p = CGEventGetLocation(ev);
	CFRelease(ev);
	*x = p.x;
	*y = p.y;
	return 1;
}

static int mac_mouse_button_event(int button, int down, double x, double y, int click_state) {
	CGMouseButton cgButton = kCGMouseButtonLeft;
	CGEventType type;
	if (button == 1) {
		cgButton = kCGMouseButtonRight;
		type = down ? kCGEventRightMouseDown : kCGEventRightMouseUp;
	} else if (button == 2) {
		cgButton = kCGMouseButtonCenter;
		type = down ? kCGEventOtherMouseDown : kCGEventOtherMouseUp;
	} else {
		type = down ? kCGEventLeftMouseDown : kCGEventLeftMouseUp;
	}
	CGEventRef ev = CGEventCreateMouseEvent(NULL, type, CGPointMake(x, y), cgButton);
	if (!ev) return 0;
	if (click_state > 0) {
		CGEventSetIntegerValueField(ev, kCGMouseEventClickState, click_state);
	}
	CGEventPost(kCGHIDEventTap, ev);
	CFRelease(ev);
	return 1;
}

static int mac_mouse_drag_event(int button, double x, double y) {
	CGMouseButton cgButton = kCGMouseButtonLeft;
	CGEventType type = kCGEventLeftMouseDragged;
	if (button == 1) {
		cgButton = kCGMouseButtonRight;
		type = kCGEventRightMouseDragged;
	} else if (button == 2) {
		cgButton = kCGMouseButtonCenter;
		type = kCGEventOtherMouseDragged;
	}
	CGEventRef ev = CGEventCreateMouseEvent(NULL, type, CGPointMake(x, y), cgButton);
	if (!ev) return 0;
	CGEventPost(kCGHIDEventTap, ev);
	CFRelease(ev);
	return 1;
}

static void mac_scroll_at(double x, double y, int horizontal, int lines) {
	mac_mouse_move(x, y);
	CGEventRef ev = NULL;
	if (horizontal) {
		ev = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitLine, 2, 0, (int32_t)lines);
	} else {
		ev = CGEventCreateScrollWheelEvent(NULL, kCGScrollEventUnitLine, 1, (int32_t)lines);
	}
	if (!ev) return;
	CGEventPost(kCGHIDEventTap, ev);
	CFRelease(ev);
}

static void mac_key_event(uint16_t keycode, int down) {
	CGEventRef ev = CGEventCreateKeyboardEvent(NULL, (CGKeyCode)keycode, down ? true : false);
	if (!ev) return;
	CGEventPost(kCGHIDEventTap, ev);
	CFRelease(ev);
}

static void mac_type_utf16(const uint16_t *units, int count) {
	if (!units || count <= 0) return;
	CGEventRef down = CGEventCreateKeyboardEvent(NULL, 0, true);
	CGEventRef up = CGEventCreateKeyboardEvent(NULL, 0, false);
	if (down) {
		CGEventKeyboardSetUnicodeString(down, (UniCharCount)count, (UniChar *)units);
		CGEventPost(kCGHIDEventTap, down);
		CFRelease(down);
	}
	if (up) {
		CGEventKeyboardSetUnicodeString(up, (UniCharCount)count, (UniChar *)units);
		CGEventPost(kCGHIDEventTap, up);
		CFRelease(up);
	}
}
*/
import "C"

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

type Bridge struct {
	mu     sync.Mutex
	ownPID int32
}

func New() (desktop.Bridge, error) {
	return &Bridge{ownPID: int32(os.Getppid())}, nil
}

func parseWindowID(id string) (uint32, error) {
	trimmed := strings.TrimSpace(id)
	trimmed = strings.TrimPrefix(trimmed, "0x")
	trimmed = strings.TrimPrefix(trimmed, "0X")
	value, err := strconv.ParseUint(trimmed, 16, 32)
	if err != nil || value == 0 {
		return 0, fmt.Errorf("desktop: invalid window id %q", id)
	}
	return uint32(value), nil
}

func formatWindowID(win uint32) string {
	return fmt.Sprintf("0x%X", win)
}

func (b *Bridge) activeWindowInfo() (desktop.WindowInfo, error) {
	var info C.mac_window_info
	if C.mac_active_window_info(C.int32_t(b.ownPID), &info) == 0 {
		return desktop.WindowInfo{}, errors.New("desktop: no visible application window")
	}
	return windowInfoFromC(&info), nil
}

func windowInfoFromC(info *C.mac_window_info) desktop.WindowInfo {
	scale := 1.0
	return desktop.WindowInfo{
		ID:          formatWindowID(uint32(info.window_id)),
		Title:       C.GoString(&info.title[0]),
		ProcessID:   uint32(info.pid),
		ProcessName: C.GoString(&info.owner[0]),
		Rect: desktop.Rect{
			X:      int(math.Round(float64(info.x))),
			Y:      int(math.Round(float64(info.y))),
			Width:  int(math.Round(float64(info.width))),
			Height: int(math.Round(float64(info.height))),
		},
		DPIScale: scale,
	}
}

func (b *Bridge) windowInfoByID(win uint32) (desktop.WindowInfo, error) {
	var info C.mac_window_info
	if C.mac_window_info_by_id(C.uint32_t(win), &info) == 0 {
		return desktop.WindowInfo{}, errors.New("desktop: window not found")
	}
	return windowInfoFromC(&info), nil
}

func (b *Bridge) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	if err := ctx.Err(); err != nil {
		return desktop.WindowInfo{}, err
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.activeWindowInfo()
}

func (b *Bridge) FocusWindow(ctx context.Context, windowID string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	win, err := parseWindowID(windowID)
	if err != nil {
		return err
	}
	if C.mac_ax_trusted(1) == 0 {
		return errors.New("desktop: Accessibility permission is required to focus windows")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	info, err := b.windowInfoByID(win)
	if err != nil {
		return err
	}
	title := C.CString(info.Title)
	defer C.free(unsafe.Pointer(title))
	var infoC C.mac_window_info
	if C.mac_window_info_by_id(C.uint32_t(win), &infoC) == 0 {
		return errors.New("desktop: window not found")
	}
	if C.mac_focus_window(C.uint32_t(win), infoC.pid, title) == 0 {
		return errors.New("desktop: failed to focus window")
	}
	return nil
}

func (b *Bridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	if err := ctx.Err(); err != nil {
		return desktop.CaptureResult{}, err
	}
	if C.mac_screen_capture_allowed(1) == 0 {
		return desktop.CaptureResult{}, errors.New("desktop: Screen Recording permission is required to capture windows")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	var info desktop.WindowInfo
	var err error
	if strings.TrimSpace(req.WindowID) != "" {
		win, parseErr := parseWindowID(req.WindowID)
		if parseErr != nil {
			return desktop.CaptureResult{}, parseErr
		}
		info, err = b.windowInfoByID(win)
	} else {
		info, err = b.activeWindowInfo()
	}
	if err != nil {
		return desktop.CaptureResult{}, err
	}
	winID, err := parseWindowID(info.ID)
	if err != nil {
		return desktop.CaptureResult{}, err
	}
	tmp, err := os.CreateTemp("", "icode-dive-capture-*.png")
	if err != nil {
		return desktop.CaptureResult{}, fmt.Errorf("desktop: create capture temp file: %w", err)
	}
	path := tmp.Name()
	_ = tmp.Close()
	defer os.Remove(path)
	cmd := exec.CommandContext(ctx, "/usr/sbin/screencapture", "-x", "-o", fmt.Sprintf("-l%d", winID), "-t", "png", path)
	if output, err := cmd.CombinedOutput(); err != nil {
		return desktop.CaptureResult{}, fmt.Errorf("desktop: screencapture failed: %v: %s", err, strings.TrimSpace(string(output)))
	}
	file, err := os.Open(path)
	if err != nil {
		return desktop.CaptureResult{}, fmt.Errorf("desktop: open capture: %w", err)
	}
	defer file.Close()
	img, _, err := image.Decode(file)
	if err != nil {
		return desktop.CaptureResult{}, fmt.Errorf("desktop: decode capture: %w", err)
	}
	if info.Rect.Width > 0 && info.Rect.Height > 0 {
		scaleX := float64(img.Bounds().Dx()) / float64(info.Rect.Width)
		scaleY := float64(img.Bounds().Dy()) / float64(info.Rect.Height)
		if scaleX > 0 && math.Abs(scaleX-scaleY) < 0.05 {
			info.DPIScale = scaleX
		}
	}
	return desktop.CaptureResult{Window: info, Image: img}, nil
}

func (b *Bridge) WaitForChange(ctx context.Context, req desktop.WaitRequest) (desktop.ChangeResult, error) {
	timeout := time.Duration(req.TimeoutMs) * time.Millisecond
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	deadline := time.Now().Add(timeout)
	first, err := b.Capture(ctx, desktop.CaptureRequest{WindowID: req.WindowID})
	if err != nil {
		return desktop.ChangeResult{}, err
	}
	prev := desktop.ThumbnailFromImage(first.Image)
	for {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			return desktop.ChangeResult{Changed: false}, nil
		}
		wait := 250 * time.Millisecond
		if remaining < wait {
			wait = remaining
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return desktop.ChangeResult{}, ctx.Err()
		case <-timer.C:
		}
		next, err := b.Capture(ctx, desktop.CaptureRequest{WindowID: req.WindowID})
		if err != nil {
			return desktop.ChangeResult{}, err
		}
		thumb := desktop.ThumbnailFromImage(next.Image)
		if desktop.CompareThumbnails(prev, thumb, desktop.DefaultDiffOptions()).Changed {
			return desktop.ChangeResult{Changed: true}, nil
		}
	}
}

func (b *Bridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return desktop.ActionResult{}, err
	}
	switch action.Type {
	case "open_url":
		if err := launchDetached("open", action.Text); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "url opened"}, nil
	case "open_app":
		if err := openApp(action.Text, action.Args, action.NameLookup); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "application opened"}, nil
	}
	if C.mac_ax_trusted(1) == 0 {
		return desktop.ActionResult{}, errors.New("desktop: Accessibility permission is required for input")
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	activeInfo, err := b.activeWindowInfo()
	if err != nil {
		return desktop.ActionResult{}, err
	}
	if strings.TrimSpace(action.WindowID) != "" {
		target, err := parseWindowID(action.WindowID)
		if err != nil {
			return desktop.ActionResult{}, err
		}
		if formatWindowID(target) != activeInfo.ID {
			return desktop.ActionResult{}, errors.New("desktop: target window is no longer active")
		}
	}
	switch action.Type {
	case "click":
		if err := b.clickLocked(ctx, activeInfo, action); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "click executed"}, nil
	case "type":
		if err := b.typeTextLocked(ctx, action.Text); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "text typed"}, nil
	case "press":
		if err := b.pressKeysLocked(ctx, action.Keys); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "keys pressed"}, nil
	case "scroll":
		if err := b.scrollLocked(ctx, activeInfo, action); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "scroll executed"}, nil
	case "drag":
		if err := b.dragLocked(ctx, activeInfo, action); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "drag executed"}, nil
	default:
		return desktop.ActionResult{}, fmt.Errorf("desktop: unsupported action type %q", action.Type)
	}
}

func macCursorPosition() (int, int, bool) {
	var x, y C.double
	if C.mac_cursor_position(&x, &y) == 0 {
		return 0, 0, false
	}
	return int(math.Round(float64(x))), int(math.Round(float64(y))), true
}

// CursorPosition reports the current cursor in global Quartz display points.
func (b *Bridge) CursorPosition(ctx context.Context) (int, int, bool) {
	if ctx != nil && ctx.Err() != nil {
		return 0, 0, false
	}
	return macCursorPosition()
}

type macPointerDriver struct{}

func (macPointerDriver) Position() (int, int, bool) {
	return macCursorPosition()
}

func (macPointerDriver) MoveTo(x, y int) error {
	C.mac_mouse_move(C.double(x), C.double(y))
	return nil
}

func (macPointerDriver) DragTo(button string, x, y int) error {
	idx, err := macButton(button)
	if err != nil {
		return err
	}
	if C.mac_mouse_drag_event(C.int(idx), C.double(x), C.double(y)) == 0 {
		return errors.New("desktop: failed to post mouse drag event")
	}
	return nil
}

func (macPointerDriver) ButtonDown(button string, x, y int) error {
	idx, err := macButton(button)
	if err != nil {
		return err
	}
	if C.mac_mouse_button_event(C.int(idx), 1, C.double(x), C.double(y), 1) == 0 {
		return errors.New("desktop: failed to post mouse down event")
	}
	return nil
}

func (macPointerDriver) ButtonUp(button string, x, y int) error {
	idx, err := macButton(button)
	if err != nil {
		return err
	}
	if C.mac_mouse_button_event(C.int(idx), 0, C.double(x), C.double(y), 1) == 0 {
		return errors.New("desktop: failed to post mouse up event")
	}
	return nil
}

func (b *Bridge) clickLocked(ctx context.Context, info desktop.WindowInfo, action desktop.Action) error {
	button, err := macButton(action.Button)
	if err != nil {
		return err
	}
	count := action.Count
	if count == 0 {
		count = 1
	}
	if count != 1 && count != 2 {
		return fmt.Errorf("desktop: unsupported click count %d", count)
	}
	x, y := desktop.WindowToScreen(info.Rect, action.NormX, action.NormY)
	driver := macPointerDriver{}
	if err := desktop.GlidePointer(ctx, driver, x, y, time.Duration(action.DurationMs)*time.Millisecond); err != nil {
		return err
	}
	for i := 1; i <= count; i++ {
		if i > 1 {
			if err := sleepContext(ctx, 60*time.Millisecond); err != nil {
				return err
			}
			if err := desktop.VerifyPointer(ctx, driver, x, y); err != nil {
				return err
			}
		}
		if C.mac_mouse_button_event(C.int(button), 1, C.double(x), C.double(y), C.int(i)) == 0 {
			return errors.New("desktop: failed to post mouse down event")
		}
		if C.mac_mouse_button_event(C.int(button), 0, C.double(x), C.double(y), C.int(i)) == 0 {
			return errors.New("desktop: failed to post mouse up event")
		}
	}
	return nil
}

func macButton(button string) (int, error) {
	switch strings.ToLower(strings.TrimSpace(button)) {
	case "", "left":
		return 0, nil
	case "right":
		return 1, nil
	case "middle":
		return 2, nil
	default:
		return 0, fmt.Errorf("desktop: unsupported button %q", button)
	}
}

func (b *Bridge) scrollLocked(ctx context.Context, info desktop.WindowInfo, action desktop.Action) error {
	amount := action.Amount
	if amount == 0 {
		amount = 3
	}
	if amount < 1 {
		return fmt.Errorf("desktop: invalid scroll amount %d", action.Amount)
	}
	x, y := desktop.WindowToScreen(info.Rect, action.NormX, action.NormY)
	var horizontal int
	var lines int
	switch strings.ToLower(strings.TrimSpace(action.Direction)) {
	case "up":
		lines = amount * 3
	case "down":
		lines = -amount * 3
	case "left":
		horizontal = 1
		lines = amount * 3
	case "right":
		horizontal = 1
		lines = -amount * 3
	default:
		return fmt.Errorf("desktop: unsupported scroll direction %q", action.Direction)
	}
	if err := desktop.GlidePointer(ctx, macPointerDriver{}, x, y, time.Duration(action.DurationMs)*time.Millisecond); err != nil {
		return err
	}
	C.mac_scroll_at(C.double(x), C.double(y), C.int(horizontal), C.int(lines))
	return nil
}

func (b *Bridge) dragLocked(ctx context.Context, info desktop.WindowInfo, action desktop.Action) error {
	button := strings.ToLower(strings.TrimSpace(action.Button))
	if button == "" {
		button = "left"
	}
	if _, err := macButton(button); err != nil {
		return err
	}
	startX, startY := desktop.WindowToScreen(info.Rect, action.NormX, action.NormY)
	endX, endY := desktop.WindowToScreen(info.Rect, action.ToNormX, action.ToNormY)
	return desktop.DragPointer(ctx, macPointerDriver{}, startX, startY, endX, endY, button, action.DurationMs, action.GlideMs)
}

var macKeycodes = map[string]uint16{
	"a": 0, "s": 1, "d": 2, "f": 3, "h": 4, "g": 5, "z": 6, "x": 7, "c": 8, "v": 9,
	"b": 11, "q": 12, "w": 13, "e": 14, "r": 15, "y": 16, "t": 17,
	"1": 18, "2": 19, "3": 20, "4": 21, "6": 22, "5": 23, "=": 24, "9": 25, "7": 26,
	"-": 27, "8": 28, "0": 29, "]": 30, "o": 31, "u": 32, "[": 33, "i": 34, "p": 35,
	"l": 37, "j": 38, "'": 39, "k": 40, ";": 41, "\\": 42, ",": 43, "/": 44, "n": 45,
	"m": 46, ".": 47, " ": 49, "`": 50,
	"return": 36, "enter": 36, "tab": 48, "space": 49, "spacebar": 49,
	"backspace": 51, "back": 51, "delete": 117, "del": 117, "esc": 53, "escape": 53,
	"left": 123, "right": 124, "down": 125, "up": 126,
	"home": 115, "end": 119, "pageup": 116, "pgup": 116, "pagedown": 121, "pgdn": 121,
	"f1": 122, "f2": 120, "f3": 99, "f4": 118, "f5": 96, "f6": 97,
	"f7": 98, "f8": 100, "f9": 101, "f10": 109, "f11": 103, "f12": 111,
	"cmd": 55, "command": 55, "win": 55, "super": 55, "meta": 55, "lwin": 55,
	"shift": 56, "alt": 58, "option": 58, "ctrl": 59, "control": 59,
	"insert": 114, "ins": 114, "capslock": 57,
}

func macKeycode(name string) (uint16, error) {
	normalized := strings.ToLower(strings.TrimSpace(name))
	if normalized == "" {
		return 0, errors.New("desktop: key name is empty")
	}
	if code, ok := macKeycodes[normalized]; ok {
		return code, nil
	}
	runes := []rune(normalized)
	if len(runes) == 1 {
		if code, ok := macKeycodes[string(runes[0])]; ok {
			return code, nil
		}
	}
	return 0, fmt.Errorf("desktop: unsupported key %q", name)
}

func (b *Bridge) pressKeysLocked(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return errors.New("desktop: no keys provided")
	}
	codes := make([]uint16, 0, len(keys))
	for _, name := range keys {
		code, err := macKeycode(name)
		if err != nil {
			return err
		}
		codes = append(codes, code)
	}
	for _, code := range codes {
		if err := ctx.Err(); err != nil {
			return err
		}
		C.mac_key_event(C.uint16_t(code), 1)
	}
	for i := len(codes) - 1; i >= 0; i-- {
		C.mac_key_event(C.uint16_t(codes[i]), 0)
	}
	return nil
}

func (b *Bridge) typeTextLocked(ctx context.Context, text string) error {
	if text == "" {
		return nil
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	for _, segment := range splitTextSegments(text) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if segment == "\n" {
			C.mac_key_event(36, 1)
			C.mac_key_event(36, 0)
			continue
		}
		if segment == "\t" {
			C.mac_key_event(48, 1)
			C.mac_key_event(48, 0)
			continue
		}
		units := utf16.Encode([]rune(segment))
		for len(units) > 0 {
			chunk := units
			if len(chunk) > 20 {
				chunk = units[:20]
			}
			units = units[len(chunk):]
			C.mac_type_utf16((*C.uint16_t)(unsafe.Pointer(&chunk[0])), C.int(len(chunk)))
		}
	}
	return nil
}

func splitTextSegments(text string) []string {
	var segments []string
	var current strings.Builder
	flush := func() {
		if current.Len() > 0 {
			segments = append(segments, current.String())
			current.Reset()
		}
	}
	for _, r := range text {
		if r == '\n' || r == '\t' {
			flush()
			segments = append(segments, string(r))
		} else {
			current.WriteRune(r)
		}
	}
	flush()
	return segments
}

func sleepContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func launchDetached(name string, args ...string) error {
	cmd := exec.Command(name, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("desktop: launch %s: %w", name, err)
	}
	go func() { _ = cmd.Wait() }()
	return nil
}

func openApp(path string, args []string, nameLookup bool) error {
	if nameLookup {
		openArgs := []string{"-a", path}
		if len(args) > 0 {
			openArgs = append(openArgs, "--args")
			openArgs = append(openArgs, args...)
		}
		return launchDetached("open", openArgs...)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("desktop: open app: %w", err)
	}
	if info.IsDir() && strings.HasSuffix(strings.ToLower(filepath.Clean(path)), ".app") {
		openArgs := []string{"-a", path}
		if len(args) > 0 {
			openArgs = append(openArgs, "--args")
			openArgs = append(openArgs, args...)
		}
		return launchDetached("open", openArgs...)
	}
	return launchDetached(path, args...)
}
