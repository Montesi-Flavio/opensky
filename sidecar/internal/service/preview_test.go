package service

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

type previewScriptModel struct {
	calls int
}

func (m *previewScriptModel) Stream(ctx context.Context, _ model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	if err := ctx.Err(); err != nil {
		return model.ModelResponse{}, err
	}
	m.calls++
	switch m.calls {
	case 1:
		return model.ModelResponse{ToolCalls: []model.ToolCall{{ID: "call_1", Name: "observe", Input: json.RawMessage(`{}`)}}, FinishReason: "tool_call"}, nil
	case 2:
		return model.ModelResponse{ToolCalls: []model.ToolCall{{ID: "call_2", Name: "click", Input: json.RawMessage(`{"x":500,"y":400}`)}}, FinishReason: "tool_call"}, nil
	default:
		return model.ModelResponse{ToolCalls: []model.ToolCall{{ID: "call_3", Name: "done", Input: json.RawMessage(`{"summary":"clicked"}`)}}, FinishReason: "tool_call"}, nil
	}
}

type blockingPreviewModel struct{}

func (blockingPreviewModel) Stream(ctx context.Context, _ model.ModelRequest, _ func(model.ModelEvent) error) (model.ModelResponse, error) {
	<-ctx.Done()
	return model.ModelResponse{}, ctx.Err()
}

func previewTestConfig(dataDir string) config.Config {
	return config.Config{
		DataDir:       dataDir,
		MaxSteps:      8,
		Policy:        config.PolicyReview,
		Mode:          "mock",
		Model:         "scripted",
		MaxDuration:   10 * time.Second,
		ContextTokens: agent.DefaultContextTokens,
	}
}

func TestStartPreviewPlansWithoutActionsOrRunHistory(t *testing.T) {
	dataDir := t.TempDir()
	bridge := desktop.NewMockBridge()
	svc := New(previewTestConfig(dataDir), &previewScriptModel{}, bridge, nil)
	defer svc.Shutdown(2 * time.Second)

	var mu sync.Mutex
	var events []agent.Event
	ended := make(chan PreviewEnd, 1)
	result, err := svc.StartPreview("open something", func(previewID string, ev agent.Event) error {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
		return nil
	}, func(end PreviewEnd) {
		ended <- end
	})
	if err != nil {
		t.Fatalf("StartPreview(): %v", err)
	}
	if result.PreviewID != "preview_1" || !result.Accepted {
		t.Fatalf("unexpected start result: %+v", result)
	}
	select {
	case end := <-ended:
		if !end.DryRun || end.PlannedCount != 1 || end.Summary != "Planned 1 step. Nothing was clicked or typed." || end.Error != "" || end.Cancelled {
			t.Fatalf("unexpected preview end: %+v", end)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("preview did not finish")
	}

	if actions := bridge.Actions(); len(actions) != 0 {
		t.Fatalf("preview executed %d actions: %+v", len(actions), actions)
	}
	mu.Lock()
	defer mu.Unlock()
	planned := 0
	for _, ev := range events {
		if ev.Type == agent.EventToolCall && ev.Planned {
			planned++
		}
		if ev.Type == agent.EventApprovalRequest {
			t.Fatalf("preview requested approval: %+v", ev)
		}
	}
	if planned != 1 {
		t.Fatalf("planned tool calls = %d, want 1 (%+v)", planned, events)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "runs")); !os.IsNotExist(err) {
		t.Fatalf("preview wrote run history: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dataDir, "previews")); !os.IsNotExist(err) {
		t.Fatalf("preview frames were not cleaned up: %v", err)
	}
	if len(events) == 0 || events[len(events)-1].Type != agent.EventRunEnd || events[len(events)-1].PlannedCount != 1 {
		t.Fatalf("missing dry-run run_end event: %+v", events)
	}
}

func TestPreviewBusyAndCancel(t *testing.T) {
	dataDir := t.TempDir()
	svc := New(previewTestConfig(dataDir), blockingPreviewModel{}, desktop.NewMockBridge(), nil)
	defer svc.Shutdown(2 * time.Second)

	ended := make(chan PreviewEnd, 1)
	result, err := svc.StartPreview("hold", nil, func(end PreviewEnd) { ended <- end })
	if err != nil {
		t.Fatalf("StartPreview(): %v", err)
	}
	if _, err := svc.SubmitTask("other", nil); err == nil {
		t.Fatal("SubmitTask should be busy while preview is active")
	} else {
		assertServiceErrorCode(t, err, CodeTaskBusy)
	}
	if _, err := svc.StartPreview("again", nil, nil); err == nil {
		t.Fatal("StartPreview should reject a second preview")
	} else {
		assertServiceErrorCode(t, err, CodeTaskBusy)
	}
	if _, err := svc.CancelPreview("preview_missing"); err == nil {
		t.Fatal("CancelPreview should reject unknown id")
	} else {
		var svcErr *Error
		if !errors.As(err, &svcErr) || svcErr.Code != CodePreviewNotFound {
			t.Fatalf("unexpected cancel error: %v", err)
		}
	}
	if _, err := svc.CancelPreview(result.PreviewID); err != nil {
		t.Fatalf("CancelPreview(): %v", err)
	}
	select {
	case end := <-ended:
		if !end.Cancelled || end.FinishReason != string(agent.FinishStopped) {
			t.Fatalf("unexpected cancelled end: %+v", end)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("cancelled preview did not end")
	}
}
