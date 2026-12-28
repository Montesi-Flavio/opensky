//go:build windows

package windows

import (
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// TestCaptureWindowPixelsBitBltRoundTrip exercises the full GDI path
// (screen DC -> DIBSection -> BitBlt -> GdiFlush -> pixel copy). It guards
// against regressions in the capture path that previously relied on GetDIBits.
func TestCaptureWindowPixelsBitBltRoundTrip(t *testing.T) {
	pixels, width, height, err := captureWindowPixels(
		0,
		desktop.Rect{X: 0, Y: 0, Width: 64, Height: 64},
		false,
	)
	if err != nil {
		t.Fatalf("captureWindowPixels: %v", err)
	}
	if width != 64 || height != 64 || len(pixels) != width*height*4 {
		t.Fatalf("unexpected capture buffer: width=%d height=%d bytes=%d", width, height, len(pixels))
	}
}

// TestCaptureWindowPixelsConcurrent exercises concurrent captures while the Go
// scheduler moves goroutines between OS threads. The production path pins each
// GDI sequence with runtime.LockOSThread.
func TestCaptureWindowPixelsConcurrent(t *testing.T) {
	const workers = 8
	const iterations = 5
	rect := desktop.Rect{X: 0, Y: 0, Width: 160, Height: 90}
	var wg sync.WaitGroup
	var errCount atomic.Int64
	start := make(chan struct{})
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			for j := 0; j < iterations; j++ {
				runtime.Gosched()
				pixels, width, height, err := captureWindowPixels(0, rect, false)
				if err != nil {
					errCount.Add(1)
					continue
				}
				if width != rect.Width || height != rect.Height || len(pixels) != width*height*4 {
					errCount.Add(1)
				}
			}
		}()
	}
	close(start)
	wg.Wait()
	if n := errCount.Load(); n > 0 {
		t.Fatalf("concurrent captures failed: %d/%d", n, workers*iterations)
	}
}
