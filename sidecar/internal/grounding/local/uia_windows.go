//go:build windows

package local

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
)

// UI Automation identifiers, from UIAutomationClient.h (Windows SDK).
var (
	clsidCUIAutomation = mustGUID("ff48dba4-60ef-4201-aa87-54103eef594e")
	iidIUIAutomation   = mustGUID("30cbe57d-d9d0-452a-ab13-7ac5ac4825ee")
)

const (
	// IUIAutomation vtable.
	uiaElementFromHandle       = 6
	uiaGetControlViewCondition = 18
	uiaCreateCacheRequest      = 20
	// IUIAutomationElement vtable.
	elemFindAllBuildCache       = 8
	elemCachedControlType       = 53
	elemCachedName              = 55
	elemCachedIsEnabled         = 60
	elemCachedIsOffscreen       = 70
	elemCachedBoundingRectangle = 75
	// IUIAutomationElementArray vtable.
	arrayLength     = 3
	arrayGetElement = 4
	// IUIAutomationCacheRequest vtable.
	cacheAddProperty = 3

	treeScopeDescendants = 0x4

	propBoundingRectangle = 30001
	propControlType       = 30003
	propName              = 30005
	propIsEnabled         = 30010
	propIsOffscreen       = 30022

	// uiaMaxElements caps how many elements are inspected per query.
	uiaMaxElements = 5000
	uiaTimeout     = 4 * time.Second
)

// interactiveControlTypes are UIA control types the user acts on.
var interactiveControlTypes = map[int32]bool{
	50000: true, // Button
	50002: true, // CheckBox
	50003: true, // ComboBox
	50004: true, // Edit
	50005: true, // Hyperlink
	50007: true, // ListItem
	50011: true, // MenuItem
	50013: true, // RadioButton
	50019: true, // TabItem
	50024: true, // TreeItem
	50031: true, // SplitButton
}

// UIAGrounder finds a control in the active window by its UI Automation
// name. It works for apps that expose accessibility (Win32, WPF, WinUI,
// Chromium/Electron/WebView2, most browsers) and needs no screenshot.
type UIAGrounder struct {
	mu     sync.Mutex
	warmed map[uintptr]bool
}

func NewUIA() *UIAGrounder {
	return &UIAGrounder{warmed: map[uintptr]bool{}}
}

// uiaWarmUpDelay is how long a Chromium-based window gets to build its
// accessibility tree after the first query asked for it.
const uiaWarmUpDelay = 400 * time.Millisecond

// firstQuery reports whether hwnd is queried for the first time, remembering
// a bounded number of windows.
func (g *UIAGrounder) firstQuery(hwnd uintptr) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.warmed[hwnd] {
		return false
	}
	if len(g.warmed) > 256 {
		g.warmed = map[uintptr]bool{}
	}
	g.warmed[hwnd] = true
	return true
}

func (*UIAGrounder) Name() string { return "ui-automation" }

func (g *UIAGrounder) Locate(ctx context.Context, req grounding.Request) (grounding.Result, error) {
	hwnd, err := parseHWND(req.Window.ID)
	if err != nil {
		return grounding.Result{}, err
	}
	ctx, cancel := context.WithTimeout(ctx, uiaTimeout)
	defer cancel()
	first := g.firstQuery(hwnd)
	for attempt := 0; ; attempt++ {
		var found []candidate
		if err := onCOMThread(ctx, func() error {
			var err error
			found, err = uiaCandidates(hwnd)
			return err
		}); err != nil {
			return grounding.Result{}, fmt.Errorf("ui automation: %w", err)
		}
		result, err := pick("accessibility", req.Query, found, req.Window.Rect, req.ROI, uiaThresholds)
		// Chromium, Electron and WebView2 build their accessibility tree only
		// once a client asks for it: the first query of a window can see
		// almost nothing, so it is repeated once after a short wait.
		if err == nil || !first || attempt > 0 || !errors.Is(err, grounding.ErrNotFound) {
			return result, err
		}
		select {
		case <-ctx.Done():
			return grounding.Result{}, ctx.Err()
		case <-time.After(uiaWarmUpDelay):
		}
	}
}

func parseHWND(id string) (uintptr, error) {
	trimmed := strings.TrimPrefix(strings.TrimPrefix(strings.TrimSpace(id), "0x"), "0X")
	value, err := strconv.ParseUint(trimmed, 16, 64)
	if err != nil || value == 0 {
		return 0, fmt.Errorf("%w: no native window for %q", grounding.ErrNotFound, id)
	}
	return uintptr(value), nil
}

// uiaCandidates lists the named, on-screen, enabled controls of the window,
// fetching all properties in one cross-process call.
func uiaCandidates(hwnd uintptr) ([]candidate, error) {
	var automation *comObject
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation)), 0, clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)), uintptr(unsafe.Pointer(&automation)))
	if int32(hr) < 0 {
		return nil, fmt.Errorf("create CUIAutomation: %w", hresultError(hr))
	}
	defer automation.release()

	var root *comObject
	if err := automation.call(uiaElementFromHandle, hwnd, uintptr(unsafe.Pointer(&root))); err != nil || root == nil {
		return nil, fmt.Errorf("element from window: %v", err)
	}
	defer root.release()

	var condition *comObject
	if err := automation.call(uiaGetControlViewCondition, uintptr(unsafe.Pointer(&condition))); err != nil {
		return nil, fmt.Errorf("control view condition: %w", err)
	}
	defer condition.release()

	var cache *comObject
	if err := automation.call(uiaCreateCacheRequest, uintptr(unsafe.Pointer(&cache))); err != nil {
		return nil, fmt.Errorf("cache request: %w", err)
	}
	defer cache.release()
	for _, prop := range []uintptr{propName, propBoundingRectangle, propControlType, propIsEnabled, propIsOffscreen} {
		if err := cache.call(cacheAddProperty, prop); err != nil {
			return nil, fmt.Errorf("cache property %d: %w", prop, err)
		}
	}

	var elements *comObject
	if err := root.call(elemFindAllBuildCache, treeScopeDescendants, uintptr(unsafe.Pointer(condition)), uintptr(unsafe.Pointer(cache)), uintptr(unsafe.Pointer(&elements))); err != nil {
		return nil, fmt.Errorf("find elements: %w", err)
	}
	if elements == nil {
		return nil, nil
	}
	defer elements.release()
	var count int32
	if err := elements.call(arrayLength, uintptr(unsafe.Pointer(&count))); err != nil {
		return nil, fmt.Errorf("element count: %w", err)
	}
	if count > uiaMaxElements {
		count = uiaMaxElements
	}
	out := make([]candidate, 0, 64)
	for i := int32(0); i < count; i++ {
		var el *comObject
		if err := elements.call(arrayGetElement, uintptr(i), uintptr(unsafe.Pointer(&el))); err != nil || el == nil {
			continue
		}
		if c, ok := uiaCandidate(el); ok {
			out = append(out, c)
		}
		el.release()
	}
	return out, nil
}

func uiaCandidate(el *comObject) (candidate, bool) {
	var offscreen, enabled int32
	if el.call(elemCachedIsOffscreen, uintptr(unsafe.Pointer(&offscreen))) != nil || offscreen != 0 {
		return candidate{}, false
	}
	if el.call(elemCachedIsEnabled, uintptr(unsafe.Pointer(&enabled))) != nil || enabled == 0 {
		return candidate{}, false
	}
	var name *uint16
	if el.call(elemCachedName, uintptr(unsafe.Pointer(&name))) != nil {
		return candidate{}, false
	}
	text := strings.TrimSpace(bstrString(name))
	if text == "" {
		return candidate{}, false
	}
	var rect struct{ Left, Top, Right, Bottom int32 }
	if el.call(elemCachedBoundingRectangle, uintptr(unsafe.Pointer(&rect))) != nil || rect.Right <= rect.Left || rect.Bottom <= rect.Top {
		return candidate{}, false
	}
	var controlType int32
	_ = el.call(elemCachedControlType, uintptr(unsafe.Pointer(&controlType)))
	return candidate{
		text:        text,
		bounds:      desktop.Rect{X: int(rect.Left), Y: int(rect.Top), Width: int(rect.Right - rect.Left), Height: int(rect.Bottom - rect.Top)},
		interactive: interactiveControlTypes[controlType],
	}, true
}
