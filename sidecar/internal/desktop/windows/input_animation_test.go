//go:build windows

package windows

import "testing"

func TestPointerEasingEndpointsAndMonotonicity(t *testing.T) {
	if got := easeOutCubic(0); got != 0 {
		t.Fatalf("easeOutCubic(0) = %v, want 0", got)
	}
	if got := easeOutCubic(1); got != 1 {
		t.Fatalf("easeOutCubic(1) = %v, want 1", got)
	}
	if got := easeInOutCubic(0); got != 0 {
		t.Fatalf("easeInOutCubic(0) = %v, want 0", got)
	}
	if got := easeInOutCubic(0.5); got != 0.5 {
		t.Fatalf("easeInOutCubic(0.5) = %v, want 0.5", got)
	}
	if got := easeInOutCubic(1); got != 1 {
		t.Fatalf("easeInOutCubic(1) = %v, want 1", got)
	}
	prevOut := -1.0
	prevInOut := -1.0
	for i := 0; i <= 20; i++ {
		x := float64(i) / 20
		out := easeOutCubic(x)
		inOut := easeInOutCubic(x)
		if out < prevOut || out < 0 || out > 1 {
			t.Fatalf("easeOutCubic(%v) not monotonic in [0,1]: %v after %v", x, out, prevOut)
		}
		if inOut < prevInOut || inOut < 0 || inOut > 1 {
			t.Fatalf("easeInOutCubic(%v) not monotonic in [0,1]: %v after %v", x, inOut, prevInOut)
		}
		prevOut = out
		prevInOut = inOut
	}
}
