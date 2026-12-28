package service

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/speech"
)

// TestDeepSeekAgentLiveVoice exercises the real DeepSeek full-stack voice path:
// push-to-talk PCM → DeepSeek ASR → DeepSeek Flash planner → DeepSeek TTS. It
// is opt-in so CI never spends provider credits:
//
//	ICODE_DIVE_DEEPSEEK_API_KEY=... go test ./internal/service -run TestDeepSeekAgentLiveVoice -v
func TestDeepSeekAgentLiveVoice(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_DEEPSEEK_API_KEY"))
	if key == "" {
		t.Skip("ICODE_DIVE_DEEPSEEK_API_KEY is not set")
	}
	envOr := func(name, fallback string) string {
		if value := strings.TrimSpace(os.Getenv(name)); value != "" {
			return value
		}
		return fallback
	}
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Policy = config.PolicyAuto
	cfg.ClarifyGate = config.ClarifyOff
	svc := New(cfg, desktop.NewMockBridge())
	t.Cleanup(func() { _ = svc.Shutdown(2 * time.Second) })

	baseURL := envOr("ICODE_DIVE_DEEPSEEK_BASE_URL", cfg.DeepSeekBaseURL)
	p, err := planner.NewDeepSeek(planner.DeepSeekConfig{
		BaseURL:         baseURL,
		Model:           envOr("ICODE_DIVE_DEEPSEEK_MODEL", cfg.DeepSeekModel),
		APIKey:          key,
		ReasoningEffort: envOr("ICODE_DIVE_DEEPSEEK_REASONING_EFFORT", cfg.DeepSeekReasoningEffort),
		DisableThinking: !envOrBool("ICODE_DIVE_DEEPSEEK_THINKING", cfg.DeepSeekThinking),
		MaxTokens:       cfg.DeepSeekMaxTokens,
		Timeout:         cfg.DeepSeekTimeout,
	})
	if err != nil {
		t.Fatalf("NewDeepSeek: %v", err)
	}
	svc.RegisterAgentPlanner("deepseek", p)
	tr, err := speech.NewDeepSeekTranscriber(speech.DeepSeekTranscriberConfig{
		BaseURL: baseURL,
		APIKey:  key,
		Timeout: cfg.STTTimeout,
	})
	if err != nil {
		t.Fatalf("NewDeepSeekTranscriber: %v", err)
	}
	svc.SetAgentTranscriber(tr)
	synth, err := speech.NewDeepSeekSynthesizer(speech.DeepSeekSynthesizerConfig{
		BaseURL: baseURL,
		VoiceID: envOr("ICODE_DIVE_DEEPSEEK_TTS_VOICE", cfg.DeepSeekTTSVoice),
		APIKey:  key,
		Timeout: cfg.TTSTimeout,
	})
	if err != nil {
		t.Fatalf("NewDeepSeekSynthesizer: %v", err)
	}
	svc.SetAgentSynthesizer(synth)

	events := make(chan live.Event, 256)
	svc.SetLiveSink(func(ev live.Event) error {
		events <- ev
		return nil
	})
	start, err := svc.StartAgent(protocol.AgentStartParams{
		Planner:      "deepseek",
		Instructions: "You are in a mock desktop test. Use the observe tool once to see the active window, then answer the user's question from the screen in one short sentence. Do not click, type or ask questions.",
	})
	if err != nil {
		t.Fatalf("StartAgent: %v", err)
	}
	pcm, err := readWAVPCM(filepath.Join("..", "..", "..", "eval", "fixtures", "audio", "voice-fixture-read-title.wav"))
	if err != nil {
		t.Fatalf("read fixture: %v", err)
	}
	if err := svc.AppendAgentAudio(start.SessionID, 1, pcm, 16000, 0); err != nil {
		t.Fatalf("AppendAgentAudio: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	result, err := svc.CommitAgentAudio(ctx, start.SessionID)
	if err != nil {
		t.Fatalf("CommitAgentAudio: %v", err)
	}
	if strings.TrimSpace(result.Transcript) == "" {
		t.Fatal("empty transcript")
	}
	t.Logf("transcript: %q", result.Transcript)
	var output string
	var toolNames []string
	var sawError, sawAudio bool
	var audioBytes int
	for _, ev := range drainServiceEvents(events) {
		switch ev.Type {
		case live.EventToolCall:
			toolNames = append(toolNames, ev.Name)
		case live.EventOutputText:
			if ev.Final {
				output = ev.Text
			}
		case live.EventOutputAudio:
			if len(ev.PCM) > 0 && ev.SampleRate > 0 {
				sawAudio = true
				audioBytes = len(ev.PCM)
			}
		case live.EventError:
			sawError = true
			t.Errorf("agent error: %s", ev.Message)
		}
	}
	if sawError {
		t.Fatal("voice agent reported an error")
	}
	if strings.TrimSpace(output) == "" {
		t.Fatal("expected final assistant output text")
	}
	if !sawAudio {
		t.Fatal("expected synthesized output_audio event")
	}
	observed := false
	for _, name := range toolNames {
		if name == "observe" {
			observed = true
		}
	}
	if !observed {
		t.Fatalf("expected DeepSeek planner to call observe with an image, got tools %v", toolNames)
	}
	t.Logf("assistant: %q; tools=%v; synthesized %d bytes", output, toolNames, audioBytes)
}

func envOrBool(name string, fallback bool) bool {
	value := strings.ToLower(strings.TrimSpace(os.Getenv(name)))
	switch value {
	case "":
		return fallback
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	default:
		return fallback
	}
}
