package desktop

import "testing"

func TestNormalizeToWindowPixel(t *testing.T) {
	tests := []struct {
		norm int
		size int
		want int
	}{
		{0, 101, 0},
		{500, 101, 50},
		{1000, 101, 100},
		{-10, 101, 0},
		{2000, 101, 100},
		{500, 1, 0},
		{500, 0, 0},
		{500, 11, 5},
		{1000, 1442, 1441},
		{0, 1442, 0},
	}
	for _, tt := range tests {
		if got := NormalizeToWindowPixel(tt.norm, tt.size); got != tt.want {
			t.Errorf("NormalizeToWindowPixel(%d, %d) = %d, want %d", tt.norm, tt.size, got, tt.want)
		}
	}
}

func TestWindowToScreen(t *testing.T) {
	rect := Rect{X: 100, Y: 50, Width: 101, Height: 51}
	tests := []struct {
		nx, ny       int
		wantX, wantY int
	}{
		{0, 0, 100, 50},
		{500, 500, 150, 75},
		{1000, 1000, 200, 100},
	}
	for _, tt := range tests {
		x, y := WindowToScreen(rect, tt.nx, tt.ny)
		if x != tt.wantX || y != tt.wantY {
			t.Errorf("WindowToScreen(%d,%d) = (%d,%d), want (%d,%d)", tt.nx, tt.ny, x, y, tt.wantX, tt.wantY)
		}
	}
}

func TestScreenToVirtualDesktopAbs(t *testing.T) {
	// Virtual desktop from (-1920,-200) with size 3840x1200.
	left, top, width, height := -1920, -200, 3840, 1200

	x, y := ScreenToVirtualDesktopAbs(-1920, -200, left, top, width, height)
	if x != 0 || y != 0 {
		t.Fatalf("top-left = (%d,%d), want (0,0)", x, y)
	}
	x, y = ScreenToVirtualDesktopAbs(1919, 999, left, top, width, height)
	if x != 65535 || y != 65535 {
		t.Fatalf("bottom-right = (%d,%d), want (65535,65535)", x, y)
	}
	x, y = ScreenToVirtualDesktopAbs(-5000, 5000, left, top, width, height)
	if x != 0 || y != 65535 {
		t.Fatalf("clamped = (%d,%d), want (0,65535)", x, y)
	}
	x, y = ScreenToVirtualDesktopAbs(0, 0, 0, 0, 1, 1)
	if x != 0 || y != 0 {
		t.Fatalf("degenerate = (%d,%d), want (0,0)", x, y)
	}
}
