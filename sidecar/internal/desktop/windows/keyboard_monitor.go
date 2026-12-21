//go:build windows

package windows

import (
	"runtime"
	"sync"
	"sync/atomic"
	"syscall"
	"time"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	whKeyboardLL         = 13
	wmKeyDown            = 0x0100
	wmSysKeyDown         = 0x0104
	llkhfInjected        = 0x00000010
	llkhfLowerILInjected = 0x00000002
)

var (
	procSetWindowsHookExW   = user32.NewProc("SetWindowsHookExW")
	procCallNextHookEx      = user32.NewProc("CallNextHookEx")
	procUnhookWindowsHookEx = user32.NewProc("UnhookWindowsHookEx")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
)

type keyboardHookStruct struct {
	VkCode    uint32
	ScanCode  uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

type windowsMSG struct {
	HWnd     uintptr
	Message  uint32
	WParam   uintptr
	LParam   uintptr
	Time     uint32
	Pt       struct{ X, Y int32 }
	LPrivate uint32
}

var lastPhysicalKeyUnixNano atomic.Int64

func noteKeyboardHookEvent(wParam uintptr, flags uint32) {
	if wParam != wmKeyDown && wParam != wmSysKeyDown {
		return
	}
	// Ignore events injected by our own SendInput or other automation;
	// only physical keyboard input counts as user takeover.
	if flags&(llkhfInjected|llkhfLowerILInjected) != 0 {
		return
	}
	lastPhysicalKeyUnixNano.Store(time.Now().UnixNano())
}

func keyboardHookProc(nCode uintptr, wParam uintptr, lParam unsafe.Pointer) uintptr {
	if int32(nCode) >= 0 && lParam != nil {
		info := (*keyboardHookStruct)(lParam)
		noteKeyboardHookEvent(wParam, info.Flags)
	}
	result, _, _ := procCallNextHookEx.Call(0, nCode, wParam, uintptr(lParam))
	return result
}

var keyboardHookCallback = syscall.NewCallback(keyboardHookProc)

// physicalKeyboardMonitor lazily installs a low-level keyboard hook on a
// dedicated message-loop thread and records only the timestamp of physical
// keydown events (never key codes). It degrades to unavailable if the hook
// cannot be installed.
type physicalKeyboardMonitor struct {
	startOnce sync.Once
	ready     chan struct{}
	available atomic.Bool
}

var keyboardMonitor = &physicalKeyboardMonitor{ready: make(chan struct{})}

func (m *physicalKeyboardMonitor) ensureStarted() {
	m.startOnce.Do(func() {
		go m.run()
	})
	<-m.ready
}

func (m *physicalKeyboardMonitor) run() {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hmod, _, _ := procGetModuleHandleW.Call(0)
	hook, _, _ := procSetWindowsHookExW.Call(whKeyboardLL, keyboardHookCallback, hmod, 0)
	if hook == 0 {
		close(m.ready)
		return
	}
	m.available.Store(true)
	close(m.ready)
	var msg windowsMSG
	for {
		ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) <= 0 {
			break
		}
		_, _, _ = procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg)))
		_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
	}
	_, _, _ = procUnhookWindowsHookEx.Call(hook)
}

func (m *physicalKeyboardMonitor) active() bool {
	m.ensureStarted()
	return m.available.Load()
}

func (m *physicalKeyboardMonitor) interruptedSince(started time.Time) bool {
	if !m.active() {
		return false
	}
	lastNano := lastPhysicalKeyUnixNano.Load()
	if lastNano == 0 {
		return false
	}
	return desktop.KeyboardActivityInterrupts(time.Unix(0, lastNano), started)
}
