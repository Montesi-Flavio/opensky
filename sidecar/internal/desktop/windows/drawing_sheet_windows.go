//go:build windows

package windows

import (
	"context"
	"strings"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// Paint's automation ids. Its sheet comes after more than 150 toolbar controls,
// so it is not in the element table.
const (
	paintProcess  = "mspaint.exe"
	paintViewID   = "scrollViewer"
	paintSheetID  = "image"
	paintBrushID  = "BrushesSplitButton"
	paintPencilID = "PencilTool"

	uiaPropIsSelected  = 30079
	uiaPropToggleState = 30086
)

// FindDrawingSheet implements desktop.SheetLocator for Paint.
func (b *Bridge) FindDrawingSheet(ctx context.Context, window desktop.WindowInfo) (desktop.DrawingSheet, error) {
	if !strings.EqualFold(window.ProcessName, paintProcess) {
		return desktop.DrawingSheet{}, desktop.ErrNoDrawingSheet
	}
	var sheet desktop.DrawingSheet
	view := window.Rect
	err := withUIATree(ctx, window, []uintptr{uiaPropIsSelected, uiaPropToggleState}, func(array unsafe.Pointer, length int) error {
		for i := 0; i < length; i++ {
			if err := ctx.Err(); err != nil {
				return err
			}
			var elem unsafe.Pointer
			if comFailed(comCall(array, vtArrayGetElement, uintptr(i), uintptr(unsafe.Pointer(&elem)))) || elem == nil {
				continue
			}
			rect, ok := cachedUIARect(elem)
			switch id := cachedUIAString(elem, vtCachedAutomationID); {
			case !ok:
			case id == paintViewID:
				view = clipUIAElementRect(rect, window.Rect)
			case id == paintSheetID && sheet.Rect.Width == 0:
				sheet.Rect = clipUIAElementRect(rect, view)
			case id == paintBrushID:
				sheet.Brush = rect
				sheet.Freehand = sheet.Freehand || cachedUIANumber(elem, uiaPropIsSelected) != 0
			case id == paintPencilID:
				sheet.Freehand = sheet.Freehand || cachedUIANumber(elem, uiaPropToggleState) == 1
			}
			comCall(elem, vtRelease)
		}
		return nil
	})
	if err != nil {
		return desktop.DrawingSheet{}, err
	}
	if sheet.Rect.Width <= 0 || sheet.Rect.Height <= 0 {
		return desktop.DrawingSheet{}, desktop.ErrNoDrawingSheet
	}
	return sheet, nil
}

// cachedUIANumber reads a cached boolean or integer property, 0 when it is
// missing. The value is not a pointer, so it must not go through uiaVariant.
func cachedUIANumber(elem unsafe.Pointer, prop uintptr) int32 {
	var variant struct {
		VT       uint16
		Reserved [3]uint16
		Value    uint64
		_        uint64
	}
	if comFailed(comCall(elem, vtGetCachedPropertyValue, prop, uintptr(unsafe.Pointer(&variant)))) {
		return 0
	}
	switch variant.VT {
	case 3: // VT_I4
		return int32(uint32(variant.Value))
	case 11: // VT_BOOL
		return int32(int16(uint16(variant.Value)))
	}
	discardCOM(procVariantClear.Call(uintptr(unsafe.Pointer(&variant))))
	return 0
}
