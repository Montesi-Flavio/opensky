package live

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"
)

type recordingSink struct {
	mu     sync.Mutex
	events []Event
	ch     chan Event
}

func newRecordingSink() *recordingSink {
	return &recordingSink{ch: make(chan Event, 512)}
}

func (s *recordingSink) emit(ev Event) {
	s.mu.Lock()
	s.events = append(s.events, ev)
	s.mu.Unlock()
	s.ch <- ev
}

func (s *recordingSink) waitFor(t *testing.T, timeout time.Duration, match func(Event) bool) Event {
	t.Helper()
	deadline := time.After(timeout)
	for {
		select {
		case ev := <-s.ch:
			if match(ev) {
				return ev
			}
		case <-deadline:
			s.mu.Lock()
			defer s.mu.Unlock()
			t.Fatalf("timed out waiting for expected event; got %+v", s.events)
			return Event{}
		}
	}
}

func newTestManager() (*Manager, *recordingSink) {
	sink := newRecordingSink()
	mgr := NewManager(NewRegistry(NewMockAdapter()), context.Background())
	mgr.SetSink(func(ev Event) error {
		sink.emit(ev)
		return nil
	})
	return mgr, sink
}

func TestRegistryList(t *testing.T) {
	reg := NewRegistry(NewMockAdapter())
	list := reg.List()
	if len(list) != 1 || list[0].ID != "mock" {
		t.Fatalf("unexpected provider list: %+v", list)
	}
	if list[0].Capabilities.VideoMode != VideoModeFrames || list[0].Capabilities.MaxFPS != 1 {
		t.Fatalf("unexpected mock capabilities: %+v", list[0].Capabilities)
	}
	ids := reg.IDs()
	if len(ids) != 1 || ids[0] != "mock" {
		t.Fatalf("unexpected ids: %v", ids)
	}
	if _, ok := reg.Get("MOCK"); !ok {
		t.Fatal("provider lookup should be case-insensitive")
	}
}

func TestManagerMockAudioFlow(t *testing.T) {
	mgr, sink := newTestManager()
	defer mgr.Wait()

	result, err := mgr.Start(Config{Provider: "mock", OutputAudio: true, Video: VideoConfig{Enabled: true, FPS: 2}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if result.SessionID != "live_1" || result.State != StateConnecting || result.Model != mockModelID {
		t.Fatalf("unexpected start result: %+v", result)
	}
	if result.Capabilities.VideoMode != VideoModeFrames {
		t.Fatalf("unexpected capabilities: %+v", result.Capabilities)
	}

	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening && ev.SessionID == "live_1"
	})

	for i := 0; i < mockAudioFrameGoal; i++ {
		frame := make([]byte, 640)
		if err := mgr.AppendAudio("live_1", i+1, frame, 16000, int64(i)*20); err != nil {
			t.Fatalf("AppendAudio frame %d: %v", i, err)
		}
	}

	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventInputTranscript && !ev.Final && ev.Text == "mock live"
	})
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventInputTranscript && ev.Final && ev.Text == "mock live transcript"
	})
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventOutputText && ev.Delta == "Mock live "
	})
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventOutputAudio && ev.SampleRate == 24000 && len(ev.PCM) > 0
	})
	usage := sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventUsage && ev.Usage != nil
	})
	if usage.Usage.InputTokens == 0 {
		t.Fatalf("unexpected usage: %+v", usage.Usage)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventTurnEnd
	})
	// The controller transitions back to listening after a turn.
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})

	if err := mgr.Stop("live_1"); err != nil {
		t.Fatalf("Stop: %v", err)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventClosed && ev.Reason == "stopped"
	})
	if mgr.Active() {
		t.Fatal("manager should be inactive after Stop")
	}
}

func TestManagerMockTextAndInterrupt(t *testing.T) {
	mgr, sink := newTestManager()
	result, err := mgr.Start(Config{Provider: "mock"})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventState && ev.State == StateListening
	})

	if err := mgr.SendText(result.SessionID, "hello live"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	transcript := sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventInputTranscript && ev.Final && ev.Text == "hello live"
	})
	if transcript.ItemID == "" || transcript.Role != "user" {
		t.Fatalf("unexpected transcript event: %+v", transcript)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventOutputText && ev.Delta == "reply to: hello live"
	})
	sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventTurnEnd
	})

	if err := mgr.Interrupt(result.SessionID); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	end := sink.waitFor(t, time.Second, func(ev Event) bool {
		return ev.Type == EventTurnEnd && ev.Reason == "interrupted"
	})
	if end.SessionID != result.SessionID {
		t.Fatalf("interrupt event session = %q", end.SessionID)
	}
	if err := mgr.Stop(""); err != nil {
		t.Fatalf("Stop active: %v", err)
	}
	sink.waitFor(t, time.Second, func(ev Event) bool { return ev.Type == EventClosed })

	// After stopping, a new session gets a fresh ID and can start again.
	next, err := mgr.Start(Config{Provider: "mock"})
	if err != nil {
		t.Fatalf("restart: %v", err)
	}
	if next.SessionID != "live_2" {
		t.Fatalf("restart session id = %q", next.SessionID)
	}
	if err := mgr.Stop(next.SessionID); err != nil {
		t.Fatalf("stop second: %v", err)
	}
	mgr.Wait()
}

func TestManagerErrorsAndValidation(t *testing.T) {
	mgr, _ := newTestManager()
	defer mgr.Wait()

	if _, err := mgr.Start(Config{Provider: "missing"}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("unknown provider err = %v", err)
	}
	if _, err := mgr.Start(Config{Provider: ""}); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty provider err = %v", err)
	}
	if err := mgr.Stop(""); err != nil {
		t.Fatalf("idle Stop should be a no-op: %v", err)
	}
	if err := mgr.Stop("live_99"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("stop unknown err = %v", err)
	}

	result, err := mgr.Start(Config{Provider: "mock", Video: VideoConfig{Enabled: true, FPS: 9}})
	if err != nil {
		t.Fatalf("Start: %v", err)
	}
	if _, err := mgr.Start(Config{Provider: "mock"}); !errors.Is(err, ErrBusy) {
		t.Fatalf("second Start err = %v", err)
	}
	if err := mgr.AppendAudio("live_1", 1, nil, 16000, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty pcm err = %v", err)
	}
	if err := mgr.AppendAudio("live_1", 1, []byte{1}, 16000, 0); !errors.Is(err, ErrInvalid) {
		t.Fatalf("odd pcm err = %v", err)
	}
	if err := mgr.AppendAudio("live_99", 1, []byte{0, 0}, 16000, 0); !errors.Is(err, ErrNotFound) {
		t.Fatalf("wrong session audio err = %v", err)
	}
	if err := mgr.AppendAudio(result.SessionID, 1, []byte{0, 0}, 0, 0); err != nil {
		t.Fatalf("default rate audio err = %v", err)
	}
	// Duplicate/out-of-order seq is ignored.
	if err := mgr.AppendAudio(result.SessionID, 1, []byte{0, 0}, 0, 0); err != nil {
		t.Fatalf("duplicate seq err = %v", err)
	}
	if err := mgr.SendText(result.SessionID, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("empty text err = %v", err)
	}
	if err := mgr.SendText("live_99", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown session text err = %v", err)
	}
	if err := mgr.Interrupt("live_99"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown session interrupt err = %v", err)
	}
	if err := mgr.Stop("live_99"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown session stop err = %v", err)
	}
	if err := mgr.Stop(result.SessionID); err != nil {
		t.Fatalf("Stop: %v", err)
	}
}
