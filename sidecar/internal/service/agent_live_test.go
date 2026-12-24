package service

import (
	"context"
	"encoding/binary"
	"fmt"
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

// TestMiniMaxAgentLive exercises the real MiniMax M4 planner through the
// turn-based agent loop. It is opt-in so CI never spends provider credits:
//
//	ICODE_DIVE_PLANNER_API_KEY=... go test ./internal/service -run TestMiniMaxAgentLive -v
func TestMiniMaxAgentLive(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_PLANNER_API_KEY"))
	if key == "" {
		t.Skip("ICODE_DIVE_PLANNER_API_KEY is not set")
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

	p, err := planner.NewMiniMax(planner.MiniMaxConfig{
		BaseURL:             envOr("ICODE_DIVE_PLANNER_BASE_URL", cfg.PlannerBaseURL),
		Model:               envOr("ICODE_DIVE_PLANNER_MODEL", cfg.PlannerModel),
		APIKey:              key,
		ReasoningEffort:     envOr("ICODE_DIVE_PLANNER_REASONING_EFFORT", cfg.PlannerReasoningEffort),
		MaxCompletionTokens: cfg.PlannerMaxCompletionTokens,
		Timeout:             cfg.PlannerTimeout,
	})
	if err != nil {
		t.Fatalf("NewMiniMax: %v", err)
	}
	svc.RegisterAgentPlanner("minimax", p)

	events := make(chan live.Event, 256)
	svc.SetLiveSink(func(ev live.Event) error {
		events <- ev
		return nil
	})
	start, err := svc.StartAgent(protocol.AgentStartParams{Planner: "minimax"})
	if err != nil {
		t.Fatalf("StartAgent: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()
	if err := svc.SendAgentText(ctx, start.SessionID,
		"Call the observe tool to capture the active window. Look at the screenshot, then call done with a one-sentence summary of what is visible. Do not ask the user any questions."); err != nil {
		t.Fatalf("SendAgentText: %v", err)
	}
	var toolNames []string
	var done, turnEnd, sawError bool
	for _, ev := range drainServiceEvents(events) {
		switch ev.Type {
		case live.EventToolCall:
			toolNames = append(toolNames, ev.Name)
		case live.EventToolResult:
			if ev.Name == "done" && ev.OK != nil && *ev.OK {
				done = true
			}
		case live.EventTurnEnd:
			turnEnd = true
		case live.EventError:
			sawError = true
			t.Errorf("agent error event: %s", ev.Message)
		}
	}
	if sawError || !done || !turnEnd {
		t.Fatalf("unexpected agent outcome: done=%v turnEnd=%v tools=%v", done, turnEnd, toolNames)
	}
	if len(toolNames) == 0 {
		t.Fatal("expected at least one tool call")
	}
	observed := false
	for _, name := range toolNames {
		if name == "observe" {
			observed = true
		}
	}
	if !observed {
		t.Fatalf("expected observe tool call to exercise image input, got %v", toolNames)
	}
}

// TestMiniMaxAgentLiveVoice exercises the real voice path: push-to-talk PCM →
// MiniMax asr-1.0 → agent planner (MiniMax M4) → tools/answer. It is opt-in.
func TestMiniMaxAgentLiveVoice(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_PLANNER_API_KEY"))
	if key == "" {
		t.Skip("ICODE_DIVE_PLANNER_API_KEY is not set")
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

	baseURL := envOr("ICODE_DIVE_STT_BASE_URL", envOr("ICODE_DIVE_PLANNER_BASE_URL", cfg.PlannerBaseURL))
	p, err := planner.NewMiniMax(planner.MiniMaxConfig{
		BaseURL:             envOr("ICODE_DIVE_PLANNER_BASE_URL", cfg.PlannerBaseURL),
		Model:               envOr("ICODE_DIVE_PLANNER_MODEL", cfg.PlannerModel),
		APIKey:              key,
		ReasoningEffort:     envOr("ICODE_DIVE_PLANNER_REASONING_EFFORT", cfg.PlannerReasoningEffort),
		MaxCompletionTokens: cfg.PlannerMaxCompletionTokens,
		Timeout:             cfg.PlannerTimeout,
	})
	if err != nil {
		t.Fatalf("NewMiniMax: %v", err)
	}
	svc.RegisterAgentPlanner("minimax", p)
	tr, err := speech.NewMiniMaxTranscriber(speech.MiniMaxTranscriberConfig{
		BaseURL:  baseURL,
		APIKey:   key,
		Language: envOr("ICODE_DIVE_STT_LANGUAGE", cfg.STTLanguage),
		Timeout:  cfg.STTTimeout,
	})
	if err != nil {
		t.Fatalf("NewMiniMaxTranscriber: %v", err)
	}
	svc.SetAgentTranscriber(tr)
	synth, err := speech.NewMiniMaxSynthesizer(speech.MiniMaxSynthesizerConfig{
		BaseURL:    envOr("ICODE_DIVE_TTS_BASE_URL", baseURL),
		Model:      envOr("ICODE_DIVE_TTS_MODEL", cfg.TTSModel),
		VoiceID:    envOr("ICODE_DIVE_TTS_VOICE", cfg.TTSVoice),
		APIKey:     key,
		SampleRate: cfg.TTSSampleRate,
		Timeout:    cfg.TTSTimeout,
	})
	if err != nil {
		t.Fatalf("NewMiniMaxSynthesizer: %v", err)
	}
	svc.SetAgentSynthesizer(synth)

	events := make(chan live.Event, 256)
	svc.SetLiveSink(func(ev live.Event) error {
		events <- ev
		return nil
	})
	start, err := svc.StartAgent(protocol.AgentStartParams{
		Planner:      "minimax",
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
	var sawError, sawAudio bool
	var audioBytes int
	for _, ev := range drainServiceEvents(events) {
		switch ev.Type {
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
	t.Logf("assistant: %q; synthesized %d bytes", output, audioBytes)
}

func readWAVPCM(path string) ([]byte, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	if len(data) < 12 || string(data[0:4]) != "RIFF" || string(data[8:12]) != "WAVE" {
		return nil, fmt.Errorf("not a WAV file: %s", path)
	}
	for i := 12; i+8 <= len(data); {
		chunkID := string(data[i : i+4])
		size := int(binary.LittleEndian.Uint32(data[i+4 : i+8]))
		if chunkID == "data" {
			start := i + 8
			end := start + size
			if end > len(data) {
				end = len(data)
			}
			return data[start:end], nil
		}
		i += 8 + size
	}
	return nil, fmt.Errorf("WAV data chunk missing: %s", path)
}
