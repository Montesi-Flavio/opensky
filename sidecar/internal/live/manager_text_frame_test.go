package live

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

type orderRecordingAdapter struct {
	mu    sync.Mutex
	order []string
}

func (a *orderRecordingAdapter) Info() ProviderInfo { return NewMockAdapter().Info() }
func (a *orderRecordingAdapter) Open(ctx context.Context, cfg Config, sink Sink) (Session, error) {
	sess, err := NewMockAdapter().Open(ctx, cfg, sink)
	if err != nil {
		return nil, err
	}
	return &orderRecordingSession{Session: sess, adapter: a}, nil
}
func (a *orderRecordingAdapter) add(item string) {
	a.mu.Lock()
	a.order = append(a.order, item)
	a.mu.Unlock()
}
func (a *orderRecordingAdapter) snapshot() []string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return append([]string(nil), a.order...)
}

type orderRecordingSession struct {
	Session
	adapter *orderRecordingAdapter
}

func (s *orderRecordingSession) SendFrame(ctx context.Context, frame ImageFrame) error {
	s.adapter.add("frame")
	return s.Session.SendFrame(ctx, frame)
}
func (s *orderRecordingSession) SendText(ctx context.Context, text string) error {
	s.adapter.add("text")
	return s.Session.SendText(ctx, text)
}

func TestManagerCapturesFrameBeforeText(t *testing.T) {
	adapter := &orderRecordingAdapter{}
	sink := newRecordingSink()
	mgr := NewManager(
		NewRegistry(adapter),
		context.Background(),
		WithDependencies(Dependencies{Bridge: desktop.NewMockBridge()}),
	)
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	defer mgr.Wait()

	result, err := mgr.Start(Config{
		Provider: "mock",
		Video:    VideoConfig{Enabled: true, FPS: 1},
	})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})
	if err := mgr.SendText(result.SessionID, "look at this"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventOutputText && ev.Delta == "reply to: look at this"
	})
	order := adapter.snapshot()
	if len(order) < 2 || order[0] != "frame" || order[1] != "text" {
		t.Fatalf("expected frame before text, got %v", order)
	}
	if err := mgr.Stop(result.SessionID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool { return ev.Type == EventClosed })
}

type blockingInterruptAdapter struct {
	started chan struct{}
	release chan struct{}
}

func (a *blockingInterruptAdapter) Info() ProviderInfo { return NewMockAdapter().Info() }
func (a *blockingInterruptAdapter) Open(ctx context.Context, cfg Config, sink Sink) (Session, error) {
	sess, err := NewMockAdapter().Open(ctx, cfg, sink)
	if err != nil {
		return nil, err
	}
	return &blockingInterruptSession{Session: sess, adapter: a}, nil
}

type blockingInterruptSession struct {
	Session
	adapter *blockingInterruptAdapter
}

func (s *blockingInterruptSession) Interrupt(ctx context.Context) error {
	close(s.adapter.started)
	<-s.adapter.release
	return s.Session.Interrupt(ctx)
}

func TestManagerInterruptWaitsForProviderCancel(t *testing.T) {
	adapter := &blockingInterruptAdapter{
		started: make(chan struct{}),
		release: make(chan struct{}),
	}
	sink := newRecordingSink()
	mgr := NewManager(NewRegistry(adapter), context.Background())
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	defer mgr.Wait()

	result, err := mgr.Start(Config{Provider: "mock"})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})
	done := make(chan error, 1)
	go func() { done <- mgr.Interrupt(result.SessionID) }()
	select {
	case <-adapter.started:
	case <-time.After(time.Second):
		t.Fatal("provider Interrupt was not called")
	}
	select {
	case err := <-done:
		t.Fatalf("Interrupt returned before provider cancel completed: %v", err)
	case <-time.After(50 * time.Millisecond):
	}
	close(adapter.release)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Interrupt: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("Interrupt did not return after provider cancel completed")
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventTurnEnd && ev.Reason == "interrupted"
	})
	if err := mgr.Stop(result.SessionID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}
