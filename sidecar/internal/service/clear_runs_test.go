package service

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

// Clearing history while a task is running must leave that run's directory
// (journal, frames and run.json) in place, and clear it once the run is over.
func TestClearRunsKeepsRunInProgress(t *testing.T) {
	dataDir := t.TempDir()
	svc := New(previewTestConfig(dataDir), blockingPreviewModel{}, desktop.NewMockBridge(), nil)
	defer svc.Shutdown(2 * time.Second)

	if _, err := svc.SubmitTask("long task", nil); err != nil {
		t.Fatalf("SubmitTask(): %v", err)
	}
	runs, err := os.ReadDir(filepath.Join(dataDir, "runs"))
	if err != nil || len(runs) != 1 {
		t.Fatalf("expected one run directory, got %v (err %v)", runs, err)
	}
	runDir := filepath.Join(dataDir, "runs", runs[0].Name())

	if _, err := svc.ClearRuns(); err != nil {
		t.Fatalf("ClearRuns(): %v", err)
	}
	if _, err := os.Stat(runDir); err != nil {
		t.Fatalf("ClearRuns removed the run that is still in progress: %v", err)
	}

	if _, err := svc.Stop(""); err != nil {
		t.Fatalf("Stop(): %v", err)
	}
	finished := make(chan struct{})
	go func() {
		svc.wg.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(5 * time.Second):
		t.Fatal("run did not finish after Stop")
	}
	if _, err := svc.ClearRuns(); err != nil {
		t.Fatalf("ClearRuns() after the run ended: %v", err)
	}
	if _, err := os.Stat(runDir); !os.IsNotExist(err) {
		t.Fatalf("a finished run should be cleared, stat err = %v", err)
	}
}
