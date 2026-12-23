//go:build windows

package windows

import (
	"context"
	"errors"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// Minimal pure-Go UI Automation client used by ElementInspector. It reads the
// control-view subtree of the active window into plain Go values on one locked
// OS thread and releases every COM object before returning.

type comGUID struct {
	Data1 uint32
	Data2 uint16
	Data3 uint16
	Data4 [8]byte
}

var (
	clsidCUIAutomation = comGUID{0xFF48DBA4, 0x60EF, 0x4201, [8]byte{0xAA, 0x87, 0x54, 0x10, 0x3E, 0xEF, 0x59, 0x4E}}
	iidIUIAutomation   = comGUID{0x30CBE57D, 0xD9D0, 0x452A, [8]byte{0xAB, 0x13, 0x7A, 0xC5, 0xAC, 0x48, 0x25, 0xEE}}
)

var (
	modOle32    = syscall.NewLazyDLL("ole32.dll")
	modOleAut32 = syscall.NewLazyDLL("oleaut32.dll")

	procCoInitializeEx   = modOle32.NewProc("CoInitializeEx")
	procCoUninitialize   = modOle32.NewProc("CoUninitialize")
	procCoCreateInstance = modOle32.NewProc("CoCreateInstance")
	procSysFreeString    = modOleAut32.NewProc("SysFreeString")
	procVariantClear     = modOleAut32.NewProc("VariantClear")
)

const (
	coinitMultithreaded = 0x0
	clsctxInprocServer  = 0x1
	hresultSOK          = 0
	hresultSFalse       = 1

	treeScopeDescendants = 0x4

	vtRelease                 = 2
	vtElementFromHandle       = 6
	vtGetControlViewCondition = 18
	vtCreateCacheRequest      = 20
	vtFindAllBuildCache       = 8
	vtGetCachedPropertyValue  = 12
	vtCachedControlType       = 53
	vtCachedName              = 55
	vtCachedHasFocus          = 58
	vtCachedIsEnabled         = 60
	vtCachedAutomationID      = 61
	vtCachedHelpText          = 63
	vtCachedIsPassword        = 67
	vtCachedIsOffscreen       = 70
	vtCachedBoundingRect      = 75
	vtArrayGetLength          = 3
	vtArrayGetElement         = 4

	vtCacheAddProperty              = 3
	vtCachePutTreeFilter            = 9
	vtCachePutAutomationElementMode = 11

	uiaPropBoundingRectangle = 30001
	uiaPropControlType       = 30003
	uiaPropName              = 30005
	uiaPropHasKeyboardFocus  = 30008
	uiaPropIsEnabled         = 30010
	uiaPropAutomationID      = 30011
	uiaPropHelpText          = 30013
	uiaPropIsPassword        = 30019
	uiaPropIsOffscreen       = 30022
	uiaPropValueValue        = 30045
)

type uiaRect struct {
	Left, Top, Right, Bottom int32
}

type uiaVariant struct {
	VT       uint16
	Reserved [3]uint16
	BSTR     *uint16
	_        uintptr
}

var uiaControlTypes = map[int32]string{
	50000: "button", 50001: "calendar", 50002: "checkbox", 50003: "combobox",
	50004: "textfield", 50005: "link", 50006: "image", 50007: "listitem",
	50008: "list", 50009: "menu", 50010: "menubar", 50011: "menuitem",
	50012: "progressbar", 50013: "radiobutton", 50014: "scrollbar", 50015: "slider",
	50016: "spinner", 50017: "statusbar", 50018: "tab", 50019: "tabitem",
	50020: "text", 50021: "toolbar", 50022: "tooltip", 50023: "tree",
	50024: "treeitem", 50025: "custom", 50026: "group", 50027: "thumb",
	50028: "datagrid", 50029: "dataitem", 50030: "document", 50031: "splitbutton",
	50032: "window", 50033: "pane", 50034: "header", 50035: "headeritem",
	50036: "table", 50037: "titlebar", 50038: "separator", 50039: "semanticzoom",
	50040: "appbar",
}

//go:uintptrescapes
func comCall(this unsafe.Pointer, index int, args ...uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(this)
	method := *(*uintptr)(unsafe.Add(vtbl, uintptr(index)*unsafe.Sizeof(uintptr(0))))
	full := make([]uintptr, 0, len(args)+1)
	full = append(full, uintptr(this))
	full = append(full, args...)
	ret, _, _ := syscall.SyscallN(method, full...)
	return ret
}

func comFailed(hr uintptr) bool { return int32(hr) < 0 }

func discardCOM(_ uintptr, _ uintptr, _ error) {}

func createUIAAutomation() unsafe.Pointer {
	var automation unsafe.Pointer
	hr, _, _ := procCoCreateInstance.Call(
		uintptr(unsafe.Pointer(&clsidCUIAutomation)),
		0,
		clsctxInprocServer,
		uintptr(unsafe.Pointer(&iidIUIAutomation)),
		uintptr(unsafe.Pointer(&automation)),
	)
	if comFailed(hr) {
		return nil
	}
	return automation
}

func createUIACache(automation, condition unsafe.Pointer, extra []uintptr) unsafe.Pointer {
	var cache unsafe.Pointer
	if comFailed(comCall(automation, vtCreateCacheRequest, uintptr(unsafe.Pointer(&cache)))) || cache == nil {
		return nil
	}
	props := []uintptr{
		uiaPropBoundingRectangle, uiaPropControlType, uiaPropName, uiaPropHasKeyboardFocus,
		uiaPropIsEnabled, uiaPropAutomationID, uiaPropHelpText, uiaPropIsPassword,
		uiaPropIsOffscreen, uiaPropValueValue,
	}
	for _, prop := range append(props, extra...) {
		if comFailed(comCall(cache, vtCacheAddProperty, prop)) {
			comCall(cache, vtRelease)
			return nil
		}
	}
	if comFailed(comCall(cache, vtCachePutTreeFilter, uintptr(condition))) ||
		comFailed(comCall(cache, vtCachePutAutomationElementMode, 0)) {
		comCall(cache, vtRelease)
		return nil
	}
	return cache
}

// ListElements implements desktop.ElementInspector using Windows UI Automation.
func (b *Bridge) ListElements(ctx context.Context, window desktop.WindowInfo, limit int) ([]desktop.Element, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 150 {
		limit = 150
	}
	var out []desktop.Element
	err := withUIATree(ctx, window, nil, func(array unsafe.Pointer, length int) error {
		page := findZoomedPage(array, length)
		out = make([]desktop.Element, 0, minUIALen(length, limit))
		seen := make(map[desktop.Element]bool, limit)
		for i := 0; i < length && len(out) < limit; i++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			var elem unsafe.Pointer
			if comFailed(comCall(array, vtArrayGetElement, uintptr(i), uintptr(unsafe.Pointer(&elem)))) || elem == nil {
				continue
			}
			place := func(role string, rect desktop.Rect) desktop.Rect { return page.place(i, role, rect) }
			// Some WebView2 hosts list the page's tree over and over.
			if el, ok := extractUIAElement(elem, window, place); ok && !seen[el] {
				seen[el] = true
				out = append(out, el)
			}
			comCall(elem, vtRelease)
		}
		return nil
	})
	return out, err
}

// withUIATree calls visit with the control-view descendants of window, with the
// usual properties and the extra ones cached. visit is not called for a window
// without any.
func withUIATree(ctx context.Context, window desktop.WindowInfo, extra []uintptr, visit func(array unsafe.Pointer, length int) error) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	hwnd, err := parseWindowID(window.ID)
	if err != nil {
		return err
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
	if uint32(hr) == hresultSOK || uint32(hr) == hresultSFalse {
		defer func() { discardCOM(procCoUninitialize.Call()) }()
	}
	automation := createUIAAutomation()
	if automation == nil {
		return errors.New("desktop: UI Automation is unavailable")
	}
	defer comCall(automation, vtRelease)

	var root unsafe.Pointer
	if comFailed(comCall(automation, vtElementFromHandle, hwnd, uintptr(unsafe.Pointer(&root)))) || root == nil {
		return errors.New("desktop: UI Automation ElementFromHandle failed")
	}
	defer comCall(root, vtRelease)

	var condition unsafe.Pointer
	if comFailed(comCall(automation, vtGetControlViewCondition, uintptr(unsafe.Pointer(&condition)))) || condition == nil {
		return errors.New("desktop: UI Automation condition unavailable")
	}
	defer comCall(condition, vtRelease)

	cache := createUIACache(automation, condition, extra)
	if cache == nil {
		return errors.New("desktop: UI Automation cache request failed")
	}
	defer comCall(cache, vtRelease)

	var array unsafe.Pointer
	if comFailed(comCall(root, vtFindAllBuildCache, treeScopeDescendants, uintptr(condition), uintptr(cache), uintptr(unsafe.Pointer(&array)))) || array == nil {
		return errors.New("desktop: UI Automation FindAll failed")
	}
	defer comCall(array, vtRelease)

	var length int32
	if comFailed(comCall(array, vtArrayGetLength, uintptr(unsafe.Pointer(&length)))) || length <= 0 {
		return nil
	}
	return visit(array, int(length))
}

func minUIALen(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func extractUIAElement(elem unsafe.Pointer, window desktop.WindowInfo, place func(role string, rect desktop.Rect) desktop.Rect) (desktop.Element, bool) {
	var offscreen int32
	if !comFailed(comCall(elem, vtCachedIsOffscreen, uintptr(unsafe.Pointer(&offscreen)))) && offscreen != 0 {
		return desktop.Element{}, false
	}
	var controlType int32
	if comFailed(comCall(elem, vtCachedControlType, uintptr(unsafe.Pointer(&controlType)))) {
		return desktop.Element{}, false
	}
	role := uiaControlTypes[controlType]
	if role == "" {
		role = "control-" + strconv.Itoa(int(controlType))
	}
	bounds, ok := cachedUIARect(elem)
	if !ok {
		return desktop.Element{}, false
	}
	bounds = place(role, bounds)
	if window.Rect.Width > 0 && window.Rect.Height > 0 {
		bounds = clipUIAElementRect(bounds, window.Rect)
	}
	if bounds.Width <= 0 || bounds.Height <= 0 {
		return desktop.Element{}, false
	}
	sensitive := cachedUIABool(elem, vtCachedIsPassword, false)
	name := cachedUIAString(elem, vtCachedName)
	description := cachedUIAString(elem, vtCachedHelpText)
	identifier := cachedUIAString(elem, vtCachedAutomationID)
	value := ""
	if !sensitive {
		value = cachedUIAValue(elem)
	}
	return desktop.Element{
		Role:        role,
		Name:        name,
		Value:       value,
		Description: description,
		Identifier:  identifier,
		Rect:        bounds,
		Enabled:     cachedUIABool(elem, vtCachedIsEnabled, true),
		Focused:     cachedUIABool(elem, vtCachedHasFocus, false),
		Sensitive:   sensitive,
		Source:      "uia",
	}, true
}

func cachedUIARect(elem unsafe.Pointer) (desktop.Rect, bool) {
	var rect uiaRect
	if comFailed(comCall(elem, vtCachedBoundingRect, uintptr(unsafe.Pointer(&rect)))) {
		return desktop.Rect{}, false
	}
	return desktop.Rect{
		X: int(rect.Left), Y: int(rect.Top),
		Width: int(rect.Right - rect.Left), Height: int(rect.Bottom - rect.Top),
	}, true
}

func clipUIAElementRect(rect, frame desktop.Rect) desktop.Rect {
	x0 := rect.X
	y0 := rect.Y
	x1 := rect.X + rect.Width
	y1 := rect.Y + rect.Height
	if x0 < frame.X {
		x0 = frame.X
	}
	if y0 < frame.Y {
		y0 = frame.Y
	}
	if x1 > frame.X+frame.Width {
		x1 = frame.X + frame.Width
	}
	if y1 > frame.Y+frame.Height {
		y1 = frame.Y + frame.Height
	}
	if x1 <= x0 || y1 <= y0 {
		return desktop.Rect{}
	}
	return desktop.Rect{X: x0, Y: y0, Width: x1 - x0, Height: y1 - y0}
}

func cachedUIAString(elem unsafe.Pointer, slot int) string {
	var bstr *uint16
	if comFailed(comCall(elem, slot, uintptr(unsafe.Pointer(&bstr)))) || bstr == nil {
		return ""
	}
	text := utf16PtrToString(bstr)
	discardCOM(procSysFreeString.Call(uintptr(unsafe.Pointer(bstr))))
	return strings.TrimSpace(text)
}

func cachedUIABool(elem unsafe.Pointer, slot int, fallback bool) bool {
	var value int32
	if comFailed(comCall(elem, slot, uintptr(unsafe.Pointer(&value)))) {
		return fallback
	}
	return value != 0
}

func cachedUIAValue(elem unsafe.Pointer) string {
	var variant uiaVariant
	if comFailed(comCall(elem, vtGetCachedPropertyValue, uiaPropValueValue, uintptr(unsafe.Pointer(&variant)))) {
		return ""
	}
	defer func() { discardCOM(procVariantClear.Call(uintptr(unsafe.Pointer(&variant)))) }()
	if variant.VT != 8 || variant.BSTR == nil {
		return ""
	}
	return strings.TrimSpace(utf16PtrToString(variant.BSTR))
}

func utf16PtrToString(p *uint16) string {
	if p == nil {
		return ""
	}
	n := 0
	for ptr := unsafe.Pointer(p); *(*uint16)(ptr) != 0; n++ {
		ptr = unsafe.Add(ptr, 2)
	}
	return syscall.UTF16ToString(unsafe.Slice(p, n))
}
