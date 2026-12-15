//go:build !windows

package windows

import (
	"fmt"
	"runtime"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func New() (desktop.Bridge, error) {
	return nil, fmt.Errorf("%w: windows bridge is only available on Windows (running on %s)", desktop.ErrUnsupportedPlatform, runtime.GOOS)
}
