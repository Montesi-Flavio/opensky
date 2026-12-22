//go:build windows

package windows

import (
	"context"
	"errors"
	"runtime"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	// IUIAutomation and IUIAutomationElement vtable slots.
	vtGetFocusedElement       = 8
	vtGetCurrentPropertyValue = 10
	vtGetCurrentPatternAs     = 14
	vtCurrentControlType      = 21
	vtCurrentIsPassword       = 35
	vtCurrentBoundingRect     = 43
	// IUIAutomationTextPattern.
	vtTextGetSelection = 5
	// IUIAutomationTextRange.
	vtRangeGetText             = 12
	vtRangeMoveEndpointByUnit  = 14
	vtRangeMoveEndpointByRange = 15

	uiaTextPatternID     = 10014
	textEndpointStart    = 0
	textEndpointEnd      = 1
	textUnitCharacter    = 0
	maxFocusedTextLength = 16384
)

var iidIUIAutomationTextPattern = comGUID{0x32EBA289, 0x3583, 0x42C9, [8]byte{0x9C, 0x59, 0x3B, 0x6D, 0x9A, 0x1E, 0x9B, 0x6A}}

var errNoFocusedText = errors.New("desktop: the focused control does not expose its text")

// ReadFocusedText implements desktop.FocusedTextReader with UI Automation. The
// target application answers these calls, so they run on their own thread and
// ctx bounds the wait for one that does not respond.
func (b *Bridge) ReadFocusedText(ctx context.Context, window desktop.WindowInfo, maxChars int) (desktop.FocusedText, error) {
	if err := ctx.Err(); err != nil {
		return desktop.FocusedText{}, err
	}
	// Never read a field of another application the user switched to.
	if _, err := foregroundTarget(window.ID); err != nil {
		return desktop.FocusedText{}, err
	}
	return onUIAThread(ctx, func(automation unsafe.Pointer) (desktop.FocusedText, error) {
		var elem unsafe.Pointer
		if comFailed(comCall(automation, vtGetFocusedElement, uintptr(unsafe.Pointer(&elem)))) || elem == nil {
			return desktop.FocusedText{}, errNoFocusedText
		}
		defer comCall(elem, vtRelease)
		return readElementText(elem, maxChars)
	})
}

func onUIAThread(ctx context.Context, read func(automation unsafe.Pointer) (desktop.FocusedText, error)) (desktop.FocusedText, error) {
	type answer struct {
		text desktop.FocusedText
		err  error
	}
	done := make(chan answer, 1)
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		hr, _, _ := procCoInitializeEx.Call(0, coinitMultithreaded)
		if uint32(hr) == hresultSOK || uint32(hr) == hresultSFalse {
			defer func() { discardCOM(procCoUninitialize.Call()) }()
		}
		automation := createUIAAutomation()
		if automation == nil {
			done <- answer{err: errors.New("desktop: UI Automation is unavailable")}
			return
		}
		defer comCall(automation, vtRelease)
		text, err := read(automation)
		done <- answer{text, err}
	}()
	select {
	case got := <-done:
		return got.text, got.err
	case <-ctx.Done():
		return desktop.FocusedText{}, ctx.Err()
	}
}

func readElementText(elem unsafe.Pointer, maxChars int) (desktop.FocusedText, error) {
	var out desktop.FocusedText
	var password int32
	if comFailed(comCall(elem, vtCurrentIsPassword, uintptr(unsafe.Pointer(&password)))) || password != 0 {
		// A control that cannot tell is treated as a password field.
		out.Sensitive = true
		return out, nil
	}
	var controlType int32
	if comFailed(comCall(elem, vtCurrentControlType, uintptr(unsafe.Pointer(&controlType)))) {
		return out, errNoFocusedText
	}
	out.Role = uiaControlTypes[controlType]
	var rect uiaRect
	if !comFailed(comCall(elem, vtCurrentBoundingRect, uintptr(unsafe.Pointer(&rect)))) {
		out.Rect = desktop.Rect{
			X: int(rect.Left), Y: int(rect.Top),
			Width: int(rect.Right - rect.Left), Height: int(rect.Bottom - rect.Top),
		}
	}
	if text, ok := textBeforeCaret(elem, maxChars); ok {
		out.Text = text
		return out, nil
	}
	if out.Role == "document" {
		// The value of a web document is its address, not its text.
		return out, errNoFocusedText
	}
	var variant uiaVariant
	if comFailed(comCall(elem, vtGetCurrentPropertyValue, uiaPropValueValue, uintptr(unsafe.Pointer(&variant)))) {
		return out, errNoFocusedText
	}
	defer func() { discardCOM(procVariantClear.Call(uintptr(unsafe.Pointer(&variant)))) }()
	if variant.VT != 8 {
		return out, errNoFocusedText
	}
	out.Text = utf16PtrToString(variant.BSTR)
	return out, nil
}

// textBeforeCaret reads up to maxChars characters that end at the caret, or at
// the start of the selection (an address bar selects what it completes).
func textBeforeCaret(elem unsafe.Pointer, maxChars int) (string, bool) {
	maxChars = max(1, min(maxChars, maxFocusedTextLength))
	var pattern unsafe.Pointer
	if comFailed(comCall(elem, vtGetCurrentPatternAs, uiaTextPatternID, uintptr(unsafe.Pointer(&iidIUIAutomationTextPattern)), uintptr(unsafe.Pointer(&pattern)))) || pattern == nil {
		return "", false
	}
	defer comCall(pattern, vtRelease)
	var ranges unsafe.Pointer
	if comFailed(comCall(pattern, vtTextGetSelection, uintptr(unsafe.Pointer(&ranges)))) || ranges == nil {
		return "", false
	}
	defer comCall(ranges, vtRelease)
	var count int32
	if comFailed(comCall(ranges, vtArrayGetLength, uintptr(unsafe.Pointer(&count)))) || count != 1 {
		return "", false
	}
	var caret unsafe.Pointer
	if comFailed(comCall(ranges, vtArrayGetElement, 0, uintptr(unsafe.Pointer(&caret)))) || caret == nil {
		return "", false
	}
	defer comCall(caret, vtRelease)
	if comFailed(comCall(caret, vtRangeMoveEndpointByRange, textEndpointEnd, uintptr(caret), textEndpointStart)) {
		return "", false
	}
	var moved int32
	if comFailed(comCall(caret, vtRangeMoveEndpointByUnit, textEndpointStart, textUnitCharacter, uintptr(-maxChars), uintptr(unsafe.Pointer(&moved)))) {
		return "", false
	}
	var bstr *uint16
	if comFailed(comCall(caret, vtRangeGetText, uintptr(2*maxChars), uintptr(unsafe.Pointer(&bstr)))) {
		return "", false
	}
	if bstr == nil {
		return "", true
	}
	defer func() { discardCOM(procSysFreeString.Call(uintptr(unsafe.Pointer(bstr)))) }()
	return utf16PtrToString(bstr), true
}
