package service

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

func newAgentService(t *testing.T, policy string, p planner.Planner) *Service {
	t.Helper()
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Policy = policy
	cfg.ClarifyGate = config.ClarifyOff
	svc := New(cfg, desktop.NewMockBridge())
	t.Cleanup(func() { _ = svc.Shutdown(2 * time.Second) })
	svc.RegisterAgentPlanner("mock", p)
	return svc
}

// Searching the disks, saving what is said and carrying it on are opt-ins in
// agent sessions as in realtime ones.
func TestAgentSessionOptIns(t *testing.T) {
	for name, on := range map[string]bool{"off": false, "on": true} {
		t.Run(name, func(t *testing.T) {
			p := &scriptedPlanner{responses: []planner.Response{
				{ToolCalls: []model.ToolCall{{ID: "f", Name: tools.FindFilesToolName, Input: json.RawMessage(`{"query":""}`)}}},
				{Text: "Your cat is called Micia."}, {Text: "Micia."},
			}}
			svc := newAgentService(t, config.PolicyAuto, p)
			run := func(text string) (protocol.AgentStartResult, string) {
				t.Helper()
				start, err := svc.StartAgent(protocol.AgentStartParams{Planner: "mock", FileSearch: on, SaveTranscript: on, ContinueRecent: on})
				if err != nil {
					t.Fatal(err)
				}
				if err := svc.SendAgentText(context.Background(), start.SessionID, text); err != nil {
					t.Fatal(err)
				}
				if _, err := svc.StopAgent(start.SessionID); err != nil {
					t.Fatal(err)
				}
				saved, err := svc.GetRun(start.SessionID)
				if err != nil {
					t.Fatal(err)
				}
				journal, _ := json.Marshal(saved.Events)
				return start, string(journal)
			}
			first, journal := run("what is my cat called?")
			declared := false
			for _, def := range p.requests[0].Tools {
				declared = declared || def.Name == tools.FindFilesToolName
			}
			refused := strings.Contains(p.requests[1].Messages[2].Text, "unknown tool")
			if declared != on || refused == on {
				t.Errorf("find_files declared %v, refused %v: %s", declared, refused, p.requests[1].Messages[2].Text)
			}
			if got := strings.Contains(journal, "Micia") && strings.Contains(journal, live.JournalUserText); got != on || (!on && strings.Contains(journal, "cat")) {
				t.Errorf("journal: %s", journal)
			}
			if !strings.Contains(journal, `"toolCallId":"f"`) {
				t.Errorf("the history cannot show the call: %s", journal)
			}
			second, _ := run("say it again")
			if (second.ContinuedFrom == first.SessionID) != on || strings.Contains(p.requests[2].Instructions, "You: Your cat is called Micia.") != on {
				t.Errorf("continued from %q", second.ContinuedFrom)
			}
		})
	}
}

// The result of act has the id of act, not that of the step that asked.
func TestAgentHearsRequestsAfterAnApprovalInAct(t *testing.T) {
	p := &scriptedPlanner{responses: []planner.Response{
		{ToolCalls: []model.ToolCall{{ID: "a", Name: "act", Input: json.RawMessage(`{"steps":[{"tool":"press","input":{"keys":["return"]}}]}`)}}},
		{Text: "Denied."},
	}}
	svc := newAgentService(t, config.PolicyReview, p)
	svc.SetLiveSink(func(ev live.Event) error {
		if ev.Type == live.EventApprovalRequest {
			go func() { _, _ = svc.Confirm(ev.RequestID, false, false) }()
		}
		return nil
	})
	start, err := svc.StartAgent(protocol.AgentStartParams{Planner: "mock"})
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SendAgentText(context.Background(), start.SessionID, "press enter"); err != nil {
		t.Fatal(err)
	}
	svc.activeAgent.mu.Lock()
	defer svc.activeAgent.mu.Unlock()
	if len(p.requests) != 2 || !strings.Contains(p.requests[1].Messages[2].Text, "approval denied") {
		t.Fatalf("no approval was asked: %+v", p.requests)
	}
	if svc.activeAgent.approvalCallID != "" {
		t.Fatal("the next utterance would be taken as an answer")
	}
}
