package live

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type stepTestSession struct {
	*voiceTestSession
	cfg     Config
	adapter *stepTestAdapter

	mu          sync.Mutex
	texts       []string
	frames      int
	toolResults []ToolResult
	closed      bool
}

func (s *stepTestSession) SendFrame(context.Context, ImageFrame) error {
	s.mu.Lock()
	s.frames++
	s.mu.Unlock()
	return nil
}

func (s *stepTestSession) SendText(_ context.Context, text string) error {
	s.mu.Lock()
	s.texts = append(s.texts, text)
	s.mu.Unlock()
	return nil
}

func (s *stepTestSession) SendToolResult(_ context.Context, result ToolResult) error {
	s.mu.Lock()
	s.toolResults = append(s.toolResults, result)
	s.mu.Unlock()
	return nil
}

func (s *stepTestSession) Close(context.Context) error {
	s.mu.Lock()
	s.closed = true
	s.mu.Unlock()
	return nil
}

func (s *stepTestSession) snapshot() (texts []string, frames int, toolResults []ToolResult, closed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.texts...), s.frames, append([]ToolResult(nil), s.toolResults...), s.closed
}

type stepTestAdapter struct {
	mu      sync.Mutex
	configs []Config
	opened  chan *stepTestSession
}

func newStepTestAdapter() *stepTestAdapter {
	return &stepTestAdapter{opened: make(chan *stepTestSession, 8)}
}

func (a *stepTestAdapter) Info() ProviderInfo {
	info := (&voiceTestAdapter{}).Info()
	info.ID = "step-test"
	info.Name = "Step Test"
	return info
}

func (a *stepTestAdapter) SupportsStepSessions() bool { return true }

func (a *stepTestAdapter) Open(ctx context.Context, cfg Config, sink Sink) (Session, error) {
	session := &stepTestSession{
		voiceTestSession: &voiceTestSession{ctx: ctx, sink: sink},
		cfg:              cfg,
		adapter:          a,
	}
	a.mu.Lock()
	a.configs = append(a.configs, cfg)
	a.mu.Unlock()
	a.opened <- session
	return session, nil
}

func waitStepSession(t *testing.T, adapter *stepTestAdapter, timeout time.Duration) *stepTestSession {
	t.Helper()
	select {
	case session := <-adapter.opened:
		return session
	case <-time.After(timeout):
		t.Fatal("timed out waiting for provider session")
		return nil
	}
}

func waitForCondition(t *testing.T, timeout time.Duration, check func() bool, msg string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if check() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal(msg)
}

func TestManagerStepSessionsResetProviderAfterToolResult(t *testing.T) {
	adapter := newStepTestAdapter()
	sink := newRecordingSink()
	mgr := NewManager(NewRegistry(adapter), context.Background(), WithDependencies(Dependencies{
		Bridge:       desktop.NewMockBridge(),
		Tools:        tools.NewRegistry(&voiceApprovalTool{}),
		PolicyConfig: policy.Config{Mode: policy.ModeAuto},
	}))
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	defer func() {
		_ = mgr.Stop("")
		mgr.Wait()
	}()
	if _, err := mgr.Start(Config{Provider: "step-test", Video: VideoConfig{Enabled: true, FPS: 1}}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	initial := waitStepSession(t, adapter, time.Second)
	if initial.cfg.VADMode != "" {
		t.Fatalf("initial session should use the listener VAD mode, got %q", initial.cfg.VADMode)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})

	initial.emit(Event{
		Type:      EventToolCall,
		CallID:    "call_click",
		Name:      "click",
		Arguments: json.RawMessage(`{"expected_effect":"the button was clicked"}`),
	})
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventToolResult && ev.CallID == "call_click"
	})

	step := waitStepSession(t, adapter, time.Second)
	if step.cfg.VADMode != "manual" {
		t.Fatalf("step session VAD mode = %q, want manual", step.cfg.VADMode)
	}
	waitForCondition(t, time.Second, func() bool {
		texts, _, _, _ := step.snapshot()
		return len(texts) > 0
	}, "step session did not receive a handoff text")
	texts, frames, _, _ := step.snapshot()
	if frames == 0 {
		t.Fatal("step session did not receive the latest screen frame")
	}
	if len(texts) != 1 || !strings.Contains(texts[0], "Continue the desktop task") ||
		!strings.Contains(texts[0], "Step: 1/16") || !strings.Contains(texts[0], "click") {
		t.Fatalf("unexpected step handoff text: %q", texts)
	}
	if _, _, results, _ := initial.snapshot(); len(results) != 0 {
		t.Fatalf("old session should not receive function_call_output in step mode: %+v", results)
	}
	waitForCondition(t, time.Second, func() bool {
		_, _, _, closed := initial.snapshot()
		return closed
	}, "old provider session was not closed after handoff")

	// A final answer in the step session returns to a fresh listener session.
	step.emit(Event{Type: EventTurnEnd, Reason: "completed"})
	listener := waitStepSession(t, adapter, time.Second)
	if listener.cfg.VADMode != "" {
		t.Fatalf("listener reset VAD mode = %q, want default", listener.cfg.VADMode)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})
	waitForCondition(t, time.Second, func() bool {
		_, _, _, closed := step.snapshot()
		return closed
	}, "step session was not closed after final answer")
}
