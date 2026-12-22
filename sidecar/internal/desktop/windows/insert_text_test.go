//go:build windows

package windows

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"unsafe"
)

func TestTakesInsertedText(t *testing.T) {
	for _, tc := range []struct {
		class string
		style uintptr
		want  bool
	}{
		{"RichEditD2DPT", 0x50000104, true}, // Windows 11 Notepad
		{"Edit", esMultiline, true},
		{"Edit", 0, false},
		{"RICHEDIT50W", esMultiline | esReadOnly, false},
		{"Edit", esMultiline | wsDisabled, false},
		{"Chrome_RenderWidgetHostHWND", esMultiline, false},
	} {
		if got := takesInsertedText(tc.class, tc.style); got != tc.want {
			t.Errorf("takesInsertedText(%q, %#x) = %v", tc.class, tc.style, got)
		}
	}
}

const editorHelperEnv = "ICODE_DIVE_TEST_EDITOR"

// TestEditorHelper is the other process of TestInsertText: it owns a window
// that is never shown, with one text control in it.
func TestEditorHelper(t *testing.T) {
	class := os.Getenv(editorHelperEnv)
	if class == "" {
		t.Skip("helper process")
	}
	runtime.LockOSThread()
	if err := syscall.NewLazyDLL("msftedit.dll").Load(); err != nil {
		t.Fatal(err)
	}
	create := func(class string, style, parent uintptr) uintptr {
		name, _ := syscall.UTF16PtrFromString(class)
		hwnd, _, err := user32.NewProc("CreateWindowExW").Call(0, uintptr(unsafe.Pointer(name)), 0, style, 0, 0, 400, 300, parent, 0, 0, 0)
		if hwnd == 0 {
			t.Fatalf("CreateWindowEx %s: %v", class, err)
		}
		return hwnd
	}
	const wsChild = 0x40000000
	parent := create("Static", 0, 0)
	fmt.Printf("windows %d %d\n", parent, create(class, wsChild|esMultiline, parent))
	var msg [64]byte
	for {
		if got, _, _ := user32.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0); int32(got) <= 0 {
			return
		}
		user32.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg[0])))
	}
}

func TestInsertText(t *testing.T) {
	for _, class := range []string{"Edit", "RICHEDIT50W"} {
		t.Run(class, func(t *testing.T) {
			helper := exec.Command(os.Args[0], "-test.run=^TestEditorHelper$")
			helper.Env = append(os.Environ(), editorHelperEnv+"="+class)
			out, err := helper.StdoutPipe()
			if err != nil {
				t.Fatal(err)
			}
			if err := helper.Start(); err != nil {
				t.Fatal(err)
			}
			defer func() { _ = helper.Process.Kill(); _ = helper.Wait() }()
			line, _ := bufio.NewReader(out).ReadString('\n')
			fields := strings.Fields(line)
			if len(fields) != 3 {
				t.Skipf("no %s control here: %q", class, line)
			}
			parent, _ := strconv.ParseUint(fields[1], 10, 64)
			control, _ := strconv.ParseUint(fields[2], 10, 64)

			const text = "Riassunto email: Città 漢 😀\n- Google: Aggiornamento delle impostazioni.\n- Fine"
			for _, part := range []string{text, "!"} {
				if ok, err := insertText(context.Background(), uintptr(parent), uintptr(control), part); !ok || err != nil {
					t.Fatalf("insertText = %v, %v", ok, err)
				}
			}
			const wmGetText = 0x000D
			buf := make([]uint16, 1024)
			var n uintptr
			procSendMessageTimeoutW.Call(uintptr(control), wmGetText, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])),
				smtoAbortIfHung, 2000, uintptr(unsafe.Pointer(&n)))
			if got := normalizeNewlines(syscall.UTF16ToString(buf)); got != text+"!" {
				t.Fatalf("the control has %q", got)
			}
			if ok, _ := insertText(context.Background(), uintptr(control), uintptr(control), "x"); ok {
				t.Fatal("inserted into a control of another window")
			}
		})
	}
}
