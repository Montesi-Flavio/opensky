//go:build !darwin

package macos

import (
	"fmt"
	"runtime"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func New() (desktop.Bridge, error) {
	return nil, fmt.Errorf("%w: macOS bridge is only available on macOS (running on %s)", desktop.ErrUnsupportedPlatform, runtime.GOOS)
}
