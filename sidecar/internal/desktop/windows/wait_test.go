//go:build windows

package windows

import (
	"context"
	"errors"
	"image"
	"image/color"
	"sync"
	"testing"
	"time"
)

func solidImage(c color.RGBA) image.Image {
	img := image.NewRGBA(image.Rect(0, 0, 64, 36))
	for y := 0; y < 36; y++ {
		for x := 0; x < 64; x++ {
			img.SetRGBA(x, y, c)
		}
	}
	return img
}

var (
	blackImage = solidImage(color.RGBA{R: 0, G: 0, B: 0, A: 255})
	whiteImage = solidImage(color.RGBA{R: 255, G: 255, B: 255, A: 255})
)

// stubCapture returns images in sequence (repeating the last one) and can
// fail specific calls. Like Bridge.Capture, it honors an already-cancelled
// context before capturing.
type stubCapture struct {
	mu     sync.Mutex
	calls  int
	images []image.Image
	errAt  map[int]error
}

func (s *stubCapture) capture(ctx context.Context) (image.Image, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s.mu.Lock()
	call := s.calls
	s.calls++
	s.mu.Unlock()

	if err, ok := s.errAt[call]; ok {
		return nil, err
	}
	idx := call
	if idx >= len(s.images) {
		idx = len(s.images) - 1
	}
	return s.images[idx], nil
}

func (s *stubCapture) callCount() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

func TestWaitTimeout(t *testing.T) {
	cases := []struct {
		timeoutMs int
		want      time.Duration
	}{
		{0, 3000 * time.Millisecond},
		{-5, 3000 * time.Millisecond},
		{1, time.Millisecond},
		{1500, 1500 * time.Millisecond},
	}
	for _, tc := range cases {
		if got := waitTimeout(tc.timeoutMs); got != tc.want {
			t.Errorf("waitTimeout(%d) = %v, want %v", tc.timeoutMs, got, tc.want)
		}
	}
}

func TestPollForChangeDetectsChange(t *testing.T) {
	stub := &stubCapture{images: []image.Image{blackImage, blackImage, whiteImage}}

	changed, err := pollForChange(context.Background(), stub.capture, 2*time.Second, time.Millisecond)
	if err != nil {
		t.Fatalf("pollForChange(): %v", err)
	}
	if !changed {
		t.Fatal("expected changed=true once a poll capture differs from the baseline")
	}
	// Baseline capture plus two polls: the second poll is the white frame.
	if got := stub.callCount(); got != 3 {
		t.Fatalf("capture calls = %d, want 3 (baseline + 2 polls)", got)
	}
}

func TestPollForChangeTimeout(t *testing.T) {
	stub := &stubCapture{images: []image.Image{blackImage}}

	changed, err := pollForChange(context.Background(), stub.capture, 30*time.Millisecond, 5*time.Millisecond)
	if err != nil {
		t.Fatalf("pollForChange(): %v", err)
	}
	if changed {
		t.Fatal("expected changed=false when no poll capture differs from the baseline")
	}
	if got := stub.callCount(); got < 2 {
		t.Fatalf("capture calls = %d, want at least baseline + 1 poll", got)
	}
}

func TestPollForChangeContextCancelled(t *testing.T) {
	stub := &stubCapture{images: []image.Image{blackImage, whiteImage}}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	changed, err := pollForChange(ctx, stub.capture, time.Second, time.Millisecond)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("error = %v, want context.Canceled", err)
	}
	if changed {
		t.Fatal("expected changed=false on context cancellation")
	}
}

func TestPollForChangeBaselineError(t *testing.T) {
	sentinel := errors.New("baseline capture failed")
	stub := &stubCapture{
		images: []image.Image{blackImage},
		errAt:  map[int]error{0: sentinel},
	}

	changed, err := pollForChange(context.Background(), stub.capture, time.Second, time.Millisecond)
	if !errors.Is(err, sentinel) {
		t.Fatalf("error = %v, want %v", err, sentinel)
	}
	if changed {
		t.Fatal("expected changed=false on baseline capture error")
	}
	if got := stub.callCount(); got != 1 {
		t.Fatalf("capture calls = %d, want 1 (baseline only)", got)
	}
}

func TestPollForChangeCaptureErrorDuringPoll(t *testing.T) {
	sentinel := errors.New("poll capture failed")
	stub := &stubCapture{
		images: []image.Image{blackImage},
		errAt:  map[int]error{1: sentinel},
	}

	changed, err := pollForChange(context.Background(), stub.capture, time.Second, time.Millisecond)
	if !errors.Is(err, sentinel) {
		t.Fatalf("error = %v, want %v", err, sentinel)
	}
	if changed {
		t.Fatal("expected changed=false on poll capture error")
	}
}
