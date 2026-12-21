package service

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

func TestServiceLiveMockFlow(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	svc := New(cfg, desktop.NewMockBridge())
	svc.RegisterLiveAdapter(live.NewMockAdapter())
	defer func() {
		if err := svc.Shutdown(2 * time.Second); err != nil {
			t.Fatalf("Shutdown: %v", err)
		}
	}()

	events := make(chan live.Event, 128)
	svc.SetLiveSink(func(ev live.Event) error {
		events <- ev
		return nil
	})

	providers := svc.ListLiveProviders()
	if len(providers) != 1 || providers[0].ID != "mock" {
		t.Fatalf("unexpected providers: %+v", providers)
	}

	start, err := svc.StartLive(live.Config{Provider: "mock"})
	if err != nil {
		t.Fatalf("StartLive: %v", err)
	}
	if start.SessionID != "live_1" {
		t.Fatalf("start session = %q", start.SessionID)
	}
	if _, err := svc.StartLive(live.Config{Provider: "mock"}); err == nil {
		t.Fatal("second StartLive should fail")
	} else {
		assertServiceErrorCode(t, err, CodeLiveBusy)
	}

	waitEvent := func(match func(live.Event) bool) live.Event {
		t.Helper()
		deadline := time.After(2 * time.Second)
		for {
			select {
			case ev := <-events:
				if match(ev) {
					return ev
				}
			case <-deadline:
				t.Fatal("timed out waiting for live event")
				return live.Event{}
			}
		}
	}
	waitEvent(func(ev live.Event) bool {
		return ev.Type == live.EventState && ev.State == live.StateListening
	})

	if err := svc.SendLiveText(start.SessionID, "service hello"); err != nil {
		t.Fatalf("SendLiveText: %v", err)
	}
	waitEvent(func(ev live.Event) bool {
		return ev.Type == live.EventInputTranscript && ev.Final && ev.Text == "service hello"
	})
	waitEvent(func(ev live.Event) bool {
		return ev.Type == live.EventOutputText && ev.Delta == "reply to: service hello"
	})
	waitEvent(func(ev live.Event) bool { return ev.Type == live.EventTurnEnd })

	stop, err := svc.StopLive(start.SessionID)
	if err != nil || !stop.OK {
		t.Fatalf("StopLive = %+v, %v", stop, err)
	}
	waitEvent(func(ev live.Event) bool { return ev.Type == live.EventClosed })

	runs, err := svc.ListRuns(10)
	if err != nil {
		t.Fatalf("ListRuns: %v", err)
	}
	if len(runs.Runs) != 1 {
		t.Fatalf("runs = %+v, want 1 recorded realtime session", runs.Runs)
	}
	if runs.Runs[0].Text != "service hello" || runs.Runs[0].FinishReason != "stopped" || runs.Runs[0].FinishedAt == nil {
		t.Fatalf("unexpected recorded run: %+v", runs.Runs[0])
	}
	detail, err := svc.GetRun(runs.Runs[0].RunID)
	if err != nil {
		t.Fatalf("GetRun: %v", err)
	}
	if len(detail.Events) == 0 {
		t.Fatal("recorded realtime session has no events")
	}

	if _, err := svc.StopLive("missing"); err == nil {
		t.Fatal("StopLive unknown should fail")
	} else {
		assertServiceErrorCode(t, err, CodeLiveNotFound)
	}
	if err := svc.SendLiveText("missing", "x"); err == nil {
		t.Fatal("SendLiveText unknown should fail")
	} else {
		assertServiceErrorCode(t, err, CodeLiveNotFound)
	}
	if err := svc.AppendLiveAudio("missing", 1, []byte{0, 0}, 16000, 0); err == nil {
		t.Fatal("AppendLiveAudio unknown should fail")
	} else {
		assertServiceErrorCode(t, err, CodeLiveNotFound)
	}
	if _, err := svc.StartLive(live.Config{Provider: "missing"}); err == nil {
		t.Fatal("StartLive unknown provider should fail")
	} else {
		assertServiceErrorCode(t, err, CodeInvalidParams)
	}
}

// configCaptureAdapter records the config each session is opened with.
type configCaptureAdapter struct {
	*live.MockAdapter
	configs chan live.Config
}

func (a configCaptureAdapter) Open(ctx context.Context, cfg live.Config, sink live.Sink) (live.Session, error) {
	a.configs <- cfg
	return a.MockAdapter.Open(ctx, cfg, sink)
}

func TestStartLiveDeclaresFindFilesOnlyWhenAllowed(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	svc := New(cfg, desktop.NewMockBridge())
	adapter := configCaptureAdapter{MockAdapter: live.NewMockAdapter(), configs: make(chan live.Config, 2)}
	svc.RegisterLiveAdapter(adapter)
	svc.SetLiveSink(func(live.Event) error { return nil })
	defer func() { _ = svc.Shutdown(2 * time.Second) }()

	declared := func(c live.Config, name string) bool {
		for _, def := range c.Tools {
			if def.Name == name {
				return true
			}
		}
		return false
	}
	for _, allowed := range []bool{false, true} {
		start, err := svc.StartLive(live.Config{Provider: "mock", FileSearch: allowed})
		if err != nil {
			t.Fatalf("StartLive(fileSearch=%v): %v", allowed, err)
		}
		var opened live.Config
		select {
		case opened = <-adapter.configs:
		case <-time.After(2 * time.Second):
			t.Fatal("session was not opened")
		}
		if got := declared(opened, "find_files"); got != allowed {
			t.Fatalf("fileSearch=%v: find_files declared=%v", allowed, got)
		}
		if !declared(opened, "open_app") {
			t.Fatal("open_app missing")
		}
		if got := strings.Contains(opened.Instructions, "find_files"); got != allowed {
			t.Fatalf("fileSearch=%v: instructions mention find_files=%v", allowed, got)
		}
		if _, err := svc.StopLive(start.SessionID); err != nil {
			t.Fatalf("StopLive: %v", err)
		}
	}
}
