package audio

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/egoist/mygo/plugins/audiocapture"
)

func TestProbeCapturesToneWithFakeBackend(t *testing.T) {
	const frames = int64(1600) // 100 ms at 16 kHz
	backend := audiocapture.NewToneBackend(440, 0.5, audiocapture.PresetSpeech, frames, false)
	res, err := Probe(context.Background(), Options{
		Duration: 100 * time.Millisecond,
		Backend:  backend,
	})
	if err != nil {
		t.Fatalf("Probe: %v", err)
	}
	if len(res.Devices) != 1 || res.ActiveDevice != "fake-tone" {
		t.Fatalf("unexpected devices: %+v active=%q", res.Devices, res.ActiveDevice)
	}
	if res.Frames != int(frames) {
		t.Fatalf("frames = %d, want %d", res.Frames, frames)
	}
	if res.Bytes != int(frames)*2 {
		t.Fatalf("bytes = %d, want %d", res.Bytes, frames*2)
	}
	wantRMS := 0.5 / math.Sqrt2
	if math.Abs(res.RMS-wantRMS) > 0.02 {
		t.Fatalf("rms = %.4f, want ~%.4f", res.RMS, wantRMS)
	}
	if res.Peak < 0.4 || res.Peak > 0.55 {
		t.Fatalf("peak = %.4f, want ~0.5", res.Peak)
	}
	if res.Played {
		t.Fatal("played should be false when Play is not requested")
	}
}

func TestProbeNoDevicesReturnsError(t *testing.T) {
	_, err := Probe(context.Background(), Options{
		Duration: 50 * time.Millisecond,
		Backend:  audiocapture.NewFakeBackend(nil, nil),
	})
	if err == nil {
		t.Fatal("expected error with no devices")
	}
}
