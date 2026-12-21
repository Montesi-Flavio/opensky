package desktop

import "time"

// KeyboardRecentActivityWindow is how recently a physical key may have been
// pressed before an AI keyboard action for that action to yield.
const KeyboardRecentActivityWindow = 250 * time.Millisecond

// KeyboardActivityInterrupts reports whether a physical keydown at
// lastPhysicalKey should cancel an AI keyboard action started at actionStart.
// A zero lastPhysicalKey means no physical keyboard activity was observed.
func KeyboardActivityInterrupts(lastPhysicalKey, actionStart time.Time) bool {
	if lastPhysicalKey.IsZero() {
		return false
	}
	return !lastPhysicalKey.Before(actionStart.Add(-KeyboardRecentActivityWindow))
}
