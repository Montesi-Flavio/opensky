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

// TestQwenAgentLiveVoice exercises the real Qwen full-stack voice path:
// push-to-talk PCM → Qwen Audio 3.1 ASR → Qwen3.8-Max planner with tools and
// screenshot input → Qwen Audio 3.1 TTS. It is opt-in so CI never spends
// provider credits:
//
//	ICODE_DIVE_QWEN_API_KEY=... ICODE_DIVE_QWEN_WORKSPACE_ID=ws-... \
//	  go test ./internal/service -run TestQwenAgentLiveVoice -v
func TestQwenAgentLiveVoice(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_API_KEY"))
	workspace := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_WORKSPACE_ID"))
	if key == "" || workspace == "" {
		t.Skip("set ICODE_DIVE_QWEN_API_KEY and ICODE_DIVE_QWEN_WORKSPACE_ID to run the Qwen agent live test")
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

	region := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_REGION"))
	p, err := planner.NewQwen(planner.QwenConfig{
		WorkspaceID:     workspace,
		Region:          region,
		Model:           envOr("ICODE_DIVE_QWEN_MODEL", cfg.QwenModel),
		APIKey:          key,
		ReasoningEffort: envOr("ICODE_DIVE_QWEN_REASONING_EFFORT", cfg.QwenReasoningEffort),
		MaxTokens:       cfg.QwenMaxTokens,
		Timeout:         cfg.QwenTimeout,
	})
	if err != nil {
		t.Fatalf("NewQwen: %v", err)
	}
	svc.RegisterAgentPlanner("qwen", p)
	tr, err := speech.NewQwenTranscriber(speech.QwenTranscriberConfig{
		WorkspaceID: workspace,
		Region:      region,
		Model:       envOr("ICODE_DIVE_QWEN_ASR_MODEL", cfg.QwenASRModel),
		APIKey:      key,
		Timeout:     cfg.STTTimeout,
	})
	if err != nil {
		t.Fatalf("NewQwenTranscriber: %v", err)
	}
	svc.SetAgentTranscriber(tr)
	synth, err := speech.NewQwenSynthesizer(speech.QwenSynthesizerConfig{
		WorkspaceID: workspace,
		Region:      region,
		Model:       envOr("ICODE_DIVE_QWEN_TTS_MODEL", cfg.QwenTTSModel),
		VoiceID:     envOr("ICODE_DIVE_QWEN_TTS_VOICE", cfg.QwenTTSVoice),
		APIKey:      key,
		Timeout:     cfg.TTSTimeout,
	})
	if err != nil {
		t.Fatalf("NewQwenSynthesizer: %v", err)
	}
	svc.SetAgentSynthesizer(synth)

	events := make(chan live.Event, 256)
	svc.SetLiveSink(func(ev live.Event) error {
		events <- ev
		return nil
	})
	start, err := svc.StartAgent(protocol.AgentStartParams{
		Planner:      "qwen",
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
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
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
		t.Fatalf("expected Qwen planner to call observe with an image, got tools %v", toolNames)
	}
	t.Logf("assistant: %q; tools=%v; synthesized %d bytes", output, toolNames, audioBytes)
}
