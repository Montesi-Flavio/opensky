//go:build windows

package voice

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	whKeyboardLL = 13

	wmKeyDown    = 0x0100
	wmKeyUp      = 0x0101
	wmSysKeyDown = 0x0104
	wmSysKeyUp   = 0x0105
	wmQuit       = 0x0012

	llkhfInjected = 0x10

	vkShift    = 0x10
	vkControl  = 0x11
	vkEscape   = 0x1B
	vkSpace    = 0x20
	vkLShift   = 0xA0
	vkRShift   = 0xA1
	vkLControl = 0xA2
	vkRControl = 0xA3
)

var (
	pttUser32   = syscall.NewLazyDLL("user32.dll")
	pttKernel32 = syscall.NewLazyDLL("kernel32.dll")

	procSetWindowsHookExW   = pttUser32.NewProc("SetWindowsHookExW")
	procUnhookWindowsHookEx = pttUser32.NewProc("UnhookWindowsHookEx")
	procCallNextHookEx      = pttUser32.NewProc("CallNextHookEx")
	procGetMessageW         = pttUser32.NewProc("GetMessageW")
	procPeekMessageW        = pttUser32.NewProc("PeekMessageW")
	procPostThreadMessageW  = pttUser32.NewProc("PostThreadMessageW")
	procGetCurrentThreadID  = pttKernel32.NewProc("GetCurrentThreadId")
)

type kbdLLHookStruct struct {
	VkCode    uint32
	ScanCode  uint32
	Flags     uint32
	Time      uint32
	ExtraInfo uintptr
}

// winMSG matches the Windows MSG layout used by GetMessageW/PeekMessageW.
type winMSG struct {
	HWnd    uintptr
	Message uint32
	_       uint32
	WParam  uintptr
	LParam  uintptr
	Time    uint32
	X       int32
	Y       int32
}

// StartPTT installs a low-level Windows keyboard hook and emits hold-to-talk
// and double-Esc stop events. The hook never suppresses keys and ignores
// software-injected input.
func StartPTT(ctx context.Context, emit func(PTTEvent)) (func(), error) {
	return startPTT(ctx, emit, true)
}

func startPTT(ctx context.Context, emit func(PTTEvent), ignoreInjected bool) (func(), error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ready := make(chan error, 1)
	stopRequest := make(chan struct{})
	done := make(chan struct{})
	actions := make(chan PTTEvent, 32)

	go func() {
		for ev := range actions {
			if emit != nil {
				emit(ev)
			}
		}
	}()

	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer close(done)
		defer close(actions)

		threadID, _, _ := procGetCurrentThreadID.Call()
		state := NewPTTState(defaultDoubleEscWindow)
		downKeys := make(map[uint32]bool)

		callNext := func(nCode, wParam, lParam uintptr) uintptr {
			result, _, _ := procCallNextHookEx.Call(0, nCode, wParam, lParam)
			return result
		}

		callback := syscall.NewCallback(func(nCode, wParam, lParam uintptr) uintptr {
			if int32(nCode) < 0 {
				return callNext(nCode, wParam, lParam)
			}
			msg := uint32(wParam)
			var down bool
			switch msg {
			case wmKeyDown, wmSysKeyDown:
				down = true
			case wmKeyUp, wmSysKeyUp:
				down = false
			default:
				return callNext(nCode, wParam, lParam)
			}
			kb := (*kbdLLHookStruct)(pointerFromUintptr(lParam))
			vk := kb.VkCode
			repeat := false
			if down {
				if downKeys[vk] {
					repeat = true
				}
				downKeys[vk] = true
			} else {
				downKeys[vk] = false
			}
			events := state.Handle(KeyEvent{
				Key:      translateVirtualKey(vk),
				Down:     down,
				Repeat:   repeat,
				Injected: ignoreInjected && kb.Flags&llkhfInjected != 0,
				At:       time.Now(),
			})
			for _, ev := range events {
				select {
				case actions <- ev:
				default:
					// Never block the hook thread.
				}
			}
			return callNext(nCode, wParam, lParam)
		})

		hook, _, callErr := procSetWindowsHookExW.Call(whKeyboardLL, callback, 0, 0)
		if hook == 0 {
			ready <- fmt.Errorf("voice: SetWindowsHookExW failed: %w", callErr)
			return
		}

		// Force creation of this thread's message queue before exposing the
		// thread ID to the cancellation watcher.
		var msg winMSG
		_, _, _ = procPeekMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0, 0)
		ready <- nil

		go func() {
			select {
			case <-ctx.Done():
			case <-stopRequest:
			}
			_, _, _ = procPostThreadMessageW.Call(threadID, wmQuit, 0, 0)
		}()

		for {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
		}
		_, _, _ = procUnhookWindowsHookEx.Call(hook)
	}()

	if err := <-ready; err != nil {
		<-done
		return nil, err
	}

	var once sync.Once
	stop := func() {
		once.Do(func() { close(stopRequest) })
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	}
	return stop, nil
}

// pointerFromUintptr converts a Windows callback argument to a pointer.
// lParam points to a KBDLLHOOKSTRUCT owned by the OS for the callback duration.
func pointerFromUintptr(value uintptr) unsafe.Pointer {
	return *(*unsafe.Pointer)(unsafe.Pointer(&value))
}

func translateVirtualKey(vk uint32) KeyKind {
	switch vk {
	case vkControl, vkLControl, vkRControl:
		return KeyCtrl
	case vkShift, vkLShift, vkRShift:
		return KeyShift
	case vkSpace:
		return KeySpace
	case vkEscape:
		return KeyEsc
	default:
		return KeyOther
	}
}
