package live

import (
	"context"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestContextBudgetLevelsAndReset(t *testing.T) {
	budget := NewContextBudget(1000)
	if budget.Level() != ContextOK {
		t.Fatal("new budget should be OK")
	}
	budget.Reset(strings.Repeat("x", 1000)) // 250 tokens
	if budget.Soft() || budget.Hard() {
		t.Fatalf("unexpected level after system prompt: used=%d", budget.Used())
	}
	budget.AddTextTokens(250) // 500 used, soft threshold 450
	if !budget.Soft() || budget.Hard() {
		t.Fatalf("expected soft level, used=%d", budget.Used())
	}
	budget.AddTextTokens(200) // 700 used, hard threshold 650
	if !budget.Hard() {
		t.Fatalf("expected hard level, used=%d", budget.Used())
	}
	budget.Reset("system")
	if budget.Soft() || budget.Hard() {
		t.Fatalf("reset should clear budget: used=%d", budget.Used())
	}
}

func TestManagerContextBudgetResetsProvider(t *testing.T) {
	adapter := &voiceTestAdapter{opened: make(chan *voiceTestSession, 4)}
	sink := newRecordingSink()
	mgr := NewManager(NewRegistry(adapter), context.Background())
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	defer func() {
		_ = mgr.Stop("")
		mgr.Wait()
	}()
	if _, err := mgr.Start(Config{Provider: "voice-test"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var first *voiceTestSession
	select {
	case first = <-adapter.opened:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial session")
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})

	// voice-test advertises a 32k context; hard threshold is 24k tokens.
	large := strings.Repeat("中", 26000)
	first.emit(Event{Type: EventOutputText, Delta: large})
	first.emit(Event{Type: EventTurnEnd, Reason: "completed"})

	select {
	case second := <-adapter.opened:
		if second == first {
			t.Fatal("manager did not open a replacement provider session")
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for replacement session after context budget reset")
	}
}

func TestManagerContextBudgetMidTaskResetSendsHandoff(t *testing.T) {
	adapter := &voiceTestAdapter{opened: make(chan *voiceTestSession, 4)}
	sink := newRecordingSink()
	mgr := NewManager(NewRegistry(adapter), context.Background())
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	defer func() {
		_ = mgr.Stop("")
		mgr.Wait()
	}()
	if _, err := mgr.Start(Config{Provider: "voice-test"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var first *voiceTestSession
	select {
	case first = <-adapter.opened:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial session")
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})

	first.emit(Event{Type: EventOutputText, Delta: strings.Repeat("中", 26000)})
	ok := true
	first.emit(Event{Type: EventToolResult, CallID: "call_1", Name: "click", OK: &ok, Status: "verified"})

	var second *voiceTestSession
	select {
	case second = <-adapter.opened:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for mid-task replacement session")
	}
	if second == first {
		t.Fatal("expected a fresh provider session")
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		texts := second.textsSnapshot()
		if len(texts) == 1 && strings.Contains(texts[0], "Continue the desktop task") {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("mid-task handoff text not sent: %q", second.textsSnapshot())
}

func TestManagerContextLimitErrorResetsInsteadOfClosing(t *testing.T) {
	adapter := &voiceTestAdapter{opened: make(chan *voiceTestSession, 4)}
	sink := newRecordingSink()
	var closed, errorEmitted atomic.Bool
	mgr := NewManager(NewRegistry(adapter), context.Background())
	mgr.SetSink(func(ev Event) error {
		if ev.Type == EventClosed {
			closed.Store(true)
		}
		if ev.Type == EventError {
			errorEmitted.Store(true)
		}
		sink.emit(ev)
		return nil
	})
	defer func() {
		_ = mgr.Stop("")
		mgr.Wait()
	}()
	if _, err := mgr.Start(Config{Provider: "voice-test"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	var first *voiceTestSession
	select {
	case first = <-adapter.opened:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial session")
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})
	first.emit(Event{Type: EventError, Code: ErrorProtocol, Message: "<400> InternalError.Algo.InvalidParameter: The model input format error", Retryable: false})
	select {
	case second := <-adapter.opened:
		if second == first {
			t.Fatal("expected replacement session after context error")
		}
	case <-time.After(time.Second):
		t.Fatal("context error did not trigger a provider reset")
	}
	if closed.Load() {
		t.Fatal("context limit error should reset instead of closing the live session")
	}
	if errorEmitted.Load() {
		t.Fatal("context limit error should be handled silently without surfacing an error event")
	}
}

func TestManagerContextBudgetResetsRepeatedly(t *testing.T) {
	adapter := &voiceTestAdapter{opened: make(chan *voiceTestSession, 8)}
	sink := newRecordingSink()
	mgr := NewManager(NewRegistry(adapter), context.Background())
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	defer func() {
		_ = mgr.Stop("")
		mgr.Wait()
	}()
	if _, err := mgr.Start(Config{Provider: "voice-test"}); err != nil {
		t.Fatalf("Start: %v", err)
	}
	current := waitVoiceSession(t, adapter)
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})
	large := strings.Repeat("中", 26000)
	for i := 0; i < 3; i++ {
		current.emit(Event{Type: EventOutputText, Delta: large})
		current.emit(Event{Type: EventTurnEnd, Reason: "completed"})
		next := waitVoiceSession(t, adapter)
		if next == current {
			t.Fatalf("reset %d reused the old provider session", i+1)
		}
		current = next
	}
}

func waitVoiceSession(t *testing.T, adapter *voiceTestAdapter) *voiceTestSession {
	t.Helper()
	select {
	case session := <-adapter.opened:
		return session
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for voice-test session")
		return nil
	}
}
