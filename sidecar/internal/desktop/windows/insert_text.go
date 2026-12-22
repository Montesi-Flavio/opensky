//go:build windows

package windows

import (
	"context"
	"errors"
	"strings"
	"syscall"
	"unsafe"
)

// The Windows 11 Notepad loses keys that arrive faster than it draws, whole
// runs of them and Shift too. Multi-line edit controls take the text itself in
// one message instead, as an undoable edit at the caret.

const (
	wmGetTextLength = 0x000E
	emGetSel        = 0x00B0
	emReplaceSel    = 0x00C2
	esMultiline     = 0x0004
	esReadOnly      = 0x0800
	wsDisabled      = 0x08000000
	gwlStyle        = ^uintptr(15) // -16
	gaRoot          = 2

	insertTimeoutMs   = 5000
	errorAccessDenied = syscall.Errno(5)
)

var procGetAncestor = user32.NewProc("GetAncestor")

// takesInsertedText reports whether a control of this class and style is a
// multi-line text editor. Single-line fields get real keys: their owners often
// react to each one (suggestions, Enter).
func takesInsertedText(class string, style uintptr) bool {
	class = strings.ToLower(class)
	if class != "edit" && !strings.HasPrefix(class, "richedit") {
		return false
	}
	return style&esMultiline != 0 && style&(esReadOnly|wsDisabled) == 0
}

// insertText puts text at the caret of control, inside the window hwnd. It
// reports false, with nothing done, when the control has to be typed into.
func insertText(ctx context.Context, hwnd, control uintptr, text string) (bool, error) {
	if root, _, _ := procGetAncestor.Call(control, gaRoot); root != hwnd {
		return false, nil
	}
	style, _, _ := procGetWindowLongPtrW.Call(control, gwlStyle)
	if !takesInsertedText(windowClassName(control), style) {
		return false, nil
	}
	if err := ctx.Err(); err != nil {
		return true, err
	}
	content, err := syscall.UTF16PtrFromString(strings.ReplaceAll(normalizeNewlines(text), "\n", "\r\n"))
	if err != nil {
		return false, nil // a NUL character
	}
	before, known := editorState(control)
	const undoable = 1
	var result uintptr
	sent, _, callErr := procSendMessageTimeoutW.Call(control, emReplaceSel, undoable,
		uintptr(unsafe.Pointer(content)), smtoAbortIfHung, insertTimeoutMs, uintptr(unsafe.Pointer(&result)))
	if sent == 0 {
		if errors.Is(callErr, errorAccessDenied) {
			return false, nil
		}
		// The text may still arrive: typing it too could double it.
		return true, errors.New("desktop: the text field did not answer; observe it before typing again")
	}
	if after, ok := editorState(control); known && ok && after == before && text != "" {
		return false, nil // the control ignored the message
	}
	return true, nil
}

// editorState is the length of a control's text and its selection: inserting
// text changes at least one of them.
func editorState(control uintptr) (state [2]uintptr, ok bool) {
	for i, message := range []uintptr{wmGetTextLength, emGetSel} {
		sent, _, _ := procSendMessageTimeoutW.Call(control, message, 0, 0,
			smtoAbortIfHung, settleTimeoutMs, uintptr(unsafe.Pointer(&state[i])))
		if sent == 0 {
			return state, false
		}
	}
	return state, true
}
