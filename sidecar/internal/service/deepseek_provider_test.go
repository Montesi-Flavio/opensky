package service

import (
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/planner"
	"github.com/icodehq/icode-dive/sidecar/internal/protocol"
)

func TestServiceStartAgentUsesDeepSeekModelFallback(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	svc := New(cfg, desktop.NewMockBridge())
	t.Cleanup(func() { _ = svc.Shutdown(2 * time.Second) })

	svc.RegisterAgentPlanner("deepseek", &scriptedPlanner{responses: []planner.Response{{Text: "ok"}}})
	start, err := svc.StartAgent(protocol.AgentStartParams{Planner: "deepseek"})
	if err != nil {
		t.Fatalf("StartAgent: %v", err)
	}
	if start.Planner != "deepseek" || start.Model != cfg.DeepSeekModel {
		t.Fatalf("unexpected start result: %+v", start)
	}
	if _, err := svc.StopAgent(start.SessionID); err != nil {
		t.Fatalf("StopAgent: %v", err)
	}
}
