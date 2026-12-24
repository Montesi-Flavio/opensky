package service

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/speech"
)

func TestServiceAgentAudioCommitFlow(t *testing.T) {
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

	p := &scriptedPlanner{responses: []planner.Response{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "observe", Input: json.RawMessage(`{}`)}}},
		{ToolCalls: []model.ToolCall{{ID: "c2", Name: "done", Input: json.RawMessage(`{"summary":"window inspected"}`)}}},
	}}
	svc.RegisterAgentPlanner("mock", p)

	var clipped speech.AudioClip
	svc.SetAgentTranscriber(speech.TranscriberFunc(func(_ context.Context, clip speech.AudioClip) (speech.Transcript, error) {
		clipped = clip
		return speech.Transcript{Text: "inspect the window", Language: "en", DurationSeconds: 0.2}, nil
	}))

	events := make(chan live.Event, 128)
	svc.SetLiveSink(func(ev live.Event) error {
		events <- ev
		return nil
	})

	start, err := svc.StartAgent(protocol.AgentStartParams{Planner: "mock"})
	if err != nil {
		t.Fatalf("StartAgent: %v", err)
	}
	pcm := []byte{0, 0, 1, 0, 2, 0, 3, 0, 4, 0, 5, 0, 6, 0, 7, 0}
	if err := svc.AppendAgentAudio(start.SessionID, 1, pcm, 16000, 0); err != nil {
		t.Fatalf("AppendAgentAudio: %v", err)
	}
	result, err := svc.CommitAgentAudio(context.Background(), start.SessionID)
	if err != nil {
		t.Fatalf("CommitAgentAudio: %v", err)
	}
	if !result.OK || result.Transcript != "inspect the window" {
		t.Fatalf("unexpected commit result: %+v", result)
	}
	if len(clipped.PCM) != len(pcm) || clipped.SampleRate != 16000 || clipped.Channels != 1 || clipped.Format != "pcm16" {
		t.Fatalf("unexpected clip passed to transcriber: %+v", clipped)
	}
	if len(p.requests) != 2 || len(p.requests[0].Messages) != 1 || p.requests[0].Messages[0].Text != "inspect the window" {
		t.Fatalf("planner did not receive transcript: %+v", p.requests)
	}
	evs := drainServiceEvents(events)
	var sawTranscribing, sawTranscript, sawDone, sawTurnEnd bool
	for _, ev := range evs {
		switch ev.Type {
		case live.EventState:
			if ev.State == live.StateTranscribing {
				sawTranscribing = true
			}
		case live.EventInputTranscript:
			if ev.Final && ev.Text == "inspect the window" {
				sawTranscript = true
			}
		case live.EventToolCall:
			if ev.Name == "done" {
				sawDone = true
			}
		case live.EventTurnEnd:
			sawTurnEnd = true
		}
	}
	if !sawTranscribing || !sawTranscript || !sawDone || !sawTurnEnd {
		t.Fatalf("missing events: transcribing=%v transcript=%v done=%v end=%v all=%+v", sawTranscribing, sawTranscript, sawDone, sawTurnEnd, evs)
	}
}

func TestServiceAgentVoiceApprovalRoutesTranscriptWithoutPlannerTurn(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Policy = config.PolicyReview
	cfg.ClarifyGate = config.ClarifyOff
	svc := New(cfg, desktop.NewMockBridge())
	defer func() {
		if err := svc.Shutdown(2 * time.Second); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	}()

	p := &scriptedPlanner{responses: []planner.Response{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "observe", Input: json.RawMessage(`{}`)}}},
		{ToolCalls: []model.ToolCall{{ID: "c2", Name: "click", Input: json.RawMessage(`{"target":{"point":{"x":100,"y":100}}}`)}}},
		{Text: "Clicked after approval."},
	}}
	svc.RegisterAgentPlanner("mock", p)
	svc.SetAgentTranscriber(speech.TranscriberFunc(func(_ context.Context, clip speech.AudioClip) (speech.Transcript, error) {
		return speech.Transcript{Text: "yes", Language: "en", DurationSeconds: 0.2}, nil
	}))

	events := make(chan live.Event, 256)
	svc.SetLiveSink(func(ev live.Event) error {
		events <- ev
		return nil
	})

	start, err := svc.StartAgent(protocol.AgentStartParams{Planner: "mock"})
	if err != nil {
		t.Fatalf("StartAgent: %v", err)
	}
	sendDone := make(chan error, 1)
	go func() {
		sendDone <- svc.SendAgentText(context.Background(), start.SessionID, "click the fixture button")
	}()

	var approvalRequestID string
	deadline := time.After(5 * time.Second)
	for approvalRequestID == "" {
		select {
		case ev := <-events:
			if ev.Type == live.EventApprovalRequest {
				approvalRequestID = ev.RequestID
			}
		case err := <-sendDone:
			t.Fatalf("SendAgentText finished before approval request: %v", err)
		case <-deadline:
			t.Fatal("timed out waiting for approval request")
		}
	}
	if err := svc.AppendAgentAudio(start.SessionID, 1, []byte{0, 0, 1, 0}, 16000, 0); err != nil {
		t.Fatalf("AppendAgentAudio: %v", err)
	}
	commit, err := svc.CommitAgentAudio(context.Background(), start.SessionID)
	if err != nil {
		t.Fatalf("CommitAgentAudio: %v", err)
	}
	if !commit.OK || commit.Transcript != "yes" {
		t.Fatalf("unexpected commit result: %+v", commit)
	}

	p.mu.Lock()
	requestsBeforeConfirm := len(p.requests)
	p.mu.Unlock()
	if requestsBeforeConfirm != 2 {
		t.Fatalf("planner requests before confirm = %d, want 2", requestsBeforeConfirm)
	}

	var sawApprovalTranscript bool
	for {
		select {
		case ev := <-events:
			if ev.Type == live.EventInputTranscript && ev.Final && ev.Text == "yes" {
				sawApprovalTranscript = true
			}
		default:
			goto confirm
		}
	}
confirm:
	if !sawApprovalTranscript {
		t.Fatal("expected input_transcript event for spoken approval")
	}
	if _, err := svc.Confirm(approvalRequestID, true, false); err != nil {
		t.Fatalf("Confirm: %v", err)
	}
	select {
	case err := <-sendDone:
		if err != nil {
			t.Fatalf("SendAgentText: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("timed out waiting for approved turn to finish")
	}
	p.mu.Lock()
	requestsAfter := len(p.requests)
	p.mu.Unlock()
	if requestsAfter != 3 {
		t.Fatalf("planner requests after confirm = %d, want 3", requestsAfter)
	}
	if got := p.requests[2].Messages[0].Text; got != "click the fixture button" {
		t.Fatalf("planner conversation was polluted by approval utterance: %q", got)
	}
}
