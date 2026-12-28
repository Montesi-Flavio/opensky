package speech

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestDeepSeekTranscribeLive exercises the real DeepSeek ASR endpoint with the
// repository audio fixture. It is opt-in so CI never spends provider credits:
//
//	ICODE_DIVE_DEEPSEEK_API_KEY=... go test ./internal/speech -run TestDeepSeekTranscribeLive -v
func TestDeepSeekTranscribeLive(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_DEEPSEEK_API_KEY"))
	if key == "" {
		t.Skip("ICODE_DIVE_DEEPSEEK_API_KEY is not set")
	}
	baseURL := strings.TrimSpace(os.Getenv("ICODE_DIVE_DEEPSEEK_BASE_URL"))
	audioPath := filepath.Join("..", "..", "..", "eval", "fixtures", "audio", "voice-fixture-click-issues.wav")
	data, err := os.ReadFile(audioPath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	tr, err := NewDeepSeekTranscriber(DeepSeekTranscriberConfig{
		BaseURL: baseURL,
		APIKey:  key,
	})
	if err != nil {
		t.Fatalf("NewDeepSeekTranscriber: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	got, err := tr.Transcribe(ctx, AudioClip{PCM: data, Format: "wav"})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if strings.TrimSpace(got.Text) == "" {
		t.Fatalf("empty transcript: %+v", got)
	}
	t.Logf("transcript: %q duration=%.2fs", got.Text, got.DurationSeconds)
}

// TestDeepSeekSynthesizeLive exercises the real DeepSeek TTS endpoint. It is
// opt-in so CI never spends provider credits:
//
//	ICODE_DIVE_DEEPSEEK_API_KEY=... go test ./internal/speech -run TestDeepSeekSynthesizeLive -v
func TestDeepSeekSynthesizeLive(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_DEEPSEEK_API_KEY"))
	if key == "" {
		t.Skip("ICODE_DIVE_DEEPSEEK_API_KEY is not set")
	}
	baseURL := strings.TrimSpace(os.Getenv("ICODE_DIVE_DEEPSEEK_BASE_URL"))
	voice := strings.TrimSpace(os.Getenv("ICODE_DIVE_DEEPSEEK_TTS_VOICE"))
	if voice == "" {
		voice = DefaultDeepSeekTTSVoice
	}
	synth, err := NewDeepSeekSynthesizer(DeepSeekSynthesizerConfig{
		BaseURL: baseURL,
		APIKey:  key,
		VoiceID: voice,
	})
	if err != nil {
		t.Fatalf("NewDeepSeekSynthesizer: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	audio, err := synth.Synthesize(ctx, "Hello from iCode Dive. The desktop task is complete.")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if len(audio.PCM) == 0 || audio.SampleRate != 24000 || audio.Channels != 1 {
		t.Fatalf("unexpected audio: %+v", audio)
	}
	t.Logf("synthesized %d bytes at %d Hz (%d channels)", len(audio.PCM), audio.SampleRate, audio.Channels)
}
