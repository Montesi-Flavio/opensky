package speech

import (
	"encoding/binary"
	"errors"
	"fmt"
)

// EncodeWAVPCM16 wraps raw PCM16 little-endian samples in a WAV container.
func EncodeWAVPCM16(pcm []byte, sampleRate, channels int) ([]byte, error) {
	return encodeWAVPCM16(pcm, sampleRate, channels, 0, 0, "audio")
}

// encodeWAVPCM16 wraps raw PCM16 little-endian samples in a WAV container,
// enforcing provider-specific size and duration limits when non-zero.
func encodeWAVPCM16(pcm []byte, sampleRate, channels, maxBytes int, maxSeconds float64, label string) ([]byte, error) {
	if len(pcm) == 0 {
		return nil, fmt.Errorf("%s: empty PCM", label)
	}
	if sampleRate <= 0 {
		sampleRate = 16000
	}
	if channels <= 0 {
		channels = 1
	}
	if channels > 2 {
		return nil, fmt.Errorf("%s: unsupported channel count %d", label, channels)
	}
	blockAlign := channels * 2
	if len(pcm)%blockAlign != 0 {
		return nil, fmt.Errorf("%s: PCM length is not aligned to 16-bit frames", label)
	}
	if maxBytes > 0 && len(pcm) > maxBytes {
		return nil, fmt.Errorf("%s: audio is too large (max %d MB)", label, maxBytes/(1024*1024))
	}
	seconds := float64(len(pcm)) / float64(sampleRate*blockAlign)
	if maxSeconds > 0 && seconds > maxSeconds {
		return nil, fmt.Errorf("%s: audio is too long (%.1f s; max %.0f s)", label, seconds, maxSeconds)
	}
	byteRate := sampleRate * blockAlign
	out := make([]byte, 44+len(pcm))
	copy(out[0:4], "RIFF")
	binary.LittleEndian.PutUint32(out[4:8], uint32(36+len(pcm)))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	binary.LittleEndian.PutUint32(out[16:20], 16)
	binary.LittleEndian.PutUint16(out[20:22], 1)
	binary.LittleEndian.PutUint16(out[22:24], uint16(channels))
	binary.LittleEndian.PutUint32(out[24:28], uint32(sampleRate))
	binary.LittleEndian.PutUint32(out[28:32], uint32(byteRate))
	binary.LittleEndian.PutUint16(out[32:34], uint16(blockAlign))
	binary.LittleEndian.PutUint16(out[34:36], 16)
	copy(out[36:40], "data")
	binary.LittleEndian.PutUint32(out[40:44], uint32(len(pcm)))
	copy(out[44:], pcm)
	return out, nil
}

type wavPCM16Info struct {
	sampleRate int
	channels   int
	blockAlign int
	dataBytes  int
}

// inspectWAVPCM16 validates the PCM16 WAV header and returns its duration in
// seconds. It only accepts plain 16-bit PCM WAV, matching DeepSeek's ASR input.
func inspectWAVPCM16(data []byte) (wavPCM16Info, float64, error) {
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return wavPCM16Info{}, 0, errors.New("not a RIFF/WAVE file")
	}
	var info wavPCM16Info
	var haveFmt, haveData bool
	for offset := 12; offset+8 <= len(data); {
		chunkID := string(data[offset : offset+4])
		size := int(binary.LittleEndian.Uint32(data[offset+4 : offset+8]))
		start := offset + 8
		if size < 0 || start+size > len(data) {
			return wavPCM16Info{}, 0, fmt.Errorf("invalid %q chunk size", chunkID)
		}
		switch chunkID {
		case "fmt ":
			if size < 16 {
				return wavPCM16Info{}, 0, errors.New("invalid fmt chunk")
			}
			audioFormat := binary.LittleEndian.Uint16(data[start : start+2])
			if audioFormat != 1 {
				return wavPCM16Info{}, 0, fmt.Errorf("unsupported WAV audio format %d (want PCM)", audioFormat)
			}
			channels := int(binary.LittleEndian.Uint16(data[start+2 : start+4]))
			if channels != 1 && channels != 2 {
				return wavPCM16Info{}, 0, fmt.Errorf("unsupported WAV channel count %d", channels)
			}
			sampleRate := int(binary.LittleEndian.Uint32(data[start+4 : start+8]))
			bitsPerSample := int(binary.LittleEndian.Uint16(data[start+14 : start+16]))
			if bitsPerSample != 16 {
				return wavPCM16Info{}, 0, fmt.Errorf("unsupported WAV bit depth %d (want 16-bit PCM)", bitsPerSample)
			}
			info.sampleRate = sampleRate
			info.channels = channels
			info.blockAlign = channels * 2
			haveFmt = true
		case "data":
			info.dataBytes = size
			haveData = true
		}
		next := start + size
		if size%2 == 1 {
			next++
		}
		if next <= offset {
			return wavPCM16Info{}, 0, errors.New("invalid WAV chunk layout")
		}
		offset = next
	}
	if !haveFmt {
		return wavPCM16Info{}, 0, errors.New("WAV fmt chunk is missing")
	}
	if !haveData || info.dataBytes == 0 {
		return wavPCM16Info{}, 0, errors.New("WAV data chunk is missing or empty")
	}
	if info.sampleRate <= 0 || info.blockAlign <= 0 {
		return wavPCM16Info{}, 0, errors.New("WAV format is invalid")
	}
	if info.dataBytes%info.blockAlign != 0 {
		return wavPCM16Info{}, 0, errors.New("WAV data length is not aligned to 16-bit frames")
	}
	return info, float64(info.dataBytes) / float64(info.sampleRate*info.blockAlign), nil
}
