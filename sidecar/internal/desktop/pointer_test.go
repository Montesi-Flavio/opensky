package desktop

import "testing"

func TestPointerDeviationAndTakeover(t *testing.T) {
	if got := PointerDeviationPx(100, 200, 100, 200); got != 0 {
		t.Fatalf("identical positions deviation = %v, want 0", got)
	}
	if PointerTakeover(100, 200, 100, 200) {
		t.Fatal("identical positions must not trigger takeover")
	}
	if got := PointerDeviationPx(103, 204, 100, 200); got != 5 {
		t.Fatalf("3-4-5 deviation = %v, want 5", got)
	}
	if PointerTakeover(103, 204, 100, 200) {
		t.Fatalf("5px deviation should not trigger takeover")
	}
	if !PointerTakeover(120, 200, 100, 200) {
		t.Fatalf("20px deviation should trigger takeover (deviation=%v)", PointerDeviationPx(120, 200, 100, 200))
	}
}
