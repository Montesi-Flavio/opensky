//go:build windows

package windows

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	inputTypeMouse    = 0
	inputTypeKeyboard = 1

	mouseEventMove        = 0x0001
	mouseEventLeftDown    = 0x0002
	mouseEventLeftUp      = 0x0004
	mouseEventRightDown   = 0x0008
	mouseEventRightUp     = 0x0010
	mouseEventMiddleDown  = 0x0020
	mouseEventMiddleUp    = 0x0040
	mouseEventWheel       = 0x0800
	mouseEventHWheel      = 0x1000
	mouseEventVirtualDesk = 0x4000
	mouseEventAbsolute    = 0x8000

	keyEventExtendedKey = 0x0001
	keyEventKeyUp       = 0x0002
	keyEventUnicode     = 0x0004

	wheelDelta = 120

	smXVirtualScreen  = 76
	smYVirtualScreen  = 77
	smCXVirtualScreen = 78
	smCYVirtualScreen = 79
)

var (
	shell32              = syscall.NewLazyDLL("shell32.dll")
	procSendInput        = user32.NewProc("SendInput")
	procGetSystemMetrics = user32.NewProc("GetSystemMetrics")
	procShellExecuteW    = shell32.NewProc("ShellExecuteW")
)

// Win64 INPUT layout: DWORD type + padding + union (32 bytes) = 40 bytes.
type mouseInput struct {
	DX        int32
	DY        int32
	MouseData uint32
	Flags     uint32
	Time      uint32
	_         uint32
	ExtraInfo uintptr
}

type keybdInput struct {
	Vk        uint16
	Scan      uint16
	Flags     uint32
	Time      uint32
	_         uint32
	ExtraInfo uintptr
}

type input struct {
	Type uint32
	_    uint32
	Mi   mouseInput
}

func executeAction(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	if err := ctx.Err(); err != nil {
		return desktop.ActionResult{}, err
	}
	hwnd, err := foregroundTarget(action.WindowID)
	if err != nil {
		return desktop.ActionResult{}, err
	}
	switch action.Type {
	case "click":
		if err := clickAt(ctx, hwnd, action); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "click executed"}, nil
	case "type":
		if err := typeText(ctx, action.Text); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "text typed"}, nil
	case "press":
		if err := pressKeys(ctx, action.Keys); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "keys pressed"}, nil
	case "scroll":
		if err := scrollAt(ctx, hwnd, action); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "scroll executed"}, nil
	case "drag":
		if err := dragAt(ctx, hwnd, action); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "drag executed"}, nil
	case "open_url":
		if err := shellOpen(action.Text, nil); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "url opened"}, nil
	case "open_app":
		if err := shellOpen(action.Text, action.Args); err != nil {
			return desktop.ActionResult{}, err
		}
		return desktop.ActionResult{OK: true, Message: "application opened"}, nil
	default:
		return desktop.ActionResult{}, fmt.Errorf("desktop: unsupported action type %q", action.Type)
	}
}

func foregroundTarget(windowID string) (uintptr, error) {
	foreground, _, _ := procGetForegroundWindow.Call()
	if foreground == 0 {
		return 0, errors.New("desktop: no active window")
	}
	if strings.TrimSpace(windowID) != "" {
		target, err := parseWindowID(windowID)
		if err != nil {
			return 0, err
		}
		if target != foreground {
			return 0, errors.New("desktop: target window is no longer active")
		}
	}
	return foreground, nil
}

func windowScreenPoint(hwnd uintptr, normX, normY int) (int, int, error) {
	rect, err := windowRect(hwnd)
	if err != nil {
		return 0, 0, err
	}
	width := int(rect.Right - rect.Left)
	height := int(rect.Bottom - rect.Top)
	if width <= 0 || height <= 0 {
		return 0, 0, errors.New("desktop: window has invalid dimensions")
	}
	x, y := desktop.WindowToScreen(desktop.Rect{
		X:      int(rect.Left),
		Y:      int(rect.Top),
		Width:  width,
		Height: height,
	}, normX, normY)
	return x, y, nil
}

func virtualScreenBounds() (int, int, int, int, error) {
	get := func(index int) int {
		value, _, _ := procGetSystemMetrics.Call(uintptr(index))
		return int(int32(uint32(value)))
	}
	left := get(smXVirtualScreen)
	top := get(smYVirtualScreen)
	width := get(smCXVirtualScreen)
	height := get(smCYVirtualScreen)
	if width <= 0 || height <= 0 {
		return 0, 0, 0, 0, fmt.Errorf("desktop: invalid virtual screen size %dx%d", width, height)
	}
	return left, top, width, height, nil
}

func mouseMoveInput(absX, absY int) input {
	return mouseEventInput(
		int32(absX),
		int32(absY),
		0,
		mouseEventMove|mouseEventAbsolute|mouseEventVirtualDesk,
	)
}

func screenToVirtualDesktopAbs(x, y int) (int, int, error) {
	left, top, width, height, err := virtualScreenBounds()
	if err != nil {
		return 0, 0, err
	}
	absX, absY := desktop.ScreenToVirtualDesktopAbs(x, y, left, top, width, height)
	return absX, absY, nil
}

func sleepInputContext(ctx context.Context, delay time.Duration) error {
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

type windowsPointerDriver struct{}

func (windowsPointerDriver) Position() (int, int, bool) {
	return rawCursorPosition()
}

func (windowsPointerDriver) MoveTo(x, y int) error {
	absX, absY, err := screenToVirtualDesktopAbs(x, y)
	if err != nil {
		return err
	}
	return sendInputs([]input{mouseMoveInput(absX, absY)})
}

func (windowsPointerDriver) DragTo(_ string, x, y int) error {
	return (windowsPointerDriver{}).MoveTo(x, y)
}

func (windowsPointerDriver) ButtonDown(button string, _, _ int) error {
	downFlag, _, err := mouseButtonFlags(button)
	if err != nil {
		return err
	}
	return sendInputs([]input{mouseEventInput(0, 0, 0, downFlag)})
}

func (windowsPointerDriver) ButtonUp(button string, _, _ int) error {
	_, upFlag, err := mouseButtonFlags(button)
	if err != nil {
		return err
	}
	return sendInputs([]input{mouseEventInput(0, 0, 0, upFlag)})
}

func clickAt(ctx context.Context, hwnd uintptr, action desktop.Action) error {
	x, y, err := windowScreenPoint(hwnd, action.NormX, action.NormY)
	if err != nil {
		return err
	}
	button := strings.ToLower(strings.TrimSpace(action.Button))
	if button == "" {
		button = "left"
	}
	downFlag, upFlag, err := mouseButtonFlags(button)
	if err != nil {
		return err
	}
	count := action.Count
	if count == 0 {
		count = 1
	}
	if count != 1 && count != 2 {
		return fmt.Errorf("desktop: unsupported click count %d", action.Count)
	}
	driver := windowsPointerDriver{}
	if err := desktop.GlidePointer(ctx, driver, x, y, time.Duration(action.DurationMs)*time.Millisecond); err != nil {
		return err
	}
	for i := 0; i < count; i++ {
		if i > 0 {
			if err := sleepInputContext(ctx, 30*time.Millisecond); err != nil {
				return err
			}
			if err := desktop.VerifyPointer(ctx, driver, x, y); err != nil {
				return err
			}
		}
		if err := sendInputs([]input{
			mouseEventInput(0, 0, 0, downFlag),
			mouseEventInput(0, 0, 0, upFlag),
		}); err != nil {
			return err
		}
	}
	return nil
}

func mouseButtonFlags(button string) (uint32, uint32, error) {
	switch button {
	case "left":
		return mouseEventLeftDown, mouseEventLeftUp, nil
	case "right":
		return mouseEventRightDown, mouseEventRightUp, nil
	case "middle":
		return mouseEventMiddleDown, mouseEventMiddleUp, nil
	default:
		return 0, 0, fmt.Errorf("desktop: unsupported mouse button %q", button)
	}
}

func typeText(ctx context.Context, text string) error {
	if text == "" {
		return nil
	}
	started := time.Now()
	monitorActive := keyboardMonitor.active()
	if monitorActive && keyboardMonitor.interruptedSince(started) {
		return fmt.Errorf("%w: physical keyboard activity before typing", desktop.ErrUserTakeover)
	}
	var batch []input
	flush := func() error {
		if len(batch) == 0 {
			return nil
		}
		if monitorActive && keyboardMonitor.interruptedSince(started) {
			return fmt.Errorf("%w: physical keyboard activity during typing", desktop.ErrUserTakeover)
		}
		if err := sendInputs(batch); err != nil {
			return err
		}
		batch = batch[:0]
		if monitorActive {
			// Give the hook thread a brief window to observe physical input
			// between chunks without noticeably slowing normal typing.
			if err := sleepInputContext(ctx, 4*time.Millisecond); err != nil {
				return err
			}
		}
		return nil
	}

	for _, r := range normalizeNewlines(text) {
		if err := ctx.Err(); err != nil {
			return err
		}
		if r == '\r' || r == '\n' {
			batch = append(batch,
				keyboardEventInput(0x0D, 0, 0),
				keyboardEventInput(0x0D, 0, keyEventKeyUp),
			)
		} else {
			for _, unit := range utf16.Encode([]rune{r}) {
				batch = append(batch,
					keyboardEventInput(0, unit, keyEventUnicode),
					keyboardEventInput(0, unit, keyEventUnicode|keyEventKeyUp),
				)
			}
		}
		if len(batch) >= 64 {
			if err := flush(); err != nil {
				return err
			}
		}
	}
	return flush()
}

func pressKeys(ctx context.Context, keys []string) error {
	if len(keys) == 0 {
		return errors.New("desktop: no keys provided")
	}
	parsed := make([]virtualKey, 0, len(keys))
	for _, name := range keys {
		vk, err := lookupKey(name)
		if err != nil {
			return err
		}
		parsed = append(parsed, vk)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if keyboardMonitor.interruptedSince(time.Now()) {
		return fmt.Errorf("%w: physical keyboard activity before pressing keys", desktop.ErrUserTakeover)
	}

	inputs := make([]input, 0, len(parsed)*2)
	for _, key := range parsed {
		var flags uint32
		if key.Extended {
			flags |= keyEventExtendedKey
		}
		inputs = append(inputs, keyboardEventInput(key.Code, 0, flags))
	}
	for i := len(parsed) - 1; i >= 0; i-- {
		flags := uint32(keyEventKeyUp)
		if parsed[i].Extended {
			flags |= keyEventExtendedKey
		}
		inputs = append(inputs, keyboardEventInput(parsed[i].Code, 0, flags))
	}
	return sendInputs(inputs)
}

func scrollAt(ctx context.Context, hwnd uintptr, action desktop.Action) error {
	x, y, err := windowScreenPoint(hwnd, action.NormX, action.NormY)
	if err != nil {
		return err
	}
	amount := action.Amount
	if amount == 0 {
		amount = 3
	}
	if amount < 1 {
		return fmt.Errorf("desktop: invalid scroll amount %d", action.Amount)
	}
	direction := strings.ToLower(strings.TrimSpace(action.Direction))
	var flag uint32
	var delta int32
	switch direction {
	case "up":
		flag = mouseEventWheel
		delta = wheelDelta * int32(amount)
	case "down":
		flag = mouseEventWheel
		delta = -wheelDelta * int32(amount)
	case "right":
		flag = mouseEventHWheel
		delta = wheelDelta * int32(amount)
	case "left":
		flag = mouseEventHWheel
		delta = -wheelDelta * int32(amount)
	default:
		return fmt.Errorf("desktop: unsupported scroll direction %q", action.Direction)
	}
	if err := desktop.GlidePointer(ctx, windowsPointerDriver{}, x, y, time.Duration(action.DurationMs)*time.Millisecond); err != nil {
		return err
	}
	return sendInputs([]input{
		mouseEventInput(0, 0, uint32(delta), flag),
	})
}

func dragAt(ctx context.Context, hwnd uintptr, action desktop.Action) error {
	var mapErr error
	points := desktop.DragScreenPath(action, func(normX, normY int) (int, int) {
		x, y, err := windowScreenPoint(hwnd, normX, normY)
		if err != nil && mapErr == nil {
			mapErr = err
		}
		return x, y
	})
	if mapErr != nil {
		return mapErr
	}
	button := strings.ToLower(strings.TrimSpace(action.Button))
	if button == "" {
		button = "left"
	}
	if _, _, err := mouseButtonFlags(button); err != nil {
		return err
	}
	return desktop.DragPointerPath(ctx, windowsPointerDriver{}, points, button, action.DurationMs, action.GlideMs)
}

func shellOpen(file string, args []string) error {
	if strings.TrimSpace(file) == "" {
		return errors.New("desktop: shell open path is empty")
	}
	operation, err := syscall.UTF16PtrFromString("open")
	if err != nil {
		return err
	}
	filePtr, err := syscall.UTF16PtrFromString(file)
	if err != nil {
		return err
	}
	var paramsPtr *uint16
	if len(args) > 0 {
		quoted := make([]string, len(args))
		for i, arg := range args {
			quoted[i] = quoteWindowsArg(arg)
		}
		paramsPtr, err = syscall.UTF16PtrFromString(strings.Join(quoted, " "))
		if err != nil {
			return err
		}
	}
	var paramsRaw uintptr
	if paramsPtr != nil {
		paramsRaw = uintptr(unsafe.Pointer(paramsPtr))
	}
	result, _, callErr := procShellExecuteW.Call(
		0,
		uintptr(unsafe.Pointer(operation)),
		uintptr(unsafe.Pointer(filePtr)),
		paramsRaw,
		0,
		1, // SW_SHOWNORMAL
	)
	runtime.KeepAlive(operation)
	runtime.KeepAlive(filePtr)
	runtime.KeepAlive(paramsPtr)
	if result <= 32 {
		if callErr != nil && callErr != syscall.Errno(0) {
			return fmt.Errorf("desktop: ShellExecuteW: %w", callErr)
		}
		return fmt.Errorf("desktop: ShellExecuteW failed with code %d", result)
	}
	return nil
}

func quoteWindowsArg(arg string) string {
	if arg == "" {
		return `""`
	}
	if !strings.ContainsAny(arg, " \t\n\v\"") {
		return arg
	}
	var b strings.Builder
	b.WriteByte('"')
	backslashes := 0
	for _, r := range arg {
		if r == '\\' {
			backslashes++
			continue
		}
		if r == '"' {
			b.WriteString(strings.Repeat("\\", backslashes*2+1))
			b.WriteByte('"')
		} else {
			b.WriteString(strings.Repeat("\\", backslashes))
			b.WriteRune(r)
		}
		backslashes = 0
	}
	b.WriteString(strings.Repeat("\\", backslashes*2))
	b.WriteByte('"')
	return b.String()
}

func mouseEventInput(dx, dy int32, mouseData, flags uint32) input {
	return input{
		Type: inputTypeMouse,
		Mi: mouseInput{
			DX:        dx,
			DY:        dy,
			MouseData: mouseData,
			Flags:     flags,
		},
	}
}

func keyboardEventInput(vk, scan uint16, flags uint32) input {
	in := input{Type: inputTypeKeyboard}
	ki := (*keybdInput)(unsafe.Pointer(&in.Mi))
	*ki = keybdInput{
		Vk:    vk,
		Scan:  scan,
		Flags: flags,
	}
	return in
}

func sendInputs(inputs []input) error {
	if len(inputs) == 0 {
		return nil
	}
	size := unsafe.Sizeof(input{})
	if size != 40 {
		return fmt.Errorf("desktop: unsupported INPUT size %d (64-bit Windows required)", size)
	}
	sent, _, err := procSendInput.Call(
		uintptr(len(inputs)),
		uintptr(unsafe.Pointer(&inputs[0])),
		size,
	)
	if int(sent) != len(inputs) {
		if err != nil && err != syscall.Errno(0) {
			return fmt.Errorf("desktop: SendInput: %w", err)
		}
		return fmt.Errorf("desktop: SendInput sent %d of %d events", int(sent), len(inputs))
	}
	return nil
}
