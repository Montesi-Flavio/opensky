package speech

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestQwenSpeechRoundTripLive exercises real Qwen TTS (SSE PCM) followed by
// real Qwen ASR. It is skipped unless credentials are provided, for example:
//
//	ICODE_DIVE_QWEN_API_KEY=... ICODE_DIVE_QWEN_WORKSPACE_ID=ws-... \
//	  go test ./internal/speech -run TestQwenSpeechRoundTripLive -v
//
// Optional: ICODE_DIVE_QWEN_REGION (default cn-beijing),
// ICODE_DIVE_QWEN_ASR_MODEL, ICODE_DIVE_QWEN_TTS_MODEL,
// ICODE_DIVE_QWEN_TTS_VOICE, ICODE_DIVE_QWEN_TTS_TEXT.
func TestQwenSpeechRoundTripLive(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_API_KEY"))
	workspace := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_WORKSPACE_ID"))
	if key == "" || workspace == "" {
		t.Skip("set ICODE_DIVE_QWEN_API_KEY and ICODE_DIVE_QWEN_WORKSPACE_ID to run the Qwen speech live test")
	}
	region := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_REGION"))
	ttsModel := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_TTS_MODEL"))
	ttsVoice := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_TTS_VOICE"))
	asrModel := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_ASR_MODEL"))
	text := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_TTS_TEXT"))
	if text == "" {
		text = "Hello from iCode Dive. The desktop task is complete."
	}
	ctx, cancel := context.WithTimeout(context.Background(), 240*time.Second)
	defer cancel()
	synth, err := NewQwenSynthesizer(QwenSynthesizerConfig{
		WorkspaceID: workspace,
		Region:      region,
		Model:       ttsModel,
		VoiceID:     ttsVoice,
		APIKey:      key,
		Timeout:     180 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewQwenSynthesizer: %v", err)
	}
	audio, err := synth.Synthesize(ctx, text)
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if len(audio.PCM) == 0 || audio.SampleRate != DefaultQwenTTSSampleRate || audio.Channels != 1 {
		t.Fatalf("unexpected audio: bytes=%d rate=%d channels=%d", len(audio.PCM), audio.SampleRate, audio.Channels)
	}
	wav, err := EncodeWAVPCM16(audio.PCM, audio.SampleRate, audio.Channels)
	if err != nil {
		t.Fatalf("EncodeWAVPCM16: %v", err)
	}
	tr, err := NewQwenTranscriber(QwenTranscriberConfig{
		WorkspaceID: workspace,
		Region:      region,
		Model:       asrModel,
		APIKey:      key,
		Timeout:     180 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewQwenTranscriber: %v", err)
	}
	transcript, err := tr.Transcribe(ctx, AudioClip{PCM: wav, Format: "wav"})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if strings.TrimSpace(transcript.Text) == "" {
		t.Fatalf("empty transcript for synthesized audio (%d PCM bytes)", len(audio.PCM))
	}
	lower := strings.ToLower(transcript.Text)
	if !strings.Contains(lower, "dive") && !strings.Contains(lower, "desktop") && !strings.Contains(lower, "complete") {
		t.Fatalf("unexpected transcript for %q: %q", text, transcript.Text)
	}
	t.Logf("qwen speech live ok: tts pcm=%d bytes (%.2fs @24k), transcript=%q",
		len(audio.PCM), float64(len(audio.PCM))/2/24000, transcript.Text)
}
