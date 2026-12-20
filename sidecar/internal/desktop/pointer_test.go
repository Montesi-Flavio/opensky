package desktop

import "testing"

func TestPointerDeviationAndTakeover(t *testing.T) {
	const width, height = 1920, 1080
	if got := PointerDeviationPx(1000, 2000, 1000, 2000, width, height); got != 0 {
		t.Fatalf("identical positions deviation = %v, want 0", got)
	}
	if PointerTakeover(1000, 2000, 1000, 2000, width, height) {
		t.Fatal("identical positions must not trigger takeover")
	}
	// 5 pixels on the virtual desktop width stays below the 12px threshold.
	small := int(5 * virtualDesktopMax / (width - 1))
	if PointerTakeover(1000+small, 2000, 1000, 2000, width, height) {
		t.Fatalf("5px deviation should not trigger takeover (deviation=%v)", PointerDeviationPx(1000+small, 2000, 1000, 2000, width, height))
	}
	// 20 pixels on the vertical axis triggers takeover.
	large := int(20 * virtualDesktopMax / (height - 1))
	if !PointerTakeover(1000, 2000+large, 1000, 2000, width, height) {
		t.Fatalf("20px deviation should trigger takeover (deviation=%v)", PointerDeviationPx(1000, 2000+large, 1000, 2000, width, height))
	}
	if got := PointerDeviationPx(0, 0, 100, 100, 0, 0); got != 0 {
		t.Fatalf("invalid virtual size deviation = %v, want 0", got)
	}
}
