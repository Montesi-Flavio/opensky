//go:build windows

package windows

import (
	"context"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// hiddenEdit creates a text control in a window that is never shown, on a thread
// that handles its messages, with the caret at the given position.
func hiddenEdit(t *testing.T, className, text string, style uintptr, selStart, selEnd int) uintptr {
	t.Helper()
	const (
		wsPopup  = 0x80000000
		emSetSel = 0x00B1
		wmQuit   = 0x0012
	)
	create := user32.NewProc("CreateWindowExW")
	send := user32.NewProc("SendMessageW")
	destroy := user32.NewProc("DestroyWindow")
	post := user32.NewProc("PostThreadMessageW")
	threadID := kernel32.NewProc("GetCurrentThreadId")
	class, _ := syscall.UTF16PtrFromString(className)
	content, _ := syscall.UTF16PtrFromString(text)

	type created struct{ hwnd, thread uintptr }
	ready := make(chan created, 1)
	stopped := make(chan struct{})
	go func() {
		defer close(stopped)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		hwnd, _, _ := create.Call(0, uintptr(unsafe.Pointer(class)), uintptr(unsafe.Pointer(content)),
			wsPopup|style, 0, 0, 400, 200, 0, 0, 0, 0)
		thread, _, _ := threadID.Call()
		if hwnd != 0 {
			_, _, _ = send.Call(hwnd, emSetSel, uintptr(selStart), uintptr(selEnd))
		}
		ready <- created{hwnd, thread}
		var msg windowsMSG
		for hwnd != 0 {
			ret, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
			if int32(ret) <= 0 {
				break
			}
			_, _, _ = procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg)))
		}
		_, _, _ = destroy.Call(hwnd)
	}()
	window := <-ready
	if window.hwnd == 0 {
		t.Skip("no window station to create a text control in")
	}
	t.Cleanup(func() {
		_, _, _ = post.Call(window.thread, wmQuit, 0, 0)
		<-stopped
	})
	return window.hwnd
}

func readWindowText(t *testing.T, hwnd uintptr, maxChars int) desktop.FocusedText {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	got, err := onUIAThread(ctx, func(automation unsafe.Pointer) (desktop.FocusedText, error) {
		var elem unsafe.Pointer
		if comFailed(comCall(automation, vtElementFromHandle, hwnd, uintptr(unsafe.Pointer(&elem)))) || elem == nil {
			return desktop.FocusedText{}, errNoFocusedText
		}
		defer comCall(elem, vtRelease)
		return readElementText(elem, maxChars)
	})
	if err != nil {
		t.Fatalf("read text: %v", err)
	}
	return got
}

func TestReadElementTextStopsAtTheCaret(t *testing.T) {
	// RichEdit is what Notepad and many other editors are built on.
	if err := syscall.NewLazyDLL("Msftedit.dll").Load(); err != nil {
		t.Skipf("RichEdit is not available: %v", err)
	}
	const (
		richEdit    = "RICHEDIT50W"
		esMultiline = 0x0004
	)
	// RichEdit counts a line break as one character.
	caret := len([]rune("Prima riga\nPerché è"))
	got := readWindowText(t, hiddenEdit(t, richEdit, "Prima riga\r\nPerché è così, 漢字.", esMultiline, caret, caret+5), 200)
	if got.Sensitive {
		t.Fatal("a plain field was reported as sensitive")
	}
	lines := strings.FieldsFunc(got.Text, func(r rune) bool { return r == '\r' || r == '\n' })
	if len(lines) != 2 || lines[0] != "Prima riga" || lines[1] != "Perché è" {
		t.Fatalf("text = %q (role %s), want the two lines up to the caret", got.Text, got.Role)
	}
	short := readWindowText(t, hiddenEdit(t, richEdit, "uno due tre", esMultiline, 11, 11), 3)
	if short.Text != "tre" {
		t.Fatalf("bounded text = %q, want %q", short.Text, "tre")
	}
}

func TestReadElementTextFallsBackToTheValue(t *testing.T) {
	got := readWindowText(t, hiddenEdit(t, "EDIT", "uno due tre", 0, 3, 3), 200)
	if got.Role != "textfield" || !strings.HasPrefix(got.Text, "uno") {
		t.Fatalf("plain edit control = %+v", got)
	}
}

func TestReadElementTextNeverReadsPasswords(t *testing.T) {
	const esPassword = 0x0020
	got := readWindowText(t, hiddenEdit(t, "EDIT", "segreto", esPassword, 7, 7), 200)
	if !got.Sensitive || got.Text != "" {
		t.Fatalf("password field = %+v, want sensitive and no text", got)
	}
}
