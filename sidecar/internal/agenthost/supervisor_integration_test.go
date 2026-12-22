package agenthost

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

// TestSupervisorStartsRealAgentHost is a local integration check. CI skips it
// unless the Agent Host bundle is built; it does not run any harness CLI.
func TestSupervisorStartsRealAgentHost(t *testing.T) {
	entry := os.Getenv("ICODE_DIVE_AGENT_HOST_ENTRY")
	if entry == "" {
		candidate := filepath.Join("..", "..", "..", "agent-host", "dist", "index.js")
		if absolute, err := filepath.Abs(candidate); err == nil {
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
	dir := filepath.Join(t.TempDir(), "agent-host")
	supervisor, err := NewSupervisor(Options{
		Dir:         dir,
		EntryPath:   entry,
		NodeRuntime: node,
	})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	harnesses, err := supervisor.ListHarnesses(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(harnesses) < 3 {
		t.Fatalf("harnesses=%+v", harnesses)
	}
	foundClaude := false
	for _, harness := range harnesses {
		if harness.ID == "claude" && harness.Tier == "structured" {
			foundClaude = true
		}
	}
	if !foundClaude {
		t.Fatalf("claude adapter missing: %+v", harnesses)
	}
	if err := supervisor.Shutdown(ctx); err != nil {
		t.Fatal(err)
	}
	_ = supervisor.Close()
}
