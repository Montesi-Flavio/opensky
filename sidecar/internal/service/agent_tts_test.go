package service

import (
	"context"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/speech"
)

func TestServiceAgentSpeaksFinalAnswer(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Policy = config.PolicyAuto
	cfg.ClarifyGate = config.ClarifyOff
	svc := New(cfg, desktop.NewMockBridge())
	defer func() {
		if err := svc.Shutdown(2 * time.Second); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	}()

	p := &scriptedPlanner{responses: []planner.Response{{Text: "The task is complete."}}}
	svc.RegisterAgentPlanner("mock", p)
	var spokenText string
	svc.SetAgentSynthesizer(speech.SynthesizerFunc(func(_ context.Context, text string) (speech.Audio, error) {
		spokenText = text
		return speech.Audio{PCM: []byte{1, 0, 2, 0}, SampleRate: 24000, Channels: 1}, nil
	}))
	events := make(chan live.Event, 64)
	svc.SetLiveSink(func(ev live.Event) error {
		events <- ev
		return nil
	})
	start, err := svc.StartAgent(protocol.AgentStartParams{Planner: "mock"})
	if err != nil {
		t.Fatalf("StartAgent: %v", err)
	}
	if err := svc.SendAgentText(context.Background(), start.SessionID, "finish"); err != nil {
		t.Fatalf("SendAgentText: %v", err)
	}
	if spokenText != "The task is complete." {
		t.Fatalf("synthesized text = %q", spokenText)
	}
	var sawOutputText, sawSpeaking, sawAudio bool
	for _, ev := range drainServiceEvents(events) {
		switch ev.Type {
		case live.EventOutputText:
			sawOutputText = sawOutputText || ev.Final
		case live.EventState:
			if ev.State == live.StateSpeaking {
				sawSpeaking = true
			}
		case live.EventOutputAudio:
			if len(ev.PCM) == 4 && ev.SampleRate == 24000 {
				sawAudio = true
			}
		}
	}
	if !sawOutputText || !sawSpeaking || !sawAudio {
		t.Fatalf("missing events: text=%v speaking=%v audio=%v", sawOutputText, sawSpeaking, sawAudio)
	}
}
