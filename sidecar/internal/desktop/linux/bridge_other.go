//go:build !linux

package linux

import (
	"fmt"
	"runtime"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func New() (desktop.Bridge, error) {
	return nil, fmt.Errorf("%w: Linux bridge is only available on Linux (running on %s)", desktop.ErrUnsupportedPlatform, runtime.GOOS)
}
