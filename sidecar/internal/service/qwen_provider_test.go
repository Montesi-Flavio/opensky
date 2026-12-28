package service

import (
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
)

func TestServiceStartAgentUsesQwenModelFallback(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	svc := New(cfg, desktop.NewMockBridge())
	t.Cleanup(func() { _ = svc.Shutdown(2 * time.Second) })

	svc.RegisterAgentPlanner("qwen", &scriptedPlanner{responses: []planner.Response{{Text: "ok"}}})
	start, err := svc.StartAgent(protocol.AgentStartParams{Planner: "qwen"})
	if err != nil {
		t.Fatalf("StartAgent: %v", err)
	}
	if start.Planner != "qwen" || start.Model != cfg.QwenModel {
		t.Fatalf("unexpected start result: %+v", start)
	}
	if _, err := svc.StopAgent(start.SessionID); err != nil {
		t.Fatalf("StopAgent: %v", err)
	}
}
