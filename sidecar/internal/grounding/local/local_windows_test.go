//go:build windows

package local

import (
	"context"
	"errors"
	"fmt"
	"image"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"unsafe"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
)

var (
	testUser32 = syscall.NewLazyDLL("user32.dll")
	testGDI32  = syscall.NewLazyDLL("gdi32.dll")
)

func TestGUIDsParse(t *testing.T) {
	g := mustGUID("ff48dba4-60ef-4201-aa87-54103eef594e")
	if g.Data1 != 0xff48dba4 || g.Data2 != 0x60ef || g.Data3 != 0x4201 || g.Data4 != [8]byte{0xaa, 0x87, 0x54, 0x10, 0x3e, 0xef, 0x59, 0x4e} {
		t.Fatalf("mustGUID = %+v", g)
	}
}

func TestOCRScales(t *testing.T) {
	cases := []struct {
		w, h, maxDim int
		want         string
	}{
		{1280, 753, 10000, "[2 4]"},
		{2560, 1440, 10000, "[1 2]"},
		{5000, 3000, 10000, "[1]"},
		{1280, 753, 3000, "[2 2.34375]"},
		{0, 0, 10000, "[]"},
	}
	for _, c := range cases {
		if got := fmt.Sprint(ocrScales(c.w, c.h, c.maxDim)); got != c.want {
			t.Errorf("ocrScales(%d,%d,%d) = %s, want %s", c.w, c.h, c.maxDim, got, c.want)
		}
	}
	img := image.NewRGBA(image.Rect(0, 0, 3, 2))
	img.Pix[0], img.Pix[1], img.Pix[2], img.Pix[3] = 10, 20, 30, 255
	pix, w, h := bgraPixels(img, 2)
	if w != 6 || h != 4 || len(pix) != 6*4*4 || pix[0] != 30 || pix[1] != 20 || pix[2] != 10 || pix[3] != 255 {
		t.Fatalf("bgraPixels = %dx%d first %v", w, h, pix[:4])
	}
}

// renderText draws black labels on white with GDI and returns the image.
func renderText(t *testing.T, width, height int, labels map[string]image.Point) *image.RGBA {
	t.Helper()
	hdc, _, _ := testGDI32.NewProc("CreateCompatibleDC").Call(0)
	if hdc == 0 {
		t.Skip("no GDI device context")
	}
	defer testGDI32.NewProc("DeleteDC").Call(hdc)
	type bitmapInfoHeader struct {
		Size                         uint32
		Width, Height                int32
		Planes, BitCount             uint16
		Compression, SizeImage       uint32
		XPelsPerMeter, YPelsPerMeter int32
		ClrUsed, ClrImportant        uint32
	}
	bmi := struct {
		Header bitmapInfoHeader
		Colors [4]byte
	}{Header: bitmapInfoHeader{Width: int32(width), Height: -int32(height), Planes: 1, BitCount: 32}}
	bmi.Header.Size = uint32(unsafe.Sizeof(bmi.Header))
	var bits uintptr
	hbmp, _, _ := testGDI32.NewProc("CreateDIBSection").Call(hdc, uintptr(unsafe.Pointer(&bmi)), 0, uintptr(unsafe.Pointer(&bits)), 0, 0)
	if hbmp == 0 {
		t.Skip("CreateDIBSection failed")
	}
	defer testGDI32.NewProc("DeleteObject").Call(hbmp)
	old, _, _ := testGDI32.NewProc("SelectObject").Call(hdc, hbmp)
	testGDI32.NewProc("PatBlt").Call(hdc, 0, 0, uintptr(width), uintptr(height), 0x00FF0062) // WHITENESS
	face, _ := syscall.UTF16PtrFromString("Segoe UI")
	font, _, _ := testGDI32.NewProc("CreateFontW").Call(^uintptr(31), 0, 0, 0, 400, 0, 0, 0, 0, 0, 0, 5 /* CLEARTYPE */, 0, uintptr(unsafe.Pointer(face)))
	defer testGDI32.NewProc("DeleteObject").Call(font)
	oldFont, _, _ := testGDI32.NewProc("SelectObject").Call(hdc, font)
	testGDI32.NewProc("SetBkMode").Call(hdc, 1)
	testGDI32.NewProc("SetTextColor").Call(hdc, 0)
	for text, at := range labels {
		u, _ := syscall.UTF16FromString(text)
		testGDI32.NewProc("TextOutW").Call(hdc, uintptr(at.X), uintptr(at.Y), uintptr(unsafe.Pointer(&u[0])), uintptr(len(u)-1))
	}
	testGDI32.NewProc("SelectObject").Call(hdc, oldFont)
	testGDI32.NewProc("SelectObject").Call(hdc, old)
	buf := make([]byte, width*height*4)
	if n, _, _ := testGDI32.NewProc("GetDIBits").Call(hdc, hbmp, 0, uintptr(height), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&bmi)), 0); n == 0 {
		t.Skip("GetDIBits failed")
	}
	img := image.NewRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < width*height; i++ {
		img.Pix[i*4], img.Pix[i*4+1], img.Pix[i*4+2], img.Pix[i*4+3] = buf[i*4+2], buf[i*4+1], buf[i*4], 255
	}
	return img
}

func TestOCRGrounderFindsRenderedText(t *testing.T) {
	img := renderText(t, 900, 320, map[string]image.Point{
		"Annulla":         {X: 40, Y: 40},
		"Conferma ordine": {X: 420, Y: 220},
	})
	// The screenshot covers a window placed at (100,50) and drawn 1:1.
	window := desktop.WindowInfo{Rect: desktop.Rect{X: 100, Y: 50, Width: 900, Height: 320}}
	g := NewOCR()
	res, err := g.Locate(context.Background(), grounding.Request{Query: "Conferma ordine", Image: img, Window: window})
	if err != nil {
		if strings.Contains(err.Error(), "no OCR language") || strings.Contains(err.Error(), "RoGetActivationFactory") {
			t.Skipf("Windows OCR unavailable: %v", err)
		}
		t.Fatal(err)
	}
	b := *res.Bounds
	if b.X < 100+400 || b.X > 100+440 || b.Y < 50+210 || b.Y > 50+240 || b.Width < 150 {
		t.Fatalf("Conferma ordine bounds = %v", b)
	}
	if _, err := g.Locate(context.Background(), grounding.Request{Query: "pulsante Annulla", Image: img, Window: window}); err != nil {
		t.Fatalf("Annulla: %v", err)
	}
	if _, err := g.Locate(context.Background(), grounding.Request{Query: "Pausa", Image: img, Window: window}); !errors.Is(err, grounding.ErrNotFound) {
		t.Fatalf("Pausa: %v", err)
	}
}

// testButtonWindow shows a small tool window holding one push button on a
// thread that pumps its messages, as UI Automation needs.
func testButtonWindow(t *testing.T, label string) (hwnd uintptr, rect desktop.Rect, buttonRect desktop.Rect) {
	t.Helper()
	type result struct {
		parent, button uintptr
	}
	ready := make(chan result, 1)
	stop := make(chan struct{})
	finished := make(chan struct{})
	go func() {
		defer close(finished)
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		create := testUser32.NewProc("CreateWindowExW")
		static, _ := syscall.UTF16PtrFromString("STATIC")
		buttonClass, _ := syscall.UTF16PtrFromString("BUTTON")
		title, _ := syscall.UTF16PtrFromString("dive grounding test")
		text, _ := syscall.UTF16PtrFromString(label)
		const (
			wsPopup, wsVisible, wsChild = 0x80000000, 0x10000000, 0x40000000
			wsExToolWindow, wsExNoActivate = 0x80, 0x08000000
		)
		parent, _, _ := create.Call(wsExToolWindow|wsExNoActivate, uintptr(unsafe.Pointer(static)), uintptr(unsafe.Pointer(title)),
			wsPopup|wsVisible, 60, 60, 360, 160, 0, 0, 0, 0)
		var button uintptr
		if parent != 0 {
			button, _, _ = create.Call(0, uintptr(unsafe.Pointer(buttonClass)), uintptr(unsafe.Pointer(text)),
				wsChild|wsVisible, 180, 90, 140, 40, parent, 0, 0, 0)
		}
		ready <- result{parent, button}
		var msg [64]byte
		peek := testUser32.NewProc("PeekMessageW")
		dispatch := testUser32.NewProc("DispatchMessageW")
		translate := testUser32.NewProc("TranslateMessage")
		for {
			select {
			case <-stop:
				if parent != 0 {
					testUser32.NewProc("DestroyWindow").Call(parent)
				}
				return
			default:
			}
			for {
				got, _, _ := peek.Call(uintptr(unsafe.Pointer(&msg[0])), 0, 0, 0, 1)
				if got == 0 {
					break
				}
				translate.Call(uintptr(unsafe.Pointer(&msg[0])))
				dispatch.Call(uintptr(unsafe.Pointer(&msg[0])))
			}
			testUser32.NewProc("MsgWaitForMultipleObjects").Call(0, 0, 0, 10, 0x04FF)
		}
	}()
	t.Cleanup(func() { close(stop); <-finished })
	r := <-ready
	if r.parent == 0 || r.button == 0 {
		t.Skip("cannot create test windows")
	}
	windowRect := func(h uintptr) desktop.Rect {
		var wr struct{ L, T, R, B int32 }
		testUser32.NewProc("GetWindowRect").Call(h, uintptr(unsafe.Pointer(&wr)))
		return desktop.Rect{X: int(wr.L), Y: int(wr.T), Width: int(wr.R - wr.L), Height: int(wr.B - wr.T)}
	}
	return r.parent, windowRect(r.parent), windowRect(r.button)
}

func TestUIAGrounderFindsButton(t *testing.T) {
	hwnd, rect, button := testButtonWindow(t, "Conferma")
	window := desktop.WindowInfo{ID: fmt.Sprintf("0x%X", hwnd), Rect: rect}
	g := NewUIA()
	res, err := g.Locate(context.Background(), grounding.Request{Query: "pulsante Conferma", Window: window})
	if err != nil {
		t.Fatalf("Locate: %v", err)
	}
	if *res.Bounds != button {
		t.Fatalf("bounds = %v, want the button %v", *res.Bounds, button)
	}
	cx, cy := button.X+button.Width/2, button.Y+button.Height/2
	if res.NormX != grounding.ClampNorm(cx, rect.X, rect.Width) || res.NormY != grounding.ClampNorm(cy, rect.Y, rect.Height) {
		t.Fatalf("norm = %d,%d", res.NormX, res.NormY)
	}
	if _, err := g.Locate(context.Background(), grounding.Request{Query: "Annulla", Window: window}); !errors.Is(err, grounding.ErrNotFound) {
		t.Fatalf("Annulla: %v", err)
	}
	if _, err := g.Locate(context.Background(), grounding.Request{Query: "Conferma", Window: desktop.WindowInfo{ID: "mock-1"}}); !errors.Is(err, grounding.ErrNotFound) {
		t.Fatalf("non-native window id: %v", err)
	}
}
