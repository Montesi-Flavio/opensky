package voice

// EncodeWAV wraps mono PCM16 little-endian samples in a RIFF/WAVE container.
func EncodeWAV(pcm []byte, sampleRate int) []byte {
	if sampleRate <= 0 {
		sampleRate = SampleRate
	}
	dataSize := uint32(len(pcm))
	out := make([]byte, 44+len(pcm))
	copy(out[0:4], "RIFF")
	putUint32(out[4:8], uint32(36+len(pcm)))
	copy(out[8:12], "WAVE")
	copy(out[12:16], "fmt ")
	putUint32(out[16:20], 16) // PCM fmt chunk size
	putUint16(out[20:22], 1)  // PCM format
	putUint16(out[22:24], Channels)
	putUint32(out[24:28], uint32(sampleRate))
	putUint32(out[28:32], uint32(sampleRate*Channels*2)) // byte rate
	putUint16(out[32:34], uint16(Channels*2))            // block align
	putUint16(out[34:36], 16)                            // bits per sample
	copy(out[36:40], "data")
	putUint32(out[40:44], dataSize)
	copy(out[44:], pcm)
	return out
}

func putUint16(dst []byte, value uint16) {
	dst[0] = byte(value)
	dst[1] = byte(value >> 8)
}

func putUint32(dst []byte, value uint32) {
	dst[0] = byte(value)
	dst[1] = byte(value >> 8)
	dst[2] = byte(value >> 16)
	dst[3] = byte(value >> 24)
}
