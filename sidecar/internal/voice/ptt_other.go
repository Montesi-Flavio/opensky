//go:build !windows

package voice

import "context"

// StartPTT is only implemented on Windows.
func StartPTT(_ context.Context, _ func(PTTEvent)) (func(), error) {
	return nil, ErrUnsupportedPlatform
}
