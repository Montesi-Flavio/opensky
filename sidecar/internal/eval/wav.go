package eval

import (
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"time"
)

const (
	requiredSampleRate = 16000
	requiredChannels   = 1
	requiredBits       = 16
)

// AudioFixture is canonical 16 kHz mono PCM16 audio for live.audio streaming.
type AudioFixture struct {
	PCM        []byte
	SampleRate int
	Duration   time.Duration
}

// LoadAudioWAV reads a RIFF/WAVE file and requires PCM16, mono, 16 kHz input,
// matching the canonical microphone format used by the live session.
func LoadAudioWAV(path string) (AudioFixture, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return AudioFixture{}, err
	}
	pcm, err := parseWAV(data)
	if err != nil {
		return AudioFixture{}, fmt.Errorf("%s: %w", path, err)
	}
	return AudioFixture{
		PCM:        pcm,
		SampleRate: requiredSampleRate,
		Duration:   time.Duration(len(pcm)/2) * time.Second / requiredSampleRate,
	}, nil
}

func parseWAV(data []byte) ([]byte, error) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, errors.New("not a RIFF/WAVE file")
	}
	var (
		haveFmt bool
		pcmData []byte
		format  uint16
		chans   uint16
		rate    uint32
		bits    uint16
	)
	offset := 12
	for offset+8 <= len(data) {
		id := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		offset += 8
		if size < 0 || offset+size > len(data) {
			return nil, errors.New("truncated WAV chunk")
		}
		chunk := data[offset : offset+size]
		switch id {
		case "fmt ":
			if len(chunk) < 16 {
				return nil, errors.New("fmt chunk too short")
			}
			format = binary.LittleEndian.Uint16(chunk[0:2])
			chans = binary.LittleEndian.Uint16(chunk[2:4])
			rate = binary.LittleEndian.Uint32(chunk[4:8])
			bits = binary.LittleEndian.Uint16(chunk[14:16])
			haveFmt = true
		case "data":
			pcmData = append([]byte(nil), chunk...)
		}
		if size%2 == 1 {
			size++
		}
		offset += size
	}
	if !haveFmt {
		return nil, errors.New("missing fmt chunk")
	}
	if format != 1 {
		return nil, fmt.Errorf("unsupported WAV format %d (want PCM)", format)
	}
	if chans != requiredChannels || rate != requiredSampleRate || bits != requiredBits {
		return nil, fmt.Errorf(
			"unsupported audio format: %d channels, %d Hz, %d-bit; want mono 16 kHz 16-bit PCM",
			chans, rate, bits,
		)
	}
	if len(pcmData) == 0 {
		return nil, errors.New("missing or empty data chunk")
	}
	if len(pcmData)%2 != 0 {
		return nil, errors.New("PCM data must contain whole 16-bit samples")
	}
	return pcmData, nil
}
