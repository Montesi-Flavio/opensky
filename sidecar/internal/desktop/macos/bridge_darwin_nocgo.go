//go:build darwin && !cgo

package macos

import (
	"errors"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func New() (desktop.Bridge, error) {
	return nil, errors.New("desktop: macOS bridge requires cgo; rebuild the sidecar with CGO_ENABLED=1")
}
