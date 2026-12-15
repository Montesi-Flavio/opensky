//go:build windows

package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"
)

const (
	idNameEdit        = 101
	idIncrementButton = 102
	idCounterStatic   = 103
	idOptionCheck     = 104
	idListBox         = 105
	idNotesEdit       = 106

	wmClose         = 0x0010
	wmDestroy       = 0x0002
	wmCommand       = 0x0111
	wmGetText       = 0x000D
	wmGetTextLength = 0x000E

	bmGetCheck  = 0x00F0
	lbAddString = 0x0180
	lbGetCurSel = 0x0188
	bnClicked   = 0
	lbErr       = -1
)

var (
	user32   = syscall.NewLazyDLL("user32.dll")
	kernel32 = syscall.NewLazyDLL("kernel32.dll")

	procRegisterClassExW    = user32.NewProc("RegisterClassExW")
	procCreateWindowExW     = user32.NewProc("CreateWindowExW")
	procDefWindowProcW      = user32.NewProc("DefWindowProcW")
	procShowWindow          = user32.NewProc("ShowWindow")
	procUpdateWindow        = user32.NewProc("UpdateWindow")
	procGetMessageW         = user32.NewProc("GetMessageW")
	procTranslateMessage    = user32.NewProc("TranslateMessage")
	procDispatchMessageW    = user32.NewProc("DispatchMessageW")
	procPostQuitMessage     = user32.NewProc("PostQuitMessage")
	procDestroyWindow       = user32.NewProc("DestroyWindow")
	procSetWindowTextW      = user32.NewProc("SetWindowTextW")
	procSendMessageW        = user32.NewProc("SendMessageW")
	procGetForegroundWindow = user32.NewProc("GetForegroundWindow")
	procSetForegroundWindow = user32.NewProc("SetForegroundWindow")
	procBringWindowToTop    = user32.NewProc("BringWindowToTop")
	procAttachThreadInput   = user32.NewProc("AttachThreadInput")
	procGetWindowThreadPID  = user32.NewProc("GetWindowThreadProcessId")
	procGetCurrentThreadID  = kernel32.NewProc("GetCurrentThreadId")
	procGetModuleHandleW    = kernel32.NewProc("GetModuleHandleW")
	procLoadCursorW         = user32.NewProc("LoadCursorW")
	procSetFocus            = user32.NewProc("SetFocus")
	procSetWindowLongPtrW   = user32.NewProc("SetWindowLongPtrW")
	procCallWindowProcW     = user32.NewProc("CallWindowProcW")
	procGetKeyState         = user32.NewProc("GetKeyState")
)

type wndClassEx struct {
	Size       uint32
	Style      uint32
	WndProc    uintptr
	ClsExtra   int32
	WndExtra   int32
	Instance   uintptr
	Icon       uintptr
	Cursor     uintptr
	Background uintptr
	MenuName   *uint16
	ClassName  *uint16
	IconSm     uintptr
}

type fixtureState struct {
	Counter   int    `json:"counter"`
	Name      string `json:"name"`
	Notes     string `json:"notes"`
	Option    bool   `json:"option"`
	Selection string `json:"selection"`
	UpdatedAt string `json:"updated_at"`
}

var (
	instance              uintptr
	mainHWND              uintptr
	nameEdit              uintptr
	counterStatic         uintptr
	optionCheck           uintptr
	listBox               uintptr
	notesEdit             uintptr
	listItems             []string
	stateFilePath         string
	counterMu             sync.Mutex
	counterValue          int
	stateWriteMu          sync.Mutex
	updateSignal          = make(chan struct{}, 1)
	wndProcCallback       = syscall.NewCallback(wndProc)
	nameEditProcCallback  = syscall.NewCallback(nameEditProc)
	notesEditProcCallback = syscall.NewCallback(notesEditProc)
	oldNameEditProc       uintptr
	oldNotesEditProc      uintptr
)

func main() {
	runtime.LockOSThread()
	stateFile := flag.String("state", "fixture-state.json", "path to write fixture state JSON")
	flag.Parse()

	absState, err := filepath.Abs(*stateFile)
	if err != nil {
		fmt.Fprintf(os.Stderr, "fixture: resolve state path: %v\n", err)
		os.Exit(1)
	}
	stateFilePath = absState

	instance, _, _ = procGetModuleHandleW.Call(0)
	if err := registerWindowClass(); err != nil {
		fmt.Fprintf(os.Stderr, "fixture: %v\n", err)
		os.Exit(1)
	}
	hwnd, err := createMainWindow()
	if err != nil {
		fmt.Fprintf(os.Stderr, "fixture: %v\n", err)
		os.Exit(1)
	}
	mainHWND = hwnd
	if err := createControls(hwnd); err != nil {
		fmt.Fprintf(os.Stderr, "fixture: %v\n", err)
		procDestroyWindow.Call(hwnd)
		os.Exit(1)
	}

	procShowWindow.Call(hwnd, 1)
	procUpdateWindow.Call(hwnd)
	forceForeground(hwnd)
	procSetFocus.Call(nameEdit)

	initial := captureState()
	_ = writeState(initial)

	stopWriter := make(chan struct{})
	writerDone := make(chan struct{})
	go stateWriter(stopWriter, writerDone, initial)

	var msg [64]byte
	for {
		result, _, _ := procGetMessageW.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0)
		if int32(result) <= 0 {
			break
		}
		procTranslateMessage.Call(uintptr(unsafe.Pointer(&msg[0])))
		procDispatchMessageW.Call(uintptr(unsafe.Pointer(&msg[0])))
	}
	close(stopWriter)
	<-writerDone
}

func registerWindowClass() error {
	className, err := syscall.UTF16PtrFromString("ICodeDiveFixtureWindow")
	if err != nil {
		return err
	}
	cursor, _, _ := procLoadCursorW.Call(0, 32512) // IDC_ARROW
	wc := wndClassEx{
		Size:       uint32(unsafe.Sizeof(wndClassEx{})),
		Style:      0x0003,
		WndProc:    wndProcCallback,
		Instance:   instance,
		Cursor:     cursor,
		Background: 6, // COLOR_WINDOW + 1
		ClassName:  className,
	}
	atom, _, callErr := procRegisterClassExW.Call(uintptr(unsafe.Pointer(&wc)))
	if atom == 0 {
		return fmt.Errorf("RegisterClassExW: %v", callErr)
	}
	runtime.KeepAlive(className)
	return nil
}

func createMainWindow() (uintptr, error) {
	className, _ := syscall.UTF16PtrFromString("ICodeDiveFixtureWindow")
	title, _ := syscall.UTF16PtrFromString("iCode Dive Fixture")
	style := uint32(0x00CF0000 | 0x10000000 | 0x02000000 | 0x04000000) // WS_OVERLAPPEDWINDOW|WS_VISIBLE|WS_CLIPCHILDREN|WS_CLIPSIBLINGS
	hwnd, _, callErr := procCreateWindowExW.Call(
		0,
		uintptr(unsafe.Pointer(className)),
		uintptr(unsafe.Pointer(title)),
		uintptr(style),
		120, 120, 960, 640,
		0, 0, instance, 0,
	)
	runtime.KeepAlive(className)
	runtime.KeepAlive(title)
	if hwnd == 0 {
		return 0, fmt.Errorf("CreateWindowExW: %v", callErr)
	}
	return hwnd, nil
}

func createControls(parent uintptr) error {
	createLabel(parent, "Name", 20, 22, 80, 24)
	var err error
	nameEdit, err = createControl(0x00000200, "EDIT", "", 0x50000000|0x00800000|0x0080, 100, 18, 280, 28, parent, idNameEdit)
	if err != nil {
		return err
	}
	if _, err = createControl(0, "BUTTON", "Increment", 0x50000000|0x00010000, 100, 60, 140, 32, parent, idIncrementButton); err != nil {
		return err
	}
	counterStatic, err = createControl(0, "STATIC", "0", 0x50000000, 260, 64, 80, 24, parent, idCounterStatic)
	if err != nil {
		return err
	}
	optionCheck, err = createControl(0, "BUTTON", "Enable option", 0x50000000|0x00000003, 100, 110, 220, 28, parent, idOptionCheck)
	if err != nil {
		return err
	}

	createLabel(parent, "Items", 20, 155, 80, 24)
	listBox, err = createControl(0x00000200, "LISTBOX", "", 0x50000000|0x00200000|0x00800000|0x0001, 100, 150, 240, 120, parent, idListBox)
	if err != nil {
		return err
	}
	for i := 1; i <= 12; i++ {
		item := fmt.Sprintf("Item %02d", i)
		listItems = append(listItems, item)
		itemPtr, _ := syscall.UTF16PtrFromString(item)
		procSendMessageW.Call(listBox, lbAddString, 0, uintptr(unsafe.Pointer(itemPtr)))
		runtime.KeepAlive(itemPtr)
	}

	createLabel(parent, "Notes", 390, 22, 80, 24)
	notesEdit, err = createControl(0x00000200, "EDIT", "", 0x50000000|0x00200000|0x0004|0x0040|0x1000, 390, 50, 540, 510, parent, idNotesEdit)
	if err != nil {
		return err
	}
	oldNameEditProc = subclassEdit(nameEdit, nameEditProcCallback)
	if oldNameEditProc == 0 {
		return fmt.Errorf("subclass Name edit failed")
	}
	oldNotesEditProc = subclassEdit(notesEdit, notesEditProcCallback)
	if oldNotesEditProc == 0 {
		return fmt.Errorf("subclass Notes edit failed")
	}
	return nil
}

func subclassEdit(hwnd, newProc uintptr) uintptr {
	oldProc, _, _ := procSetWindowLongPtrW.Call(hwnd, ^uintptr(3) /* GWLP_WNDPROC = -4 */, newProc)
	return oldProc
}

func nameEditProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	return editSubclassProc(hwnd, msg, wparam, lparam, oldNameEditProc)
}

func notesEditProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	return editSubclassProc(hwnd, msg, wparam, lparam, oldNotesEditProc)
}

func editSubclassProc(hwnd, msg, wparam, lparam, oldProc uintptr) uintptr {
	const (
		wmKeyDown = 0x0100
		emSetSel  = 0x00B1
		vkControl = 0x11
	)
	if msg == wmKeyDown && wparam == 'A' {
		state, _, _ := procGetKeyState.Call(vkControl)
		if uint16(state)&0x8000 != 0 {
			procSendMessageW.Call(hwnd, emSetSel, 0, ^uintptr(0))
			return 0
		}
	}
	if oldProc == 0 {
		result, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
		return result
	}
	result, _, _ := procCallWindowProcW.Call(oldProc, hwnd, msg, wparam, lparam)
	return result
}

func createLabel(parent uintptr, text string, x, y, width, height int) {
	_, _ = createControl(0, "STATIC", text, 0x50000000, x, y, width, height, parent, 0)
}

func createControl(exStyle uint32, className, text string, style uint32, x, y, width, height int, parent, id uintptr) (uintptr, error) {
	classPtr, err := syscall.UTF16PtrFromString(className)
	if err != nil {
		return 0, err
	}
	textPtr, err := syscall.UTF16PtrFromString(text)
	if err != nil {
		return 0, err
	}
	ctrl, _, callErr := procCreateWindowExW.Call(
		uintptr(exStyle),
		uintptr(unsafe.Pointer(classPtr)),
		uintptr(unsafe.Pointer(textPtr)),
		uintptr(style),
		uintptr(x), uintptr(y), uintptr(width), uintptr(height),
		parent, id, instance, 0,
	)
	runtime.KeepAlive(classPtr)
	runtime.KeepAlive(textPtr)
	if ctrl == 0 {
		return 0, fmt.Errorf("CreateWindowExW(%s): %v", className, callErr)
	}
	return ctrl, nil
}

func forceForeground(hwnd uintptr) {
	fg, _, _ := procGetForegroundWindow.Call()
	fgThread, _, _ := procGetWindowThreadPID.Call(fg, 0)
	curThread, _, _ := procGetCurrentThreadID.Call()
	attached := false
	if fgThread != 0 && fgThread != curThread {
		if ok, _, _ := procAttachThreadInput.Call(curThread, fgThread, 1); ok != 0 {
			attached = true
		}
	}
	procShowWindow.Call(hwnd, 1)
	procBringWindowToTop.Call(hwnd)
	procSetForegroundWindow.Call(hwnd)
	if attached {
		procAttachThreadInput.Call(curThread, fgThread, 0)
	}
}

func wndProc(hwnd, msg, wparam, lparam uintptr) uintptr {
	switch msg {
	case wmCommand:
		id := int(wparam & 0xFFFF)
		code := int((wparam >> 16) & 0xFFFF)
		if id == idIncrementButton && code == bnClicked {
			counterMu.Lock()
			counterValue++
			current := counterValue
			counterMu.Unlock()
			setCounterText(current)
		}
		signalUpdate()
		result, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
		return result
	case wmClose:
		_ = writeState(captureState())
		procDestroyWindow.Call(hwnd)
		return 0
	case wmDestroy:
		procPostQuitMessage.Call(0)
		return 0
	default:
		result, _, _ := procDefWindowProcW.Call(hwnd, msg, wparam, lparam)
		return result
	}
}

func setCounterText(value int) {
	text := fmt.Sprintf("%d", value)
	textPtr, _ := syscall.UTF16PtrFromString(text)
	procSetWindowTextW.Call(counterStatic, uintptr(unsafe.Pointer(textPtr)))
	runtime.KeepAlive(textPtr)
}

func signalUpdate() {
	select {
	case updateSignal <- struct{}{}:
	default:
	}
}

func stateWriter(stop <-chan struct{}, done chan<- struct{}, initial fixtureState) {
	defer close(done)
	last := initial
	ticker := time.NewTicker(50 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-updateSignal:
		case <-ticker.C:
		}
		current := captureState()
		if statesEqual(current, last) {
			continue
		}
		current.UpdatedAt = time.Now().UTC().Format(time.RFC3339)
		if err := writeState(current); err == nil {
			last = current
		}
	}
}

func statesEqual(a, b fixtureState) bool {
	return a.Counter == b.Counter &&
		a.Name == b.Name &&
		a.Notes == b.Notes &&
		a.Option == b.Option &&
		a.Selection == b.Selection
}

func captureState() fixtureState {
	counterMu.Lock()
	counter := counterValue
	counterMu.Unlock()
	option := false
	if v, _, _ := procSendMessageW.Call(optionCheck, bmGetCheck, 0, 0); int(v) == 1 {
		option = true
	}
	selection := ""
	if v, _, _ := procSendMessageW.Call(listBox, lbGetCurSel, 0, 0); int(int32(uint32(v))) != lbErr {
		index := int(int32(uint32(v)))
		if index >= 0 && index < len(listItems) {
			selection = listItems[index]
		}
	}
	return fixtureState{
		Counter:   counter,
		Name:      controlText(nameEdit),
		Notes:     controlText(notesEdit),
		Option:    option,
		Selection: selection,
		UpdatedAt: time.Now().UTC().Format(time.RFC3339),
	}
}

func controlText(hwnd uintptr) string {
	length, _, _ := procSendMessageW.Call(hwnd, wmGetTextLength, 0, 0)
	if length == 0 {
		return ""
	}
	buf := make([]uint16, int(length)+1)
	copied, _, _ := procSendMessageW.Call(hwnd, wmGetText, uintptr(len(buf)), uintptr(unsafe.Pointer(&buf[0])))
	if copied == 0 {
		return ""
	}
	return syscall.UTF16ToString(buf[:int(copied)])
}

func writeState(state fixtureState) error {
	stateWriteMu.Lock()
	defer stateWriteMu.Unlock()
	data, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(stateFilePath), 0o755); err != nil {
		return err
	}
	tmp := stateFilePath + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, stateFilePath); err != nil {
		_ = os.Remove(stateFilePath)
		return os.Rename(tmp, stateFilePath)
	}
	return nil
}
