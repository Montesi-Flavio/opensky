package service

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
)

type scriptedPlanner struct {
	mu        sync.Mutex
	responses []planner.Response
	requests  []planner.Request
}

func (p *scriptedPlanner) Complete(_ context.Context, req planner.Request) (planner.Response, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.requests = append(p.requests, req)
	if len(p.responses) == 0 {
		return planner.Response{}, fmt.Errorf("no scripted response")
	}
	resp := p.responses[0]
	p.responses = p.responses[1:]
	return resp, nil
}

func TestServiceAgentMockFlow(t *testing.T) {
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
	svc.RegisterLiveAdapter(live.NewMockAdapter())

	p := &scriptedPlanner{responses: []planner.Response{
		{ToolCalls: []model.ToolCall{{ID: "c1", Name: "observe", Input: json.RawMessage(`{}`)}}},
		{ToolCalls: []model.ToolCall{{ID: "c2", Name: "done", Input: json.RawMessage(`{"summary":"window inspected"}`)}}},
	}}
	svc.RegisterAgentPlanner("mock", p)

	events := make(chan live.Event, 128)
	svc.SetLiveSink(func(ev live.Event) error {
		events <- ev
		return nil
	})

	start, err := svc.StartAgent(protocol.AgentStartParams{Planner: "mock", Model: "mock-1"})
	if err != nil {
		t.Fatalf("StartAgent: %v", err)
	}
	if start.Mode != "agent" || start.Planner != "mock" || start.State != live.StateReady {
		t.Fatalf("unexpected start result: %+v", start)
	}
	if _, err := svc.StartAgent(protocol.AgentStartParams{Planner: "mock"}); err == nil {
		t.Fatal("second StartAgent should fail")
	} else {
		assertServiceErrorCode(t, err, CodeAgentBusy)
	}
	if _, err := svc.StartLive(live.Config{Provider: "mock"}); err == nil {
		t.Fatal("StartLive while agent active should fail")
	} else {
		assertServiceErrorCode(t, err, CodeLiveBusy)
	}

	if err := svc.SendAgentText(context.Background(), start.SessionID, "inspect the window"); err != nil {
		t.Fatalf("SendAgentText: %v", err)
	}
	evs := drainServiceEvents(events)
	var sawCall, sawResult, sawDone, sawTurnEnd bool
	for _, ev := range evs {
		switch ev.Type {
		case live.EventToolCall:
			if ev.Name == "observe" {
				sawCall = true
			}
			if ev.Name == "done" {
				sawDone = true
			}
		case live.EventToolResult:
			if ev.Name == "observe" && ev.OK != nil && *ev.OK {
				sawResult = true
			}
		case live.EventTurnEnd:
			sawTurnEnd = true
		}
	}
	if !sawCall || !sawResult || !sawDone || !sawTurnEnd {
		t.Fatalf("missing events: call=%v result=%v done=%v end=%v all=%+v", sawCall, sawResult, sawDone, sawTurnEnd, evs)
	}
	if len(p.requests) != 2 {
		t.Fatalf("planner requests = %d, want 2", len(p.requests))
	}

	runs, err := svc.ListRuns(10)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs.Runs) != 1 || runs.Runs[0].Mode != "agent" || runs.Runs[0].Text != "inspect the window" {
		t.Fatalf("unexpected runs: %+v", runs.Runs)
	}
	detail, err := svc.GetRun(runs.Runs[0].RunID)
	if err != nil || len(detail.Events) == 0 {
		t.Fatalf("GetRun = %+v, %v", detail, err)
	}

	if err := svc.SendAgentText(context.Background(), "missing", "x"); err == nil {
		t.Fatal("SendAgentText unknown should fail")
	} else {
		assertServiceErrorCode(t, err, CodeAgentNotFound)
	}

	stop, err := svc.StopAgent(start.SessionID)
	if err != nil || !stop.OK {
		t.Fatalf("StopAgent = %+v, %v", stop, err)
	}
	evs = drainServiceEvents(events)
	var sawClosed bool
	for _, ev := range evs {
		if ev.Type == live.EventClosed {
			sawClosed = true
		}
	}
	if !sawClosed {
		t.Fatalf("expected closed event, got %+v", evs)
	}
	runs, err = svc.ListRuns(10)
	if err != nil || len(runs.Runs) != 1 || runs.Runs[0].FinishReason != "stopped" || runs.Runs[0].FinishedAt == nil {
		t.Fatalf("unexpected finalized run: %+v, %v", runs.Runs, err)
	}

	// After stopping the agent session, a new session can start again.
	if _, err := svc.StartAgent(protocol.AgentStartParams{Planner: "mock"}); err != nil {
		t.Fatalf("StartAgent after stop: %v", err)
	}
}

func drainServiceEvents(ch chan live.Event) []live.Event {
	var out []live.Event
	for {
		select {
		case ev := <-ch:
			out = append(out, ev)
		default:
			return out
		}
	}
}
