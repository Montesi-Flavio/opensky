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
// expected injected position (in the bridge's native screen pixels or points)
// before the action is treated as user takeover.
const PointerTakeoverThresholdPx = 12.0

// PointerDeviationPx returns the Euclidean distance between two pointer
// positions in native screen pixels/points.
func PointerDeviationPx(actualX, actualY, expectedX, expectedY int) float64 {
	return math.Hypot(float64(actualX-expectedX), float64(actualY-expectedY))
}

// PointerTakeover reports whether the actual pointer position has drifted past
// PointerTakeoverThresholdPx from the expected position.
func PointerTakeover(actualX, actualY, expectedX, expectedY int) bool {
	return PointerDeviationPx(actualX, actualY, expectedX, expectedY) > PointerTakeoverThresholdPx
}
