package live

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type voiceApprovalTool struct {
	mu    sync.Mutex
	calls int
}

func (t *voiceApprovalTool) Name() string        { return "click" }
func (t *voiceApprovalTool) Description() string { return "click target" }
func (t *voiceApprovalTool) Idempotent() bool    { return false }
func (t *voiceApprovalTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"expected_effect": map[string]any{"type": "string"},
		},
	}
}
func (t *voiceApprovalTool) Execute(_ context.Context, _ model.ToolCall, _ tools.ToolEnv) tools.ToolResult {
	t.mu.Lock()
	t.calls++
	t.mu.Unlock()
	return tools.ToolResult{OK: true, Text: "clicked"}
}

func (t *voiceApprovalTool) callCount() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.calls
}

type voiceTestApprover struct {
	mu        sync.Mutex
	id        string
	decision  chan approval.Decision
	prepared  chan approval.Request
	confirmed []bool
}

func newVoiceTestApprover() *voiceTestApprover {
	return &voiceTestApprover{
		prepared: make(chan approval.Request, 4),
	}
}

func (a *voiceTestApprover) Prepare(req approval.Request) (*approval.Pending, error) {
	a.mu.Lock()
	a.id = "apr_voice"
	ch := make(chan approval.Decision, 1)
	a.decision = ch
	a.mu.Unlock()
	a.prepared <- req
	return &approval.Pending{
		RequestID: a.id,
		Wait: func(ctx context.Context) (approval.Decision, error) {
			select {
			case decision := <-ch:
				return decision, nil
			case <-ctx.Done():
				return approval.Decision{}, ctx.Err()
			}
		},
		Cancel: func() {},
	}, nil
}

func (a *voiceTestApprover) Confirm(requestID string, allow bool) error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if requestID != a.id || a.decision == nil {
		return errors.New("approval not found")
	}
	a.confirmed = append(a.confirmed, allow)
	decision := approval.Decision{Allowed: allow}
	if !allow {
		decision.Reason = "user denied the action"
	}
	select {
	case a.decision <- decision:
	default:
	}
	return nil
}

func (a *voiceTestApprover) ClearTask(string) {}

func (a *voiceTestApprover) confirmedCount() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return len(a.confirmed)
}

type voiceTestSession struct {
	ctx  context.Context
	sink Sink

	mu              sync.Mutex
	approvalPending bool
	toolResults     []ToolResult
	texts           []string
}

func (s *voiceTestSession) SendAudio(context.Context, AudioFrame) error { return nil }
func (s *voiceTestSession) SendFrame(context.Context, ImageFrame) error { return nil }
func (s *voiceTestSession) SendText(_ context.Context, text string) error {
	s.mu.Lock()
	s.texts = append(s.texts, text)
	s.mu.Unlock()
	return nil
}
func (s *voiceTestSession) textsSnapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.texts...)
}
func (s *voiceTestSession) SendToolResult(_ context.Context, result ToolResult) error {
	s.mu.Lock()
	s.toolResults = append(s.toolResults, result)
	s.mu.Unlock()
	return nil
}
func (s *voiceTestSession) Interrupt(context.Context) error { return nil }
func (s *voiceTestSession) Close(context.Context) error     { return nil }
func (s *voiceTestSession) SetApprovalPending(pending bool) {
	s.mu.Lock()
	s.approvalPending = pending
	s.mu.Unlock()
}
func (s *voiceTestSession) isApprovalPending() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.approvalPending
}
func (s *voiceTestSession) emit(ev Event) {
	if s.sink != nil {
		s.sink.Emit(ev)
	}
}

type voiceTestAdapter struct {
	opened chan *voiceTestSession
}

func (a *voiceTestAdapter) Info() ProviderInfo {
	return ProviderInfo{
		ID:     "voice-test",
		Name:   "Voice Test",
		Models: []ModelInfo{{ID: "voice-test-model", Default: true}},
		Capabilities: Capabilities{
			Transports:  []string{"local"},
			AudioOut:    true,
			VideoMode:   VideoModeFrames,
			MaxFPS:      1,
			ToolCalling: true,
			VADModes:    []string{"local"},
			MaxContext:  32000,
		},
	}
}

func (a *voiceTestAdapter) Open(ctx context.Context, _ Config, sink Sink) (Session, error) {
	s := &voiceTestSession{ctx: ctx, sink: sink}
	a.opened <- s
	return s, nil
}

func TestManagerApprovalModeTracksPendingActions(t *testing.T) {
	adapter := &voiceTestAdapter{opened: make(chan *voiceTestSession, 1)}
	approver := newVoiceTestApprover()
	tool := &voiceApprovalTool{}
	sink := newRecordingSink()
	deps := Dependencies{
		Bridge:          desktop.NewMockBridge(),
		Tools:           tools.NewRegistry(tool),
		Approver:        approver,
		PolicyConfig:    policy.Config{Mode: policy.ModeAuto, MaxActions: 10},
		SettleDelay:     time.Millisecond,
		DisableVerifier: true,
	}
	mgr := NewManager(NewRegistry(adapter), context.Background(), WithDependencies(deps))
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	defer func() {
		_ = mgr.Stop("")
		mgr.Wait()
	}()

	if _, err := mgr.Start(Config{Provider: "voice-test", Video: VideoConfig{Enabled: true, FPS: 1}}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var session *voiceTestSession
	select {
	case session = <-adapter.opened:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for session open")
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})

	session.emit(Event{
		Type:      EventToolCall,
		CallID:    "call_allow",
		Name:      "click",
		Arguments: json.RawMessage(`{"expected_effect":"delete the selected item"}`),
	})
	req := sink.waitFor(t, time.Second, func(ev Event) bool { return ev.Type == EventApprovalRequest })
	if req.RequestID == "" || req.CallID != "call_allow" {
		t.Fatalf("unexpected approval request: %+v", req)
	}
	deadline := time.Now().Add(time.Second)
	for !session.isApprovalPending() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if !session.isApprovalPending() {
		t.Fatal("provider session did not enter approval-pending mode")
	}
	if err := approver.Confirm(req.RequestID, true); err != nil {
		t.Fatalf("Confirm allow: %v", err)
	}
	result := sink.waitFor(t, 2*time.Second, func(ev Event) bool {
		return ev.Type == EventToolResult && ev.CallID == "call_allow"
	})
	if result.OK == nil || !*result.OK {
		t.Fatalf("approved click did not succeed: %+v", result)
	}
	if tool.callCount() != 1 {
		t.Fatalf("tool calls = %d, want 1", tool.callCount())
	}
	deadline = time.Now().Add(time.Second)
	for session.isApprovalPending() && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	if session.isApprovalPending() {
		t.Fatal("provider session stayed in approval-pending mode after tool result")
	}

	session.emit(Event{
		Type:      EventToolCall,
		CallID:    "call_deny",
		Name:      "click",
		Arguments: json.RawMessage(`{"expected_effect":"delete another item"}`),
	})
	req = sink.waitFor(t, time.Second, func(ev Event) bool { return ev.Type == EventApprovalRequest })
	if req.CallID != "call_deny" {
		t.Fatalf("unexpected second approval request: %+v", req)
	}
	if err := approver.Confirm(req.RequestID, false); err != nil {
		t.Fatalf("Confirm deny: %v", err)
	}
	result = sink.waitFor(t, 2*time.Second, func(ev Event) bool {
		return ev.Type == EventToolResult && ev.CallID == "call_deny"
	})
	if result.OK == nil || *result.OK {
		t.Fatalf("denied click should fail: %+v", result)
	}
	if tool.callCount() != 1 {
		t.Fatalf("denied tool must not execute; calls = %d", tool.callCount())
	}
}
