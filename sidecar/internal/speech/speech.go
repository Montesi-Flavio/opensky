// Package speech defines the front-end transcription and synthesis contracts.
// Speech providers are not part of the agent loop; they convert push-to-talk
// audio into user text and assistant text into playable audio.
package speech

import "context"

// AudioClip is one recorded utterance or audio segment.
type AudioClip struct {
	PCM        []byte
	SampleRate int
	Channels   int
	Format     string
}

// Transcript is the result of transcribing an AudioClip.
type Transcript struct {
	Text            string
	Language        string
	DurationSeconds float64
}

// Transcriber converts speech to text.
type Transcriber interface {
	Transcribe(ctx context.Context, clip AudioClip) (Transcript, error)
}

// TranscriberFunc adapts a function to Transcriber.
type TranscriberFunc func(ctx context.Context, clip AudioClip) (Transcript, error)

func (f TranscriberFunc) Transcribe(ctx context.Context, clip AudioClip) (Transcript, error) {
	return f(ctx, clip)
}

// Audio is synthesized speech ready for renderer playback.
type Audio struct {
	PCM        []byte
	SampleRate int
	Channels   int
}

// Synthesizer converts assistant text to audio.
type Synthesizer interface {
	Synthesize(ctx context.Context, text string) (Audio, error)
}

// SynthesizerFunc adapts a function to Synthesizer.
type SynthesizerFunc func(ctx context.Context, text string) (Audio, error)

func (f SynthesizerFunc) Synthesize(ctx context.Context, text string) (Audio, error) {
	return f(ctx, text)
}
