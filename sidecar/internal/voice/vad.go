package voice

import (
	"encoding/binary"
	"math"
	"sort"
)

const (
	vadAbsoluteThreshold = 0.008
	vadPeakRatio         = 0.15
	vadNoiseFactor       = 3.0

	minSpeechMs = 200
	preRollMs   = 200
	hangoverMs  = 300
)

// TrimResult is a silence-trimmed utterance plus basic timing metadata.
type TrimResult struct {
	PCM        []byte
	DurationMs int
	SpeechMs   int
}

// TrimSilence removes leading/trailing silence from 16 kHz mono PCM16 audio
// using a frame-energy VAD with a low-percentile noise floor and peak gate.
func TrimSilence(pcm []byte) (TrimResult, error) {
	if len(pcm)%2 != 0 {
		return TrimResult{}, ErrInvalidAudio
	}
	frames := len(pcm) / BytesPerFrame
	if frames == 0 {
		return TrimResult{}, ErrNoSpeech
	}

	energies := make([]float64, frames)
	peak := 0.0
	for i := 0; i < frames; i++ {
		start := i * BytesPerFrame
		energy := frameRMS(pcm[start : start+BytesPerFrame])
		energies[i] = energy
		if energy > peak {
			peak = energy
		}
	}
	if peak < vadAbsoluteThreshold {
		return TrimResult{}, ErrNoSpeech
	}

	sorted := append([]float64(nil), energies...)
	sort.Float64s(sorted)
	noiseIdx := int(math.Floor(0.2 * float64(len(sorted)-1)))
	noiseFloor := sorted[noiseIdx]

	threshold := math.Max(vadAbsoluteThreshold, math.Min(noiseFloor*vadNoiseFactor, peak*vadPeakRatio))

	speech := make([]bool, frames)
	speechFrames := 0
	first := -1
	last := -1
	for i, energy := range energies {
		if energy >= threshold {
			speech[i] = true
			speechFrames++
			if first < 0 {
				first = i
			}
			last = i
		}
	}
	if speechFrames == 0 || speechFrames*FrameDurationMs < minSpeechMs {
		return TrimResult{}, ErrNoSpeech
	}

	preRollFrames := preRollMs / FrameDurationMs
	hangoverFrames := hangoverMs / FrameDurationMs
	startFrame := first - preRollFrames
	if startFrame < 0 {
		startFrame = 0
	}
	endFrame := last + hangoverFrames + 1
	if endFrame > frames {
		endFrame = frames
	}

	trimmed := make([]byte, (endFrame-startFrame)*BytesPerFrame)
	copy(trimmed, pcm[startFrame*BytesPerFrame:endFrame*BytesPerFrame])
	return TrimResult{
		PCM:        trimmed,
		DurationMs: (endFrame - startFrame) * FrameDurationMs,
		SpeechMs:   speechFrames * FrameDurationMs,
	}, nil
}

func frameRMS(frame []byte) float64 {
	sum := 0.0
	for i := 0; i+1 < len(frame); i += 2 {
		sample := float64(int16(binary.LittleEndian.Uint16(frame[i:i+2]))) / 32768.0
		sum += sample * sample
	}
	return math.Sqrt(sum / float64(len(frame)/2))
}
