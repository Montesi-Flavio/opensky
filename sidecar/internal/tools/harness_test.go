package tools

import (
	"context"
	"encoding/json"
	"image"
	"path/filepath"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/agenthost"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/harnessdispatch"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

func TestBuildVisualContextAndComposeFinalPrompt(t *testing.T) {
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	frame, err := frames.Save(store.FrameMeta{WindowID: "win_1"}, image.NewRGBA(image.Rect(0, 0, 32, 20)))
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState()
	window := desktop.WindowInfo{ID: "win_1", Title: "Studio — CarGame", ProcessName: "Studio"}
	state.RecordObservation(&window, &frame, nil, nil)
	state.SetElements(frame.ID, []desktop.Element{
		{ID: "el_1", Role: "button", Name: "MoveButton"},
		{ID: "el_2", Role: "button", Name: "MoveButton"},
		{ID: "el_3", Role: "button", Name: "   "},
		{ID: "el_4", Role: "password", Name: "Password", Sensitive: true},
	})

	context := buildVisualContext(ToolEnv{State: state, Frames: frames})
	if context == nil {
		t.Fatal("expected visual context")
	}
	if context.WindowTitle != "Studio — CarGame" || context.FrameID != frame.ID || context.FramePath != frame.Path {
		t.Fatalf("unexpected context: %+v", context)
	}
	if len(context.Elements) != 1 || context.Elements[0].Name != "MoveButton" || context.Elements[0].Role != "button" {
		t.Fatalf("unexpected elements: %+v", context.Elements)
	}
	prompt := composeFinalPrompt("Fix the Output error.", context)
	for _, want := range []string{
		"Fix the Output error.\n\nVisual context captured by iCode Dive:",
		"- Active window: Studio — CarGame",
		"- UI elements: MoveButton [button]",
		"- Screenshot: " + frame.Path,
	} {
		if !strings.Contains(prompt, want) {
			t.Fatalf("prompt missing %q:\n%s", want, prompt)
		}
	}
}

func TestBuildVisualContextPersistsUnsavedSnapshotFrame(t *testing.T) {
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState()
	window := desktop.WindowInfo{ID: "win_2", Title: "Notes"}
	state.RecordObservationWithImage(&window, &desktop.Frame{WindowID: "win_2"}, nil, nil, image.NewRGBA(image.Rect(0, 0, 16, 16)))
	context := buildVisualContext(ToolEnv{State: state, Frames: frames})
	if context == nil || context.FramePath == "" || context.FrameID == "" {
		t.Fatalf("expected persisted frame path, got %+v", context)
	}
	if _, err := frames.Resolve(context.FrameID); err != nil {
		t.Fatalf("persisted frame is not resolvable: %v", err)
	}
}

type harnessToolHost struct {
	creates []agenthost.CreateOrAttachParams
}

func (h *harnessToolHost) ListHarnesses(context.Context) ([]agenthost.HarnessSummary, error) {
	return []agenthost.HarnessSummary{{
		ID: "claude", Label: "Claude Code", Command: "claude", Resumable: true, Tier: "structured",
		Capabilities: agenthost.HarnessCapabilities{
			PromptInput:     "stdin",
			Streaming:       true,
			ToolEvents:      true,
			Resume:          "explicit",
			PermissionModes: []string{"read_only", "workspace_write"},
			Cancel:          "process-tree",
		},
	}}, nil
}

func (h *harnessToolHost) DetectHarnesses(context.Context, string) ([]agenthost.HarnessDetection, error) {
	return []agenthost.HarnessDetection{{Harness: "claude", Status: "available", Version: "1.0.0"}}, nil
}

func (h *harnessToolHost) CreateOrAttach(_ context.Context, params agenthost.CreateOrAttachParams) (agenthost.CreateOrAttachPayload, error) {
	h.creates = append(h.creates, params)
	return agenthost.CreateOrAttachPayload{}, nil
}

func (h *harnessToolHost) Kill(context.Context, string, string) (agenthost.KillPayload, error) {
	return agenthost.KillPayload{}, nil
}

func (h *harnessToolHost) SessionSnapshot(context.Context, string) (agenthost.SessionSnapshotPayload, error) {
	return agenthost.SessionSnapshotPayload{}, nil
}

func TestDispatchHarnessToolAttachesVisualContextAndOriginalText(t *testing.T) {
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: filepath.Join(t.TempDir(), "frames")})
	if err != nil {
		t.Fatal(err)
	}
	frame, err := frames.Save(store.FrameMeta{WindowID: "win_1"}, image.NewRGBA(image.Rect(0, 0, 24, 24)))
	if err != nil {
		t.Fatal(err)
	}
	state := NewRunState()
	window := desktop.WindowInfo{ID: "win_1", Title: "Studio — CarGame", ProcessName: "Studio"}
	state.RecordObservation(&window, &frame, nil, nil)
	state.SetElements(frame.ID, []desktop.Element{{ID: "el_1", Role: "button", Name: "MoveButton"}})

	host := &harnessToolHost{}
	var events []harnessdispatch.ChoiceEvent
	coordinator := harnessdispatch.New(harnessdispatch.Options{
		Host: host, DataDir: filepath.Join(t.TempDir(), "data"), PolicyMode: "auto",
		EmitChoice: func(event harnessdispatch.ChoiceEvent) { events = append(events, event) },
	})
	tool := DispatchHarnessTool{Coordinator: coordinator}
	result := tool.Execute(context.Background(), model.ToolCall{
		ID: "call_1", Name: "dispatch_harness_task", Input: json.RawMessage(`{"prompt":"Fix the Output error."}`),
	}, ToolEnv{
		State: state, Frames: frames, UserTurns: 2, UserText: "fix that error and move that button",
	})
	if !result.OK || result.Status != StatusExecuted {
		t.Fatalf("dispatch tool result = %+v", result)
	}
	if len(host.creates) != 0 {
		t.Fatal("dispatch tool must wait for handoff confirmation")
	}
	if len(events) != 1 {
		t.Fatalf("choice events = %+v", events)
	}
	event := events[0]
	if event.OriginalText != "fix that error and move that button" {
		t.Fatalf("original text = %q", event.OriginalText)
	}
	if event.VisualContext == nil || event.VisualContext.WindowTitle != "Studio — CarGame" ||
		len(event.VisualContext.Elements) != 1 || event.VisualContext.Elements[0].Name != "MoveButton" {
		t.Fatalf("visual context = %+v", event.VisualContext)
	}
	for _, want := range []string{"Fix the Output error.", "MoveButton [button]", frame.Path} {
		if !strings.Contains(event.FinalPrompt, want) {
			t.Fatalf("final prompt missing %q:\n%s", want, event.FinalPrompt)
		}
	}
}
