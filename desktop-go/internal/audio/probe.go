// Package audio wraps MyGo's native audio capture and playback for the Phase 0
// microphone/playback probe.
package audio

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"math"
	"strings"
	"time"

	mygoaudio "github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/plugins/audiocapture"
)

const (
	defaultSampleRate    = 16000
	defaultChannels      = 1
	defaultFrameDuration = 20 * time.Millisecond
	defaultDuration      = 3 * time.Second
)

type Options struct {
	DeviceID      string
	Duration      time.Duration
	SampleRate    int
	Channels      int
	FrameDuration time.Duration
	Play          bool
	// Backend overrides the OS capture backend for deterministic tests.
	Backend audiocapture.Backend
}

type Result struct {
	Devices         []audiocapture.Device `json:"devices"`
	ActiveDevice    string                `json:"activeDevice,omitempty"`
	Format          audiocapture.Format   `json:"format"`
	FrameDurationMs int                   `json:"frameDurationMs"`
	Frames          int                   `json:"frames"`
	Bytes           int                   `json:"bytes"`
	DroppedFrames   uint64                `json:"droppedFrames,omitempty"`
	RMS             float64               `json:"rms"`
	Peak            float64               `json:"peak"`
	Played          bool                  `json:"played"`
	PlaybackError   string                `json:"playbackError,omitempty"`
}

// Probe enumerates capture devices, records PCM16 audio for the requested
// duration, computes RMS/peak, and optionally plays the captured samples.
func Probe(ctx context.Context, opts Options) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if opts.Duration <= 0 {
		opts.Duration = defaultDuration
	}
	if opts.SampleRate <= 0 {
		opts.SampleRate = defaultSampleRate
	}
	if opts.Channels <= 0 {
		opts.Channels = defaultChannels
	}
	if opts.FrameDuration <= 0 {
		opts.FrameDuration = defaultFrameDuration
	}

	var res Result
	var devices []audiocapture.Device
	var err error
	if opts.Backend != nil {
		devices, err = opts.Backend.Devices()
	} else {
		devices, err = audiocapture.Devices()
	}
	if err != nil {
		return res, fmt.Errorf("list capture devices: %w", err)
	}
	res.Devices = devices

	deviceID := strings.TrimSpace(opts.DeviceID)
	if deviceID == "" {
		for _, d := range devices {
			if d.Kind == audiocapture.KindMicrophone && d.IsDefault {
				deviceID = d.ID
				break
			}
		}
		if deviceID == "" {
			for _, d := range devices {
				if d.Kind == audiocapture.KindMicrophone {
					deviceID = d.ID
					break
				}
			}
		}
	}
	if deviceID == "" && len(devices) > 0 {
		return res, errors.New("no microphone capture device found")
	}
	res.ActiveDevice = deviceID

	format := audiocapture.Format{SampleRate: opts.SampleRate, Channels: opts.Channels}
	rec, err := audiocapture.Open(audiocapture.Options{
		DeviceID:      deviceID,
		Format:        format,
		FrameDuration: opts.FrameDuration,
		Backend:       opts.Backend,
	})
	if err != nil {
		return res, fmt.Errorf("open microphone: %w", err)
	}
	defer rec.Close()

	if err := rec.Start(); err != nil {
		return res, fmt.Errorf("start microphone: %w", err)
	}

	captureCtx, cancel := context.WithTimeout(ctx, opts.Duration)
	defer cancel()

	framesPerChunk := int(opts.SampleRate * int(opts.FrameDuration) / int(time.Second))
	if framesPerChunk < 1 {
		framesPerChunk = 1
	}
	buf := make([]byte, framesPerChunk*opts.Channels*2)
	var (
		totalSamples int
		sumSquares   float64
		peak         float64
		samples      []float32
	)
	if opts.Play {
		// 3 seconds at 16 kHz is small; keep an upper bound for caller mistakes.
		maxPlaybackSamples := int(opts.SampleRate*4) * opts.Channels
		samples = make([]float32, 0, min(int(opts.Duration.Seconds()*float64(opts.SampleRate*opts.Channels)), maxPlaybackSamples))
	}

	for {
		n, readErr := rec.ReadPCM16(captureCtx, buf)
		if n > 0 {
			if n%2 != 0 {
				n--
			}
			for i := 0; i+1 < n; i += 2 {
				v := int16(binary.LittleEndian.Uint16(buf[i : i+2]))
				f := float64(v) / 32768.0
				af := math.Abs(f)
				if af > peak {
					peak = af
				}
				sumSquares += f * f
				totalSamples++
				if opts.Play && len(samples) < cap(samples) {
					samples = append(samples, float32(f))
				}
			}
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			if captureCtx.Err() != nil {
				if ctx.Err() != nil {
					return res, ctx.Err()
				}
				break
			}
			return res, fmt.Errorf("read microphone: %w", readErr)
		}
	}
	_ = rec.Stop()

	res.Format = rec.Format()
	res.FrameDurationMs = int(rec.FrameDuration() / time.Millisecond)
	res.Frames = totalSamples / opts.Channels
	res.Bytes = totalSamples * 2
	res.DroppedFrames = rec.DroppedFrames()
	if totalSamples > 0 {
		res.RMS = math.Sqrt(sumSquares / float64(totalSamples))
		res.Peak = peak
	}

	if opts.Play && len(samples) > 0 && ctx.Err() == nil {
		res.Played = true
		sound := mygoaudio.NewSound(opts.SampleRate, opts.Channels, samples)
		player := sound.NewPlayer()
		done := make(chan struct{})
		offEnd := player.OnEnd(func() { close(done) })
		player.Play()
		wait := opts.Duration + 500*time.Millisecond
		if wait < 500*time.Millisecond {
			wait = 500 * time.Millisecond
		}
		timer := time.NewTimer(wait)
		select {
		case <-done:
		case <-timer.C:
		case <-ctx.Done():
		}
		timer.Stop()
		offEnd()
		if err := player.Err(); err != nil {
			res.PlaybackError = err.Error()
		}
		player.Close()
	}
	return res, nil
}
