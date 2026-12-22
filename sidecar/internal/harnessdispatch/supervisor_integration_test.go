//go:build !windows

package harnessdispatch

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agenthost"
)

// TestDispatchAgainstRealAgentHost exercises the complete Go supervisor ->
// Agent Host -> fake Claude CLI path. It is skipped when the Agent Host bundle
// or Node runtime is not available (for example in a sidecar-only CI job).
func TestDispatchAgainstRealAgentHost(t *testing.T) {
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
	binDir := filepath.Join(root, "bin")
	dataDir := filepath.Join(root, "data")
	for _, dir := range []string{project, binDir, dataDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	fakeClaude := `#!/bin/sh
if [ "$1" = "--version" ]; then
  echo "9.9.9"
  exit 0
fi
cat >/dev/null
echo "{\"type\":\"system\",\"subtype\":\"init\",\"session_id\":\"native_integration_1\"}"
echo "{\"type\":\"result\",\"result\":\"integration done args=$*\"}"
`
	if err := os.WriteFile(filepath.Join(binDir, "claude"), []byte(fakeClaude), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))

	supervisor, err := agenthost.NewSupervisor(agenthost.Options{
		Dir:          filepath.Join(dataDir, "agent-host"),
		EntryPath:    entry,
		NodeRuntime:  node,
		BaseEnv:      os.Environ(),
		StartTimeout: 10 * time.Second,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		_ = supervisor.Shutdown(ctx)
		_ = supervisor.Close()
	})
	coordinator := New(Options{Host: supervisor, DataDir: dataDir, PolicyMode: "auto"})
	supervisor.SetEventHandler(coordinator.HandleHostEvent)

	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	first, err := coordinator.Dispatch(ctx, DispatchInput{Prompt: "fix the integration bug"})
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != "needs_choice" {
		t.Fatalf("first dispatch = %+v", first)
	}
	started, err := coordinator.ResolveChoice(ctx, ResolveInput{
		PendingID: first.PendingID,
		Action:    "select_folder",
		Path:      project,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !started.Started || started.SessionID == "" {
		t.Fatalf("started = %+v", started)
	}

	deadline := time.Now().Add(10 * time.Second)
	var status StatusResult
	for time.Now().Before(deadline) {
		status, err = coordinator.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == "completed" || status.State == "failed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status.State != "completed" {
		t.Fatalf("integration task did not complete: %+v", status)
	}

	// A follow-up after completion must resume the durable session.
	follow, err := coordinator.Dispatch(ctx, DispatchInput{Prompt: "one more thing"})
	if err != nil {
		t.Fatal(err)
	}
	if !follow.Started || follow.SessionID != started.SessionID {
		t.Fatalf("follow-up = %+v (started %+v)", follow, started)
	}
	deadline = time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		status, err = coordinator.Status(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if status.State == "completed" || status.State == "failed" {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	if status.State != "completed" {
		t.Fatalf("follow-up did not complete: %+v", status)
	}
}
