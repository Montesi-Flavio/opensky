package service

import (
	"runtime"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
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

func TestDefaultLiveInstructionsReportWhatTheScreenShows(t *testing.T) {
	for _, want := range []string{"report what the screen shows afterwards", "never what you already know", "even if you are sure of the answer: call open_url"} {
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

func TestGroundingForSessionLocal(t *testing.T) {
	cfg := config.Default()
	cfg.DataDir = t.TempDir()
	cfg.Bridge = config.BridgeWindows
	cfg.GroundingMode = config.GroundingRequire
	svc := New(cfg, desktop.NewMockBridge())
	g, opts := svc.groundingForSession(live.Config{Provider: "gemini", APIKey: "test-key"})
	if runtime.GOOS != "windows" {
		if g != nil || opts.Grounding {
			t.Fatalf("local grounding is Windows-only: g=%v opts=%+v", g, opts)
		}
		return
	}
	if g == nil || !opts.Grounding {
		t.Fatalf("expected local grounding on the Windows bridge: g=%v opts=%+v", g, opts)
	}
	if opts.GroundingRequireQuery {
		t.Fatal("local grounding alone must not force a query-only schema: it cannot find unlabeled icons")
	}
	if names := grounding.Names(g); names != "windows-ocr → ui-automation" {
		t.Fatalf("grounders = %q", names)
	}
	// With a vision model too, the local grounders go first.
	g, opts = svc.groundingForSession(live.Config{Provider: "qwen", Region: "cn-beijing", WorkspaceID: "ws-test", APIKey: "test-key"})
	if names := grounding.Names(g); !strings.HasPrefix(names, "windows-ocr → ui-automation → ") || !opts.GroundingRequireQuery {
		t.Fatalf("grounders = %q opts=%+v", names, opts)
	}

	cfg.LocalGrounding = false
	cfg.GroundingMode = config.GroundingPrefer
	if g, _ := New(cfg, desktop.NewMockBridge()).groundingForSession(live.Config{Provider: "gemini"}); g != nil {
		t.Fatalf("--local-grounding=false must disable it: %v", grounding.Names(g))
	}
	cfg.LocalGrounding = true
	cfg.Bridge = config.BridgeMock
	if g, _ := New(cfg, desktop.NewMockBridge()).groundingForSession(live.Config{Provider: "gemini"}); g != nil {
		t.Fatal("the mock bridge must not use local grounding")
	}
}
