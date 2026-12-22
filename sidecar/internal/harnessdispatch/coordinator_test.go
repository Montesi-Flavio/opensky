package harnessdispatch

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/agenthost"
)

type fakeHost struct {
	mu              sync.Mutex
	harnesses       []agenthost.HarnessSummary
	detections      []agenthost.HarnessDetection
	createCalls     []agenthost.CreateOrAttachParams
	sessionStatus   string
	nativeSessionID string
	killCalls       []string
}

func newFakeHost() *fakeHost {
	return &fakeHost{
		harnesses: []agenthost.HarnessSummary{
			{
				ID:        "claude",
				Label:     "Claude Code",
				Command:   "claude",
				Resumable: true,
				Tier:      "structured",
				Capabilities: agenthost.HarnessCapabilities{
					PromptInput:     "stdin",
					Streaming:       true,
					ToolEvents:      true,
					Resume:          "explicit",
					PermissionModes: []string{"read_only", "workspace_write", "unattended"},
					Cancel:          "process-tree",
				},
			},
		},
		detections: []agenthost.HarnessDetection{
			{Harness: "claude", Status: "available", Version: "1.0.0"},
		},
		sessionStatus:   "live",
		nativeSessionID: "native-1",
	}
}

func (f *fakeHost) ListHarnesses(context.Context) ([]agenthost.HarnessSummary, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agenthost.HarnessSummary(nil), f.harnesses...), nil
}

func (f *fakeHost) DetectHarnesses(context.Context, string) ([]agenthost.HarnessDetection, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]agenthost.HarnessDetection(nil), f.detections...), nil
}

func (f *fakeHost) CreateOrAttach(_ context.Context, params agenthost.CreateOrAttachParams) (agenthost.CreateOrAttachPayload, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.createCalls = append(f.createCalls, params)
	native := f.nativeSessionID
	return agenthost.CreateOrAttachPayload{
		SessionInfo: agenthost.SessionInfo{
			SessionID:       params.SessionID,
			IncarnationID:   "inc-12345678",
			Harness:         params.Harness,
			PermissionMode:  params.PermissionMode,
			Cwd:             params.Cwd,
			Pid:             42,
			Status:          f.sessionStatus,
			NativeSessionID: &native,
		},
		Created: true,
	}, nil
}

func (f *fakeHost) Kill(_ context.Context, sessionID, incarnationID string) (agenthost.KillPayload, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.killCalls = append(f.killCalls, sessionID+":"+incarnationID)
	return agenthost.KillPayload{Signaled: true}, nil
}

func (f *fakeHost) SessionSnapshot(_ context.Context, sessionID string) (agenthost.SessionSnapshotPayload, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return agenthost.SessionSnapshotPayload{
		SessionInfo: agenthost.SessionInfo{
			SessionID: sessionID,
			Status:    f.sessionStatus,
		},
	}, nil
}

func TestDispatchFirstUseChoosesFolderThenStartsAndPersists(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "skydive")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	dataDir := filepath.Join(root, "data")
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		t.Fatal(err)
	}
	host := newFakeHost()
	var choices []ChoiceEvent
	var statuses []StatusEvent
	coordinator := New(Options{
		Host:       host,
		DataDir:    dataDir,
		PolicyMode: "review",
		EmitChoice: func(event ChoiceEvent) { choices = append(choices, event) },
		EmitStatus: func(event StatusEvent) { statuses = append(statuses, event) },
	})

	result, err := coordinator.Dispatch(context.Background(), DispatchInput{Prompt: "fix the login bug"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "needs_choice" || !result.RequiresFolder || result.PendingID == "" {
		t.Fatalf("unexpected dispatch result: %+v", result)
	}
	if len(choices) == 0 || choices[len(choices)-1].Status != "needs_folder" {
		t.Fatalf("expected needs_folder choice event, got %+v", choices)
	}
	if len(host.createCalls) != 0 {
		t.Fatal("must not start the harness before confirmation")
	}

	// The trusted desktop folder picker resolves the pending choice.
	result, err = coordinator.ResolveChoice(context.Background(), ResolveInput{
		PendingID: result.PendingID,
		Action:    "select_folder",
		Path:      project,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !result.Started || result.Status != "started" || result.WorkspaceName != "skydive" {
		t.Fatalf("unexpected start result: %+v", result)
	}
	if len(host.createCalls) != 1 {
		t.Fatalf("create calls = %d, want 1", len(host.createCalls))
	}
	started := host.createCalls[0]
	canonicalProject, err := filepath.EvalSymlinks(project)
	if err != nil {
		t.Fatal(err)
	}
	if started.Cwd != canonicalProject || started.Prompt != "fix the login bug" || started.PermissionMode != "workspace_write" {
		t.Fatalf("unexpected host params: %+v (project=%s)", started, canonicalProject)
	}
	if !strings.HasPrefix(started.SessionID, "ses_") {
		t.Fatalf("session id = %q", started.SessionID)
	}
	if len(statuses) == 0 || statuses[len(statuses)-1].State != "running" {
		t.Fatalf("expected running status event, got %+v", statuses)
	}
	if len(choices) == 0 || choices[len(choices)-1].Status != "resolved" {
		t.Fatalf("expected resolved choice event, got %+v", choices)
	}
	raw, err := os.ReadFile(filepath.Join(dataDir, stateFileName))
	if err != nil {
		t.Fatal(err)
	}
	var persisted persistedState
	if err := json.Unmarshal(raw, &persisted); err != nil {
		t.Fatal(err)
	}
	if persisted.Active == nil || persisted.Active.WorkspaceID != result.WorkspaceID {
		t.Fatalf("active binding not persisted: %+v", persisted)
	}
}

func TestDispatchFollowUpResumesDurableSessionAfterExit(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "skydive")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	host := newFakeHost()
	coordinator := New(Options{Host: host, DataDir: filepath.Join(root, "data"), PolicyMode: "auto"})
	first, err := coordinator.Dispatch(context.Background(), DispatchInput{Prompt: "fix it", Workspace: "skydive"})
	if err != nil {
		t.Fatal(err)
	}
	// Unknown project when nothing is registered must ask instead of guessing.
	if first.Status != "needs_choice" {
		t.Fatalf("expected choice for unregistered workspace, got %+v", first)
	}
	if _, err := coordinator.ResolveChoice(context.Background(), ResolveInput{
		PendingID: first.PendingID,
		Action:    "select_folder",
		Path:      project,
	}); err != nil {
		t.Fatal(err)
	}
	firstStart := host.createCalls[len(host.createCalls)-1]
	if firstStart.ResumeSessionID != "" {
		t.Fatalf("unexpected initial resume id: %q", firstStart.ResumeSessionID)
	}
	coordinator.HandleHostEvent(agenthost.Event{
		Type:          "exit",
		SessionID:     firstStart.SessionID,
		IncarnationID: "inc-12345678",
		Status:        "completed",
	})
	second, err := coordinator.Dispatch(context.Background(), DispatchInput{Prompt: "add tests"})
	if err != nil {
		t.Fatal(err)
	}
	if !second.Started || second.SessionID != firstStart.SessionID {
		t.Fatalf("unexpected follow-up result: %+v", second)
	}
	last := host.createCalls[len(host.createCalls)-1]
	if last.SessionID != firstStart.SessionID {
		t.Fatalf("session id changed: %s -> %s", firstStart.SessionID, last.SessionID)
	}
	if last.ResumeSessionID != "native-1" {
		t.Fatalf("resume id = %q, want native-1", last.ResumeSessionID)
	}
}

func TestDispatchPendingWorkspaceConfirmStartsAndCancelClears(t *testing.T) {
	root := t.TempDir()
	projectA := filepath.Join(root, "alpha")
	projectB := filepath.Join(root, "beta")
	for _, dir := range []string{projectA, projectB, filepath.Join(root, "data")} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	state := persistedState{
		Workspaces: []Workspace{
			{ID: "ws_a", Name: "alpha", Path: projectA, LastUsedAt: 1},
			{ID: "ws_b", Name: "beta", Path: projectB, LastUsedAt: 2},
		},
		Sessions: map[string]SessionRecord{},
	}
	raw, _ := json.Marshal(state)
	dataDir := filepath.Join(root, "data")
	if err := os.WriteFile(filepath.Join(dataDir, stateFileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	host := newFakeHost()
	coordinator := New(Options{Host: host, DataDir: dataDir, PolicyMode: "auto"})
	result, err := coordinator.Dispatch(context.Background(), DispatchInput{Prompt: "fix it"})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "needs_choice" || result.RequiresFolder {
		t.Fatalf("unexpected pending result: %+v", result)
	}
	if result.DefaultWorkspaceID != "ws_b" {
		t.Fatalf("default workspace = %q, want most recent ws_b", result.DefaultWorkspaceID)
	}
	// A new intent replaces the pending proposal.
	replaced, err := coordinator.Dispatch(context.Background(), DispatchInput{Prompt: "different task"})
	if err != nil {
		t.Fatal(err)
	}
	if replaced.PendingID == result.PendingID {
		t.Fatal("expected a fresh pending id")
	}
	if _, err := coordinator.ResolveChoice(context.Background(), ResolveInput{
		PendingID: result.PendingID,
		Action:    "confirm",
	}); err == nil {
		t.Fatal("stale pending id must be rejected")
	}
	if _, err := coordinator.ResolveChoice(context.Background(), ResolveInput{
		PendingID:   replaced.PendingID,
		Action:      "select",
		WorkspaceID: "ws_a",
		Harness:     "claude",
	}); err != nil {
		t.Fatal(err)
	}
	if len(host.createCalls) != 1 || host.createCalls[0].Cwd != projectA {
		t.Fatalf("unexpected create calls: %+v", host.createCalls)
	}

	// Cancellation clears the pending choice.
	coordinator.HandleHostEvent(agenthost.Event{
		Type:          "exit",
		SessionID:     host.createCalls[0].SessionID,
		IncarnationID: "inc-12345678",
		Status:        "completed",
	})
	// Force a fresh pending by clearing the active binding through a second workspace with no active target is not
	// necessary: directly test cancel through a fresh coordinator state.
	coordinator.mu.Lock()
	coordinator.state.Active = nil
	coordinator.mu.Unlock()
	pending, err := coordinator.Dispatch(context.Background(), DispatchInput{Prompt: "new task"})
	if err != nil {
		t.Fatal(err)
	}
	cancelled, err := coordinator.ResolveChoice(context.Background(), ResolveInput{
		PendingID: pending.PendingID,
		Action:    "cancel",
	})
	if err != nil {
		t.Fatal(err)
	}
	if cancelled.Status != "cancelled" {
		t.Fatalf("cancel result = %+v", cancelled)
	}
}

func TestDryRunPolicyBlocksDispatch(t *testing.T) {
	coordinator := New(Options{Host: newFakeHost(), PolicyMode: "dry-run"})
	if _, err := coordinator.Dispatch(context.Background(), DispatchInput{Prompt: "fix it"}); err == nil {
		t.Fatal("expected dry-run dispatch error")
	}
}

func TestModelConfirmationRequiresALaterUserTurn(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	dataDir := filepath.Join(root, "data")
	for _, dir := range []string{project, dataDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	state := persistedState{
		Workspaces: []Workspace{{ID: "ws_1", Name: "project", Path: project, LastUsedAt: 1}},
		Sessions:   map[string]SessionRecord{},
	}
	raw, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(dataDir, stateFileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	host := newFakeHost()
	coordinator := New(Options{Host: host, DataDir: dataDir, PolicyMode: "auto"})
	pending, err := coordinator.Dispatch(context.Background(), DispatchInput{Prompt: "fix it", UserTurn: 4})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := coordinator.ResolveChoice(context.Background(), ResolveInput{
		PendingID: pending.PendingID,
		Action:    "confirm",
		UserTurn:  4,
	}); err == nil {
		t.Fatal("same-turn model confirmation must be rejected")
	}
	if _, err := coordinator.ResolveChoice(context.Background(), ResolveInput{
		PendingID: pending.PendingID,
		Action:    "confirm",
		UserTurn:  5,
	}); err != nil {
		t.Fatalf("later user turn should confirm: %v", err)
	}
	if len(host.createCalls) != 1 {
		t.Fatalf("create calls = %d, want 1", len(host.createCalls))
	}
}

func TestRequireConfirmationShowsHandoffCardAndAcceptsTrustedPromptEdit(t *testing.T) {
	root := t.TempDir()
	project := filepath.Join(root, "project")
	dataDir := filepath.Join(root, "data")
	for _, dir := range []string{project, dataDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	state := persistedState{
		Active: &Binding{WorkspaceID: "ws_1", Harness: "claude", SessionID: "ses_existing"},
		Workspaces: []Workspace{{
			ID: "ws_1", Name: "project", Path: project, LastUsedAt: 1, LastHarness: "claude",
		}},
		Sessions: map[string]SessionRecord{},
	}
	raw, _ := json.Marshal(state)
	if err := os.WriteFile(filepath.Join(dataDir, stateFileName), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	host := newFakeHost()
	var choices []ChoiceEvent
	coordinator := New(Options{
		Host: host, DataDir: dataDir, PolicyMode: "auto",
		EmitChoice: func(event ChoiceEvent) { choices = append(choices, event) },
	})
	visual := &VisualContext{
		WindowID:    "win_1",
		WindowTitle: "Studio — CarGame",
		ProcessName: "Studio",
		FrameID:     "f_9",
		FramePath:   filepath.Join(dataDir, "runs", "r1", "frames", "f_9.jpg"),
		Elements:    []ContextElement{{ID: "el_1", Role: "button", Name: "MoveButton"}},
		CapturedAt:  "2026-12-22T00:00:00Z",
		Source:      "active_window",
	}
	taskPrompt := "Fix the Output error and move MoveButton to the right."
	result, err := coordinator.Dispatch(context.Background(), DispatchInput{
		Prompt:              taskPrompt,
		OriginalText:        "fix this error and move that button",
		VisualContext:       visual,
		RequireConfirmation: true,
		UserTurn:            3,
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Status != "needs_choice" || result.Started || result.PendingID == "" {
		t.Fatalf("expected a pending handoff, got %+v", result)
	}
	if len(host.createCalls) != 0 {
		t.Fatalf("must not start before confirmation: %+v", host.createCalls)
	}
	if len(choices) != 1 {
		t.Fatalf("choice events = %+v", choices)
	}
	event := choices[0]
	if event.Status != "pending" || event.OriginalText != "fix this error and move that button" || event.FinalPrompt != taskPrompt {
		t.Fatalf("unexpected handoff event: %+v", event)
	}
	if event.VisualContext == nil || event.VisualContext.WindowTitle != "Studio — CarGame" ||
		len(event.VisualContext.Elements) != 1 || event.VisualContext.Elements[0].Name != "MoveButton" {
		t.Fatalf("visual context missing from event: %+v", event.VisualContext)
	}
	visual.Elements[0].Name = "mutated"
	if event.VisualContext.Elements[0].Name != "MoveButton" {
		t.Fatal("handoff event must carry a deep copy of visual context")
	}

	// Voice/model resolution cannot rewrite the final prompt.
	if _, err := coordinator.ResolveChoice(context.Background(), ResolveInput{
		PendingID: result.PendingID,
		Action:    "confirm",
		Prompt:    "model-rewritten prompt",
		UserTurn:  4,
	}); err == nil {
		t.Fatal("expected prompt override from voice path to be rejected")
	}

	edited := "Edited final prompt from the handoff card."
	started, err := coordinator.ResolveChoice(context.Background(), ResolveInput{
		PendingID:   result.PendingID,
		Action:      "select",
		WorkspaceID: "ws_1",
		Harness:     "claude",
		Prompt:      edited,
		TrustedUI:   true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !started.Started || started.Status != "started" {
		t.Fatalf("unexpected resolve result: %+v", started)
	}
	if len(host.createCalls) != 1 || host.createCalls[0].Prompt != edited {
		t.Fatalf("host did not receive edited prompt: %+v", host.createCalls)
	}
}
