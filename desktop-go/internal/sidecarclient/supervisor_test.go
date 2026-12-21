package sidecarclient

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestSupervisorLifecycleRestartAndEvents(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_SIDECAR", "1")
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable: %v", err)
	}
	dir := t.TempDir()
	logPath := filepath.Join(dir, "logs", "sidecar.log")
	statuses := make(chan Status, 16)
	configs := make(chan *ConfigView, 8)
	events := make(chan json.RawMessage, 8)
	var launches atomic.Int32

	sup := NewSupervisor(SupervisorOptions{
		Binary:  exe,
		LogPath: logPath,
		Launch: func() (LaunchConfig, error) {
			launches.Add(1)
			return LaunchConfig{Args: []string{"--policy", "review", "--data-dir", dir, "--bridge", "mock"}}, nil
		},
		OnStatus:        func(status Status) { statuses <- status },
		OnConfigChanged: func(cfg *ConfigView) { configs <- cfg },
		OnLiveEvent:     func(raw json.RawMessage) { events <- append(json.RawMessage(nil), raw...) },
	})
	t.Cleanup(func() { _ = sup.Shutdown() })

	if err := sup.Start(); err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case status := <-statuses:
		if !status.Alive || status.PID <= 0 {
			t.Fatalf("unexpected alive status: %+v", status)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for alive status")
	}
	if err := sup.WaitForPing(context.Background(), 4*time.Second); err != nil {
		t.Fatalf("WaitForPing: %v", err)
	}
	if err := sup.RefreshConfig(context.Background()); err != nil {
		t.Fatalf("RefreshConfig: %v", err)
	}
	cfg := sup.Configuration()
	if cfg == nil || cfg.Policy != "mock" {
		t.Fatalf("unexpected configuration: %+v", cfg)
	}
	select {
	case cfgChanged := <-configs:
		if cfgChanged == nil || cfgChanged.Policy != "mock" {
			t.Fatalf("unexpected config callback: %+v", cfgChanged)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for config callback")
	}
	raw, err := sup.QueryActiveWindow(context.Background())
	if err != nil {
		t.Fatalf("QueryActiveWindow: %v", err)
	}
	if !strings.Contains(string(raw), "mock-win") {
		t.Fatalf("activeWindow = %s", raw)
	}
	select {
	case event := <-events:
		if !strings.Contains(string(event), `"state":"ready"`) {
			t.Fatalf("unexpected live event: %s", event)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for live event")
	}
	if _, err := os.Stat(logPath); err != nil {
		t.Fatalf("sidecar log was not created: %v", err)
	}

	var restarting Status
	if err := sup.Restart(context.Background(), func(status Status) { restarting = status }); err != nil {
		t.Fatalf("Restart: %v", err)
	}
	if !strings.Contains(restarting.Message, "restarting") {
		t.Fatalf("restart callback status = %+v", restarting)
	}
	if launches.Load() != 2 {
		t.Fatalf("launch count = %d, want 2", launches.Load())
	}
	if cfg := sup.Configuration(); cfg == nil || cfg.Policy != "mock" {
		t.Fatalf("configuration after restart = %+v", cfg)
	}
	if status := sup.Status(); !status.Alive || status.PID <= 0 {
		t.Fatalf("status after restart = %+v", status)
	}

	if err := sup.Shutdown(); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if status := sup.Status(); status.Alive {
		t.Fatalf("status after shutdown = %+v", status)
	}
}
