//go:build !windows

package windows

import (
	"errors"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func TestNewUnsupportedOnNonWindows(t *testing.T) {
	bridge, err := New()
	if err == nil {
		t.Fatal("expected error on non-Windows platform")
	}
	if !errors.Is(err, desktop.ErrUnsupportedPlatform) {
		t.Fatalf("error = %v, want ErrUnsupportedPlatform", err)
	}
	if bridge != nil {
		t.Fatalf("unexpected bridge: %+v", bridge)
	}
}
