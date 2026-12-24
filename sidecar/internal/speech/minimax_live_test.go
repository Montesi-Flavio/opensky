package speech

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMiniMaxTranscribeLive exercises the real MiniMax speech_to_text endpoint
// with the repository audio fixture. It is opt-in so CI never spends provider
// credits:
//
//	ICODE_DIVE_PLANNER_API_KEY=... ICODE_DIVE_STT_BASE_URL=https://api.minimaxi.com/v1 \
//	  go test ./internal/speech -run TestMiniMaxTranscribeLive -v
func TestMiniMaxTranscribeLive(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_STT_API_KEY"))
	if key == "" {
		key = strings.TrimSpace(os.Getenv("ICODE_DIVE_PLANNER_API_KEY"))
	}
	if key == "" {
		t.Skip("ICODE_DIVE_STT_API_KEY / ICODE_DIVE_PLANNER_API_KEY is not set")
	}
	baseURL := strings.TrimSpace(os.Getenv("ICODE_DIVE_STT_BASE_URL"))
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("ICODE_DIVE_PLANNER_BASE_URL"))
	}
	if baseURL == "" {
		baseURL = DefaultMiniMaxTranscribeBaseURL
	}
	audioPath := filepath.Join("..", "..", "..", "eval", "fixtures", "audio", "voice-fixture-click-issues.wav")
	data, err := os.ReadFile(audioPath)
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	tr, err := NewMiniMaxTranscriber(MiniMaxTranscriberConfig{
		BaseURL:  baseURL,
		APIKey:   key,
		Language: strings.TrimSpace(os.Getenv("ICODE_DIVE_STT_LANGUAGE")),
	})
	if err != nil {
		t.Fatalf("NewMiniMaxTranscriber: %v", err)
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

// TestMiniMaxSynthesizeLive exercises the real MiniMax T2A endpoint. It is
// opt-in so CI never spends provider credits:
//
//	ICODE_DIVE_PLANNER_API_KEY=... ICODE_DIVE_TTS_BASE_URL=https://api.minimaxi.com/v1 \
//	  go test ./internal/speech -run TestMiniMaxSynthesizeLive -v
func TestMiniMaxSynthesizeLive(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_TTS_API_KEY"))
	if key == "" {
		key = strings.TrimSpace(os.Getenv("ICODE_DIVE_PLANNER_API_KEY"))
	}
	if key == "" {
		t.Skip("ICODE_DIVE_TTS_API_KEY / ICODE_DIVE_PLANNER_API_KEY is not set")
	}
	baseURL := strings.TrimSpace(os.Getenv("ICODE_DIVE_TTS_BASE_URL"))
	if baseURL == "" {
		baseURL = strings.TrimSpace(os.Getenv("ICODE_DIVE_PLANNER_BASE_URL"))
	}
	if baseURL == "" {
		baseURL = DefaultMiniMaxTTSBaseURL
	}
	voice := strings.TrimSpace(os.Getenv("ICODE_DIVE_TTS_VOICE"))
	if voice == "" {
		voice = "English_Graceful_Lady"
	}
	synth, err := NewMiniMaxSynthesizer(MiniMaxSynthesizerConfig{
		BaseURL:    baseURL,
		APIKey:     key,
		VoiceID:    voice,
		SampleRate: 24000,
	})
	if err != nil {
		t.Fatalf("NewMiniMaxSynthesizer: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	audio, err := synth.Synthesize(ctx, "Hello from iCode Dive. The desktop task is complete.")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if len(audio.PCM) == 0 || audio.SampleRate <= 0 {
		t.Fatalf("empty audio: %+v", audio)
	}
	t.Logf("synthesized %d bytes at %d Hz (%d channels)", len(audio.PCM), audio.SampleRate, audio.Channels)
}
