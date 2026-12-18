package verify

import (
	"context"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

func snap(id string, gray byte) desktop.ObservationSnapshot {
	return desktop.ObservationSnapshot{
		Window: desktop.WindowInfo{ID: id, Rect: desktop.Rect{Width: 320, Height: 180}},
		Thumbnail: desktop.Thumbnail{
			Width:  2,
			Height: 2,
			Gray:   []byte{gray, gray, gray, gray},
		},
	}
}

func TestOSVerifierConfirmsVisibleChange(t *testing.T) {
	v := NewOS()
	verdict := v.Assess(context.Background(), Check{
		ToolName:       "click",
		Before:         snap("win", 10),
		After:          snap("win", 200),
		ExpectedEffect: "The button was clicked",
	})
	if verdict.Kind != VerdictConfirmed || verdict.Source != "os" {
		t.Fatalf("unexpected verdict: %+v", verdict)
	}
	if !strings.Contains(verdict.Reason, "visible screen change") {
		t.Fatalf("unexpected reason: %q", verdict.Reason)
	}
}

func TestOSVerifierContradictsUnchangedScreen(t *testing.T) {
	v := NewOS()
	verdict := v.Assess(context.Background(), Check{
		ToolName:       "click",
		Before:         snap("win", 10),
		After:          snap("win", 10),
		ExpectedEffect: "The button was clicked",
	})
	if verdict.Kind != VerdictContradicted {
		t.Fatalf("unexpected verdict: %+v", verdict)
	}
	if !strings.Contains(verdict.Reason, "no visible screen change") {
		t.Fatalf("unexpected reason: %q", verdict.Reason)
	}
}

func TestOSVerifierConfirmsWindowChange(t *testing.T) {
	v := NewOS()
	verdict := v.Assess(context.Background(), Check{
		ToolName:       "open_url",
		Before:         snap("win-a", 10),
		After:          snap("win-b", 10),
		ExpectedEffect: "The URL opened",
	})
	if verdict.Kind != VerdictConfirmed || !strings.Contains(verdict.Reason, "window") {
		t.Fatalf("unexpected verdict: %+v", verdict)
	}
}

func TestOSVerifierUncertainWithoutThumbnail(t *testing.T) {
	v := NewOS()
	verdict := v.Assess(context.Background(), Check{
		ToolName:       "click",
		Before:         desktop.ObservationSnapshot{Window: desktop.WindowInfo{ID: "win"}},
		After:          desktop.ObservationSnapshot{Window: desktop.WindowInfo{ID: "win"}},
		ExpectedEffect: "The button was clicked",
	})
	if verdict.Kind != VerdictUncertain {
		t.Fatalf("unexpected verdict: %+v", verdict)
	}
}

func TestOSVerifierHonoursCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	verdict := NewOS().Assess(ctx, Check{
		Before: snap("win", 10),
		After:  snap("win", 200),
	})
	if verdict.Kind != VerdictUncertain || !strings.Contains(verdict.Reason, "cancelled") {
		t.Fatalf("unexpected verdict: %+v", verdict)
	}
}

func roiSnap(gray []byte) desktop.ObservationSnapshot {
	return desktop.ObservationSnapshot{
		Window: desktop.WindowInfo{ID: "win", Rect: desktop.Rect{X: 0, Y: 0, Width: 40, Height: 40}},
		Thumbnail: desktop.Thumbnail{
			Width:  4,
			Height: 4,
			Gray:   gray,
		},
	}
}

func TestOSVerifierROIConfirmedAndContradicted(t *testing.T) {
	before := roiSnap(make([]byte, 16))
	afterInside := make([]byte, 16)
	afterInside[0] = 255 // top-left cell belongs to ROI 0,0,10,10
	verdict := NewOS().Assess(context.Background(), Check{
		Before:    before,
		After:     roiSnap(afterInside),
		TargetROI: &desktop.Rect{X: 0, Y: 0, Width: 10, Height: 10},
	})
	if verdict.Kind != VerdictConfirmed || !strings.Contains(verdict.Reason, "inside target region") {
		t.Fatalf("expected ROI confirmed, got %+v", verdict)
	}

	afterOutside := make([]byte, 16)
	afterOutside[15] = 255 // bottom-right cell is outside ROI
	verdict = NewOS().Assess(context.Background(), Check{
		Before:    before,
		After:     roiSnap(afterOutside),
		TargetROI: &desktop.Rect{X: 0, Y: 0, Width: 10, Height: 10},
	})
	if verdict.Kind != VerdictContradicted || !strings.Contains(verdict.Reason, "inside target region") {
		t.Fatalf("expected ROI contradicted, got %+v", verdict)
	}
}
