//go:build windows

package windows

import (
	"context"
	"fmt"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// Multi-line edit controls get the text in one message (insertText). Elsewhere
// text is typed with real key presses wherever the target's keyboard layout has
// the character on a plain or shifted key, and with KEYEVENTF_UNICODE packets
// otherwise.
//
// A packet does not carry its character in the key message: the target looks it
// up when it handles the message, and an application that lags behind (the
// Windows 11 Notepad, for one) then reads the last injected character for every
// packet still queued, so "recenti ci sono." becomes "recenti ........". Real
// keys carry their own key code. Packets are sent one at a time, each after the
// target had the chance to handle the previous one.

const (
	// typeBatchKeys is how many key presses are sent before the target gets a
	// moment to catch up and physical input is checked again.
	typeBatchKeys  = 16
	typeBatchPause = 4 * time.Millisecond
	packetPause    = 2 * time.Millisecond
	// settleTimeoutMs bounds the wait for a target that is not responding.
	settleTimeoutMs = 250

	vkReturn  = 0x0D
	vkShift   = 0x10
	vkControl = 0x11
	vkMenu    = 0x12
	vkCapital = 0x14
	vkLWin    = 0x5B
	vkRWin    = 0x5C

	smtoAbortIfHung = 0x0002
)

var (
	procVkKeyScanExW        = user32.NewProc("VkKeyScanExW")
	procMapVirtualKeyExW    = user32.NewProc("MapVirtualKeyExW")
	procToUnicodeEx         = user32.NewProc("ToUnicodeEx")
	procGetKeyboardLayout   = user32.NewProc("GetKeyboardLayout")
	procGetKeyState         = user32.NewProc("GetKeyState")
	procGetAsyncKeyState    = user32.NewProc("GetAsyncKeyState")
	procGetGUIThreadInfo    = user32.NewProc("GetGUIThreadInfo")
	procSendMessageTimeoutW = user32.NewProc("SendMessageTimeoutW")
)

// layoutKey is a key of a keyboard layout that types one character.
type layoutKey struct {
	vk, scan uint16
	shift    bool
}

// keystroke is the input for one UTF-16 unit or line break.
type keystroke struct {
	inputs []input
	// packet marks a KEYEVENTF_UNICODE injection.
	packet bool
}

// keystrokeFor plans one UTF-16 unit; lookup finds its key, if it has one.
func keystrokeFor(unit uint16, lookup func(uint16) (layoutKey, bool)) keystroke {
	if unit == '\r' || unit == '\n' {
		return keystroke{inputs: []input{
			keyboardEventInput(vkReturn, 0, 0),
			keyboardEventInput(vkReturn, 0, keyEventKeyUp),
		}}
	}
	key, ok := lookup(unit)
	if !ok {
		return keystroke{packet: true, inputs: []input{
			keyboardEventInput(0, unit, keyEventUnicode),
			keyboardEventInput(0, unit, keyEventUnicode|keyEventKeyUp),
		}}
	}
	inputs := []input{
		keyboardEventInput(key.vk, key.scan, 0),
		keyboardEventInput(key.vk, key.scan, keyEventKeyUp),
	}
	if key.shift {
		inputs = []input{
			keyboardEventInput(vkShift, 0, 0),
			inputs[0],
			inputs[1],
			keyboardEventInput(vkShift, 0, keyEventKeyUp),
		}
	}
	return keystroke{inputs: inputs}
}

// typeText types text into the focused control of hwnd, the foreground window.
func typeText(ctx context.Context, hwnd uintptr, text string) error {
	if text == "" {
		return nil
	}
	started := time.Now()
	monitorActive := keyboardMonitor.active()
	if monitorActive && keyboardMonitor.interruptedSince(started) {
		return fmt.Errorf("%w: physical keyboard activity before typing", desktop.ErrUserTakeover)
	}
	focus := focusedWindow(hwnd)
	if inserted, err := insertText(ctx, hwnd, focus, text); inserted || err != nil {
		return err
	}
	layout := windowKeyboardLayout(focus)
	composes := layoutComposes(layout)

	send := func(inputs []input) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if monitorActive && keyboardMonitor.interruptedSince(started) {
			return fmt.Errorf("%w: physical keyboard activity during typing", desktop.ErrUserTakeover)
		}
		return sendInputs(inputs)
	}

	var batch []input
	batched := 0
	realKeys := false
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if err := send(batch); err != nil {
			return err
		}
		batch, batched = batch[:0], 0
		if err := sleepInputContext(ctx, typeBatchPause); err != nil {
			return err
		}
		waitResponsive(focus)
		return nil
	}
	lookup := func(unit uint16) (layoutKey, bool) {
		if !realKeys {
			return layoutKey{}, false
		}
		return lookupLayoutKey(unit, layout)
	}

	for _, unit := range utf16.Encode([]rune(normalizeNewlines(text))) {
		if batched == 0 {
			// Caps Lock or a held modifier would change what a real key does.
			realKeys = !composes && !keyboardStateAltersKeys()
		}
		stroke := keystrokeFor(unit, lookup)
		if stroke.packet {
			if err := flush(); err != nil {
				return err
			}
			if err := send(stroke.inputs); err != nil {
				return err
			}
			if err := settle(ctx, focus); err != nil {
				return err
			}
			continue
		}
		batch = append(batch, stroke.inputs...)
		batched++
		if batched >= typeBatchKeys {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	if err := flush(); err != nil {
		return err
	}
	return settle(ctx, focus)
}

// lookupLayoutKey finds the key that types unit in layout, alone or with Shift.
// AltGr characters are left out (Ctrl+Alt chords can trigger shortcuts), and so
// are dead keys, which wait for the next key.
func lookupLayoutKey(unit uint16, layout uintptr) (layoutKey, bool) {
	if unit < 0x20 || unit == 0x7F {
		return layoutKey{}, false
	}
	ret, _, _ := procVkKeyScanExW.Call(uintptr(unit), layout)
	code := uint16(ret)
	vk, modifiers := code&0xFF, code>>8
	if code == 0xFFFF || modifiers > 1 {
		return layoutKey{}, false
	}
	if vk < 0x60 || vk > 0x6F {
		return layoutKeyTyping(unit, vk, modifiers == 1, layout)
	}
	// A numeric keypad key, which depends on Num Lock (the Italian layout
	// answers so for "."): look for the same character on the main keys.
	for _, keys := range [][2]uint16{{0x30, 0x39}, {0xBA, 0xC0}, {0xDB, 0xDF}, {0xE2, 0xE2}} {
		for vk := keys[0]; vk <= keys[1]; vk++ {
			for _, shift := range []bool{false, true} {
				if key, ok := layoutKeyTyping(unit, vk, shift, layout); ok {
					return key, true
				}
			}
		}
	}
	return layoutKey{}, false
}

// layoutKeyTyping returns the key vk of layout if it types exactly unit.
func layoutKeyTyping(unit, vk uint16, shift bool, layout uintptr) (layoutKey, bool) {
	scan, _, _ := procMapVirtualKeyExW.Call(uintptr(vk), 0, layout)
	if scan == 0 {
		return layoutKey{}, false
	}
	key := layoutKey{vk: vk, scan: uint16(scan), shift: shift}

	var state [256]byte
	if key.shift {
		state[vkShift] = 0x80
	}
	var typed [8]uint16
	const keepKeyboardState = 0x4
	count, _, _ := procToUnicodeEx.Call(
		uintptr(key.vk),
		uintptr(key.scan),
		uintptr(unsafe.Pointer(&state[0])),
		uintptr(unsafe.Pointer(&typed[0])),
		uintptr(len(typed)),
		keepKeyboardState,
		layout,
	)
	if int32(count) != 1 || typed[0] != unit {
		return layoutKey{}, false
	}
	return key, true
}

// layoutComposes reports whether key presses in layout may go through an input
// method, which would turn typed letters into a composition. It goes by the
// language: ImmIsIME also answers yes for plain layouts such as US English.
func layoutComposes(layout uintptr) bool {
	switch layout & 0x3FF { // primary language
	case 0x04, 0x11, 0x12, 0x2A: // Chinese, Japanese, Korean, Vietnamese
		return true
	}
	return false
}

func keyboardStateAltersKeys() bool {
	if caps, _, _ := procGetKeyState.Call(vkCapital); caps&1 != 0 {
		return true
	}
	for _, vk := range []uintptr{vkShift, vkControl, vkMenu, vkLWin, vkRWin} {
		if state, _, _ := procGetAsyncKeyState.Call(vk); state&0x8000 != 0 {
			return true
		}
	}
	return false
}

type guiThreadInfo struct {
	Size      uint32
	Flags     uint32
	Active    uintptr
	Focus     uintptr
	Capture   uintptr
	MenuOwner uintptr
	MoveSize  uintptr
	Caret     uintptr
	CaretRect [4]int32
}

// focusedWindow returns the control with the keyboard focus, else fallback.
func focusedWindow(fallback uintptr) uintptr {
	var info guiThreadInfo
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := procGetGUIThreadInfo.Call(0, uintptr(unsafe.Pointer(&info)))
	if ok == 0 || info.Focus == 0 {
		return fallback
	}
	return info.Focus
}

func windowKeyboardLayout(hwnd uintptr) uintptr {
	thread, _, _ := procGetWindowThreadProcessId.Call(hwnd, 0)
	layout, _, _ := procGetKeyboardLayout.Call(thread)
	return layout
}

// waitResponsive returns once hwnd's thread handles messages again, or after
// settleTimeoutMs.
func waitResponsive(hwnd uintptr) {
	const wmNull = 0
	var result uintptr
	_, _, _ = procSendMessageTimeoutW.Call(
		hwnd, wmNull, 0, 0, smtoAbortIfHung, settleTimeoutMs, uintptr(unsafe.Pointer(&result)),
	)
}

// settle gives hwnd the time to handle the input sent so far. A sent message
// overtakes queued input, so it takes a second one to know that the target came
// back for more after the first.
func settle(ctx context.Context, hwnd uintptr) error {
	for range 2 {
		if err := sleepInputContext(ctx, packetPause); err != nil {
			return err
		}
		waitResponsive(hwnd)
	}
	return nil
}
