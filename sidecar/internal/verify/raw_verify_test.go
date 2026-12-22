package verify

import (
	"context"
	"image"
	"image/color"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func rawSnap(img image.Image, window desktop.WindowInfo) desktop.ObservationSnapshot {
	return desktop.ObservationSnapshot{Window: window, Image: img}
}

func TestOSVerifierUsesRawPixelsWhenAvailable(t *testing.T) {
	win := desktop.WindowInfo{ID: "win", Rect: desktop.Rect{Width: 80, Height: 80}}
	before := image.NewRGBA(image.Rect(0, 0, 80, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 80; x++ {
			before.SetRGBA(x, y, color.RGBA{R: 10, G: 10, B: 10, A: 255})
		}
	}
	after := image.NewRGBA(image.Rect(0, 0, 80, 80))
	for y := 0; y < 80; y++ {
		for x := 0; x < 80; x++ {
			if x < 40 && y < 40 {
				after.SetRGBA(x, y, color.RGBA{R: 250, G: 250, B: 250, A: 255})
			} else {
				after.SetRGBA(x, y, color.RGBA{R: 10, G: 10, B: 10, A: 255})
			}
		}
	}
	roi := &desktop.Rect{X: 0, Y: 0, Width: 40, Height: 40}
	verdict := NewOS().Assess(context.Background(), Check{
		Before: rawSnap(before, win), After: rawSnap(after, win), TargetROI: roi,
	})
	if verdict.Kind != VerdictConfirmed || !strings.Contains(verdict.Reason, "target region") {
		t.Fatalf("expected raw ROI confirmed, got %+v", verdict)
	}
	outside := &desktop.Rect{X: 40, Y: 40, Width: 40, Height: 40}
	verdict = NewOS().Assess(context.Background(), Check{
		Before: rawSnap(before, win), After: rawSnap(after, win), TargetROI: outside,
	})
	if verdict.Kind != VerdictContradicted || !strings.Contains(verdict.Reason, "target region") {
		t.Fatalf("expected raw ROI contradicted, got %+v", verdict)
	}
}
