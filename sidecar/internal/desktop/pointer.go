package desktop

import (
	"errors"
	"math"
)

// ErrUserTakeover is returned when physical user input interrupts an AI
// pointer action (click/scroll glide or drag). Tools map it to a cancelled
// result so the model stops and waits for the user.
var ErrUserTakeover = errors.New("desktop: user took over input")

// PointerTakeoverThresholdPx is how far the real cursor may drift from the
// expected injected position before the action is treated as user takeover.
const PointerTakeoverThresholdPx = 12.0

// PointerDeviationPx converts two virtual-desktop absolute coordinates
// (0..65535 as used by SendInput MOUSEEVENTF_ABSOLUTE|MOUSEEVENTF_VIRTUALDESK)
// back to screen pixels and returns their Euclidean distance.
func PointerDeviationPx(actualX, actualY, expectedX, expectedY, virtualWidth, virtualHeight int) float64 {
	if virtualWidth <= 1 || virtualHeight <= 1 {
		return 0
	}
	dx := float64(actualX-expectedX) * float64(virtualWidth-1) / float64(virtualDesktopMax)
	dy := float64(actualY-expectedY) * float64(virtualHeight-1) / float64(virtualDesktopMax)
	return math.Hypot(dx, dy)
}

// PointerTakeover reports whether the actual virtual-desktop pointer position
// has drifted past PointerTakeoverThresholdPx from the expected position.
func PointerTakeover(actualX, actualY, expectedX, expectedY, virtualWidth, virtualHeight int) bool {
	return PointerDeviationPx(actualX, actualY, expectedX, expectedY, virtualWidth, virtualHeight) >
		PointerTakeoverThresholdPx
}
