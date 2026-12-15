package voice

import (
	"context"
	"errors"
)

const (
	SampleRate      = 16000
	Channels        = 1
	Format          = "pcm16"
	FrameDurationMs = 20
	SamplesPerFrame = SampleRate * FrameDurationMs / 1000
	BytesPerFrame   = SamplesPerFrame * 2
)

const (
	EventState      = "voice_state"
	EventTranscript = "voice_transcript"
	EventError      = "voice_error"

	StateIdle       = "idle"
	StateListening  = "listening"
	StateProcessing = "processing"
)

const (
	CodeNoSpeech        = "no_speech"
	CodeVoiceTooLong    = "voice_too_long"
	CodeSTTFailed       = "stt_failed"
	CodeEmptyTranscript = "empty_transcript"
	CodeInvalidAudio    = "invalid_audio"
)

const (
	ActionPressed  = "pressed"
	ActionReleased = "released"
	ActionStop     = "stop"
)

var (
	ErrUnsupportedPlatform = errors.New("voice: global push-to-talk hook is only available on Windows")
	ErrNoSpeech            = errors.New("voice: no speech detected")
	ErrInvalidAudio        = errors.New("voice: invalid audio")
)

// Event is sent from the sidecar to clients as a voice.event notification.
type Event struct {
	Type         string `json:"type"`
	SessionID    string `json:"sessionId,omitempty"`
	State        string `json:"state,omitempty"`
	Text         string `json:"text,omitempty"`
	Final        bool   `json:"final,omitempty"`
	DurationMs   int    `json:"durationMs,omitempty"`
	ProcessingMs int    `json:"processingMs,omitempty"`
	Code         string `json:"code,omitempty"`
	Message      string `json:"message,omitempty"`
}

// PTTEvent is sent from the sidecar to clients as a ptt.event notification.
type PTTEvent struct {
	Action string `json:"action"`
	At     int64  `json:"at"`
}

// AudioClip is a PCM16 mono utterance ready for transcription.
type AudioClip struct {
	PCM        []byte
	SampleRate int
}

// Transcriber converts a short utterance into text.
type Transcriber interface {
	Transcribe(ctx context.Context, clip AudioClip) (string, error)
}
