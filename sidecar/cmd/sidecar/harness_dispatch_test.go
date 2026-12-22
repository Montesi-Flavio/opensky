package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

type harnessScriptAdapter struct{}

func (harnessScriptAdapter) Info() live.ProviderInfo {
	return live.ProviderInfo{
		ID:     "harness-script",
		Name:   "Harness Script",
		Models: []live.ModelInfo{{ID: "script", Label: "Script", Default: true}},
		Capabilities: live.Capabilities{
			Transports:   []string{"local"},
			AudioInRates: []int{16000},
			ToolCalling:  true,
			VADModes:     []string{"local"},
		},
	}
}

func (harnessScriptAdapter) Open(_ context.Context, _ live.Config, sink live.Sink) (live.Session, error) {
	return &harnessScriptSession{sink: sink}, nil
}

type harnessScriptSession struct {
	sink live.Sink
}

func (s *harnessScriptSession) SendAudio(context.Context, live.AudioFrame) error { return nil }
func (s *harnessScriptSession) SendFrame(context.Context, live.ImageFrame) error { return nil }
func (s *harnessScriptSession) SendText(_ context.Context, text string) error {
	s.sink.Emit(live.Event{Type: live.EventInputTranscript, Role: "user", Text: text, Final: true})
	s.sink.Emit(live.Event{
		Type:      live.EventToolCall,
		CallID:    "call_dispatch_1",
		Name:      "dispatch_harness_task",
		Arguments: json.RawMessage(`{"prompt":"Reply with exactly the single word READY. Do not call any tools and do not modify any files."}`),
	})
	return nil
}
func (s *harnessScriptSession) SendToolResult(context.Context, live.ToolResult) error { return nil }
func (s *harnessScriptSession) Interrupt(context.Context) error                       { return nil }
func (s *harnessScriptSession) Close(context.Context) error                           { return nil }

type dispatchTestReader struct {
	h         *harness
	events    []live.Event
	responses map[string]wireMessage
}

func newDispatchTestReader(h *harness) *dispatchTestReader {
	return &dispatchTestReader{h: h, responses: make(map[string]wireMessage)}
}

func (r *dispatchTestReader) pumpWithin(t *testing.T, timeout time.Duration) {
	t.Helper()
	select {
	case line, ok := <-r.h.lines:
		if !ok {
			t.Fatal("output stream closed")
		}
		var msg wireMessage
		if err := json.Unmarshal([]byte(line), &msg); err != nil {
			t.Fatalf("unmarshal output line %q: %v", line, err)
		}
		if len(msg.ID) == 0 {
			if msg.Method == "live.event" {
				r.events = append(r.events, decodeLiveEvent(t, msg))
			}
			return
		}
		r.responses[string(msg.ID)] = msg
	case <-time.After(timeout):
		t.Fatalf("timed out waiting for sidecar output (%s)", timeout)
	}
}

func (r *dispatchTestReader) pump() {
	r.pumpWithin(r.h.t, 5*time.Second)
}

func (r *dispatchTestReader) waitResponse(t *testing.T, id string) wireMessage {
	t.Helper()
	for {
		if msg, ok := r.responses[id]; ok {
			delete(r.responses, id)
			return msg
		}
		r.pump()
	}
}

func (r *dispatchTestReader) waitEvent(t *testing.T, match func(live.Event) bool) live.Event {
	t.Helper()
	return r.waitEventWithin(t, 5*time.Second, match)
}

func (r *dispatchTestReader) waitEventWithin(t *testing.T, timeout time.Duration, match func(live.Event) bool) live.Event {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		for i, event := range r.events {
			if match(event) {
				r.events = append(r.events[:i], r.events[i+1:]...)
				return event
			}
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			t.Fatalf("timed out waiting for live event (%s)", timeout)
		}
		r.pumpWithin(t, remaining)
	}
}

func TestSidecarHarnessDispatchRPCFlowAgainstRealAgentHost(t *testing.T) {
	entry := os.Getenv("ICODE_DIVE_AGENT_HOST_ENTRY")
	if entry == "" {
		if absolute, err := filepath.Abs(filepath.Join("..", "..", "..", "agent-host", "dist", "index.js")); err == nil {
			entry = absolute
		}
	}
	if info, err := os.Stat(entry); err != nil || info.IsDir() {
		t.Skip("agent-host/dist/index.js is not built")
	}
	node := os.Getenv("ICODE_DIVE_AGENT_HOST_NODE")
	if node == "" {
		found, err := exec.LookPath("node")
		if err != nil {
			t.Skip("node is not available")
		}
		node = found
	}

	root := t.TempDir()
	project := filepath.Join(root, "project")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	realHarness := os.Getenv("ICODE_DIVE_REAL_HARNESS")
	if realHarness == "" {
		binDir := filepath.Join(root, "bin")
		if err := os.MkdirAll(binDir, 0o755); err != nil {
			t.Fatal(err)
		}
		fakeClaude := `#!/bin/sh
if [ "$1" = "--version" ]; then
  echo "9.9.9"
  exit 0
fi
cat > .dive_prompt.txt
echo "{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"native_sidecar_1\"}"
echo "{\"type\":\"result\",\"result\":\"sidecar integration done\"}"
`
		if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(fakeClaude), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	}
	t.Setenv("ICODE_DIVE_AGENT_HOST_ENTRY", entry)
	t.Setenv("ICODE_DIVE_AGENT_HOST_NODE", node)

	h := newHarness(t)
	h.svc.RegisterLiveAdapter(harnessScriptAdapter{})
	reader := newDispatchTestReader(h)

	h.send(map[string]any{
		"jsonrpc": "2.0", "id": 1, "method": "live.start",
		"params": map[string]any{"provider": "harness-script"},
	})
	startMsg := reader.waitResponse(t, "1")
	if startMsg.Error != nil {
		t.Fatalf("live.start error: %+v", startMsg.Error)
	}
	reader.waitEvent(t, func(ev live.Event) bool {
		return ev.Type == live.EventState && ev.State == live.StateListening
	})

	h.send(map[string]any{
		"jsonrpc": "2.0", "id": 2, "method": "live.text",
		"params": map[string]any{"sessionId": "live_1", "text": "dispatch the coding task"},
	})
	textMsg := reader.waitResponse(t, "2")
	if textMsg.Error != nil {
		t.Fatalf("live.text error: %+v", textMsg.Error)
	}
	choiceEvent := reader.waitEvent(t, func(ev live.Event) bool {
		return ev.Type == live.EventHarnessChoice && ev.HarnessChoice != nil && ev.HarnessChoice.Status == "needs_folder"
	})
	pendingID := choiceEvent.HarnessChoice.PendingID
	if pendingID == "" {
		t.Fatal("needs_folder choice has no pendingId")
	}
	if len(choiceEvent.HarnessChoice.Workspaces) != 0 {
		t.Fatalf("unexpected initial workspaces: %+v", choiceEvent.HarnessChoice.Workspaces)
	}
	if choiceEvent.HarnessChoice.OriginalText != "dispatch the coding task" {
		t.Fatalf("unexpected original voice text: %q", choiceEvent.HarnessChoice.OriginalText)
	}
	if !strings.Contains(choiceEvent.HarnessChoice.FinalPrompt, "Reply with exactly the single word READY") {
		t.Fatalf("missing final prompt on handoff event: %q", choiceEvent.HarnessChoice.FinalPrompt)
	}

	// Trusted desktop folder selection and prompt edit resolve the same pending choice.
	editedPrompt := "Edited handoff prompt: reply with READY."
	h.send(map[string]any{
		"jsonrpc": "2.0", "id": 3, "method": "harness.choice.resolve",
		"params": map[string]any{
			"pendingId": pendingID,
			"action":    "select_folder",
			"path":      project,
			"prompt":    editedPrompt,
		},
	})
	resolveMsg := reader.waitResponse(t, "3")
	if resolveMsg.Error != nil {
		t.Fatalf("harness.choice.resolve error: %+v", resolveMsg.Error)
	}
	resolveResult := resultMap(t, resolveMsg)
	if resolveResult["started"] != true || resolveResult["workspaceName"] != "project" {
		t.Fatalf("unexpected resolve result: %#v", resolveResult)
	}

	resolved := reader.waitEvent(t, func(ev live.Event) bool {
		return ev.Type == live.EventHarnessChoice && ev.HarnessChoice != nil && ev.HarnessChoice.Status == "resolved"
	})
	if resolved.HarnessChoice.WorkspaceName != "project" || resolved.HarnessChoice.HarnessLabel != "Claude Code" {
		t.Fatalf("unexpected resolved event: %+v", resolved.HarnessChoice)
	}
	waitTimeout := 5 * time.Second
	if realHarness != "" {
		waitTimeout = 2 * time.Minute
	}
	statusEvent := reader.waitEventWithin(t, waitTimeout, func(ev live.Event) bool {
		return ev.Type == live.EventHarnessStatus && ev.HarnessStatus != nil && ev.HarnessStatus.State == "completed"
	})
	if statusEvent.HarnessStatus.WorkspaceName != "project" || statusEvent.HarnessStatus.Harness != "claude" {
		t.Fatalf("unexpected completed event: %+v", statusEvent.HarnessStatus)
	}
	if realHarness == "" {
		delivered, err := os.ReadFile(filepath.Join(project, ".dive_prompt.txt"))
		if err != nil {
			t.Fatalf("read delivered prompt: %v", err)
		}
		if strings.TrimSpace(string(delivered)) != editedPrompt {
			t.Fatalf("agent host received prompt %q, want %q", string(delivered), editedPrompt)
		}
	}

	h.send(map[string]any{
		"jsonrpc": "2.0", "id": 4, "method": "live.stop",
		"params": map[string]any{"sessionId": "live_1"},
	})
	stopMsg := reader.waitResponse(t, "4")
	if stopMsg.Error != nil {
		t.Fatalf("live.stop error: %+v", stopMsg.Error)
	}
}
