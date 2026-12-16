//go:build linux

package linux

import (
	"testing"
)

func TestX11ImageToRGBA(t *testing.T) {
	// 2x1 pixels in BGRX layout: red, then blue.
	data := []byte{0x00, 0x00, 0xff, 0x00, 0xff, 0x00, 0x00, 0x00}
	img, err := x11ImageToRGBA(data, 2, 1, 4, 8, 0xff0000, 0x00ff00, 0x0000ff)
	if err != nil {
		t.Fatalf("x11ImageToRGBA: %v", err)
	}
	if got := img.RGBAAt(0, 0); got.R != 255 || got.G != 0 || got.B != 0 || got.A != 255 {
		t.Fatalf("first pixel = %+v, want opaque red", got)
	}
	if got := img.RGBAAt(1, 0); got.R != 0 || got.G != 0 || got.B != 255 || got.A != 255 {
		t.Fatalf("second pixel = %+v, want opaque blue", got)
	}
}

func TestX11ImageToRGBAShortBuffer(t *testing.T) {
	if _, err := x11ImageToRGBA([]byte{1, 2, 3}, 2, 2, 4, 8, 0xff0000, 0x00ff00, 0x0000ff); err == nil {
		t.Fatal("expected error for short buffer")
	}
}

func TestUnicodeKeysym(t *testing.T) {
	if got := unicodeKeysym('a'); got != 0x61 {
		t.Fatalf("ASCII keysym = %#x, want 0x61", got)
	}
	if got := unicodeKeysym('中'); got != 0x01004e2d {
		t.Fatalf("CJK keysym = %#x, want 0x01004e2d", got)
	}
}

func TestParseWindowID(t *testing.T) {
	win, err := parseWindowID("0x1A2B")
	if err != nil || win != 0x1A2B {
		t.Fatalf("parseWindowID = %#x, %v", win, err)
	}
	if got := formatWindowID(0x1A2B); got != "0x1A2B" {
		t.Fatalf("formatWindowID = %q", got)
	}
	if _, err := parseWindowID("nope"); err == nil {
		t.Fatal("expected error for invalid window id")
	}
}
