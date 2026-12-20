package service

import (
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

func TestGroundingForSessionAutoEnablesQwen(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	svc := New(cfg, desktop.NewMockBridge())

	g, opts := svc.groundingForSession(live.Config{
		Provider: "qwen", Region: "cn-beijing", WorkspaceID: "ws-test", APIKey: "test-key",
	})
	if g == nil || !opts.Grounding || opts.GroundingRequireQuery {
		t.Fatalf("expected auto prefer grounding: g=%v opts=%+v", g, opts)
	}
	if g, _ := svc.groundingForSession(live.Config{Provider: "gemini", APIKey: "test-key"}); g != nil {
		t.Fatal("gemini should not auto-enable a Qwen grounder")
	}
	if g, _ := svc.groundingForSession(live.Config{Provider: "qwen", WorkspaceID: "ws-test"}); g != nil {
		t.Fatal("missing API key should not enable a grounder")
	}
}

func TestGroundingForSessionModes(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.GroundingMode = config.GroundingRequire
	svc := New(cfg, desktop.NewMockBridge())
	g, opts := svc.groundingForSession(live.Config{
		Provider: "qwen", Region: "cn-beijing", WorkspaceID: "ws-test", APIKey: "test-key",
	})
	if g == nil || !opts.Grounding || !opts.GroundingRequireQuery {
		t.Fatalf("expected require grounding options: g=%v opts=%+v", g, opts)
	}

	cfg.GroundingMode = config.GroundingOff
	offSvc := New(cfg, desktop.NewMockBridge())
	if g, opts := offSvc.groundingForSession(live.Config{
		Provider: "qwen", Region: "cn-beijing", WorkspaceID: "ws-test", APIKey: "test-key",
	}); g != nil || opts.Grounding {
		t.Fatalf("off mode must disable grounding: g=%v opts=%+v", g, opts)
	}
}

func TestDefaultLiveInstructionsSeparateQuestionsFromActions(t *testing.T) {
	for _, want := range []string{
		"answer directly from the latest frame",
		"do not call any action tool",
		"ask_clarification",
	} {
		if !strings.Contains(defaultLiveInstructions, want) {
			t.Errorf("default instructions missing %q", want)
		}
	}
}

func TestDefaultLiveInstructionsYieldOnUserTakeover(t *testing.T) {
	for _, want := range []string{"cancelled because the user took over input", "stop acting immediately", "instead of retrying"} {
		if !strings.Contains(defaultLiveInstructions, want) {
			t.Errorf("default instructions missing %q", want)
		}
	}
}

func TestDefaultLiveInstructionsRecoverFromSearchAndMalformedCalls(t *testing.T) {
	for _, want := range []string{
		"weather without naming a place",
		"clicking the search or submit button produces no visible change",
		"try pressing Enter",
		"Only open URLs the user requested",
		"retry once with complete arguments",
	} {
		if !strings.Contains(defaultLiveInstructions, want) {
			t.Errorf("default instructions missing %q", want)
		}
	}
}
