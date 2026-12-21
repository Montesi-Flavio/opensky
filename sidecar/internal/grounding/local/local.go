package local

import "github.com/icodehq/icode-dive/sidecar/internal/grounding"

// New returns the local grounders available on this platform, OCR first and
// accessibility second, chained; nil when there are none.
func New() grounding.Grounder {
	return newPlatform()
}
