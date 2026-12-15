//go:build windows

package voice

import (
	"context"
	"os"
	"syscall"
	"testing"
	"time"
)

var procKeybdEvent = syscall.NewLazyDLL("user32.dll").NewProc("keybd_event")

func injectKey(vk byte, up bool) {
	flags := uintptr(0)
	if up {
		flags = 0x0002 // KEYEVENTF_KEYUP
	}
	_, _, _ = procKeybdEvent.Call(uintptr(vk), 0, flags, 0)
}

func TestTranslateVirtualKey(t *testing.T) {
	cases := map[uint32]KeyKind{
		vkControl:  KeyCtrl,
		vkLControl: KeyCtrl,
		vkRControl: KeyCtrl,
		vkShift:    KeyShift,
		vkLShift:   KeyShift,
		vkRShift:   KeyShift,
		vkSpace:    KeySpace,
		vkEscape:   KeyEsc,
		0x41:       KeyOther,
	}
	for vk, want := range cases {
		if got := translateVirtualKey(vk); got != want {
			t.Errorf("translateVirtualKey(%#x) = %q, want %q", vk, got, want)
		}
	}
}

func TestStartPTTStartStopOnWindows(t *testing.T) {
	events := make(chan PTTEvent, 8)
	stop, err := StartPTT(context.Background(), func(ev PTTEvent) {
		events <- ev
	})
	if err != nil {
		t.Fatalf("StartPTT(): %v", err)
	}
	time.Sleep(50 * time.Millisecond)
	done := make(chan struct{})
	go func() {
		stop()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("StartPTT stop timed out")
	}
}

// TestPTTInjectedHookDispatch uses software-injected keys to exercise the
// real Windows hook callback, key translation, and action dispatch. The
// production StartPTT entry point still ignores injected input.
func TestPTTInjectedHookDispatch(t *testing.T) {
	if os.Getenv("ICODE_DIVE_PTT_INJECTION_TEST") != "1" {
		t.Skip("set ICODE_DIVE_PTT_INJECTION_TEST=1 to inject global test keys")
	}
	events := make(chan PTTEvent, 16)
	stop, err := startPTT(context.Background(), func(ev PTTEvent) {
		events <- ev
	}, false)
	if err != nil {
		t.Fatalf("startPTT(): %v", err)
	}
	defer stop()
	time.Sleep(80 * time.Millisecond)

	injectKey(0x11, false) // Ctrl down
	injectKey(0x10, false) // Shift down
	time.Sleep(20 * time.Millisecond)
	injectKey(0x20, false) // Space down
	time.Sleep(50 * time.Millisecond)
	injectKey(0x20, true) // Space up
	injectKey(0x10, true)
	injectKey(0x11, true)

	expect := func(want string) {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case ev := <-events:
				if ev.Action == want {
					return
				}
				t.Logf("ignoring event %+v while waiting for %q", ev, want)
			case <-deadline:
				t.Fatalf("timed out waiting for PTT action %q", want)
			}
		}
	}
	expect(ActionPressed)
	expect(ActionReleased)

	// Double Esc produces stop; leave enough time for the second keydown.
	injectKey(0x1B, false)
	injectKey(0x1B, true)
	time.Sleep(80 * time.Millisecond)
	injectKey(0x1B, false)
	injectKey(0x1B, true)
	expect(ActionStop)
}
