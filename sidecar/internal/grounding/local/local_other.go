//go:build !windows

package local

import "github.com/icodehq/icode-dive/sidecar/internal/grounding"

func newPlatform() grounding.Grounder {
	return nil
}
