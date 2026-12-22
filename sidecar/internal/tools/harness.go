package tools

import (
	"context"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/icodehq/icode-dive/sidecar/internal/harnessdispatch"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

const (
	maxVisualContextElements = 8
	maxVisualElementName     = 80
	maxHandoffPromptRunes    = 20_000
)

func truncateLabel(value string, limit int) string {
	runes := []rune(strings.TrimSpace(value))
	if limit <= 0 || len(runes) <= limit {
		return string(runes)
	}
	return string(runes[:limit]) + "…"
}

// buildVisualContext snapshots the active window, the latest accessibility
// elements and a persisted frame path for the handoff card. Only non-sensitive
// element names leave the tools layer; raw values and descriptions stay out.
func buildVisualContext(env ToolEnv) *harnessdispatch.VisualContext {
	if env.State == nil {
		return nil
	}
	snapshot := env.State.Snapshot()
	if snapshot == nil {
		return nil
	}
	context := &harnessdispatch.VisualContext{
		WindowID:    snapshot.Window.ID,
		WindowTitle: strings.TrimSpace(snapshot.Window.Title),
		ProcessName: strings.TrimSpace(snapshot.Window.ProcessName),
		FrameID:     snapshot.Frame.ID,
		FramePath:   snapshot.Frame.Path,
		Source:      "active_window",
	}
	if !snapshot.CapturedAt.IsZero() {
		context.CapturedAt = snapshot.CapturedAt.UTC().Format(time.RFC3339)
	}
	if context.FramePath == "" && env.Frames != nil && snapshot.Image != nil {
		if saved, err := env.Frames.Save(store.FrameMeta{
			WindowID: snapshot.Window.ID,
			Scale:    snapshot.Window.DPIScale,
		}, snapshot.Image); err == nil {
			context.FrameID = saved.ID
			context.FramePath = saved.Path
		}
	}
	frameID, elements := env.State.Elements()
	if len(elements) > 0 && (frameID == "" || frameID == snapshot.Frame.ID || frameID == context.FrameID) {
		seen := make(map[string]bool, maxVisualContextElements)
		for _, element := range elements {
			if element.Sensitive {
				continue
			}
			name := strings.TrimSpace(element.Name)
			if name == "" {
				continue
			}
			role := strings.TrimSpace(element.Role)
			key := strings.ToLower(role) + "\x00" + strings.ToLower(name)
			if seen[key] {
				continue
			}
			seen[key] = true
			context.Elements = append(context.Elements, harnessdispatch.ContextElement{
				ID:   element.ID,
				Role: truncateLabel(role, 32),
				Name: truncateLabel(name, maxVisualElementName),
			})
			if len(context.Elements) >= maxVisualContextElements {
				break
			}
		}
	}
	if context.WindowID == "" && context.WindowTitle == "" && context.ProcessName == "" &&
		context.FrameID == "" && context.FramePath == "" && len(context.Elements) == 0 {
		return nil
	}
	return context
}

func oneLine(value string) string {
	return strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
}

// composeFinalPrompt appends a compact, deterministic visual-context block so
// the coding agent receives the captured window, referenced controls and the
// local screenshot path even when the realtime model only gave a short prompt.
func composeFinalPrompt(prompt string, visual *harnessdispatch.VisualContext) string {
	if visual == nil {
		return prompt
	}
	var elements []string
	for _, element := range visual.Elements {
		name := oneLine(element.Name)
		if name == "" {
			continue
		}
		role := oneLine(element.Role)
		if role != "" {
			elements = append(elements, fmt.Sprintf("%s [%s]", name, role))
		} else {
			elements = append(elements, name)
		}
	}
	windowLine := ""
	if label := oneLine(visual.WindowTitle); label != "" {
		if process := oneLine(visual.ProcessName); process != "" && !strings.Contains(strings.ToLower(label), strings.ToLower(process)) {
			label += " (" + process + ")"
		}
		windowLine = "- Active window: " + label
	} else if process := oneLine(visual.ProcessName); process != "" {
		windowLine = "- Active window: " + process
	}
	frameLine := ""
	if framePath := oneLine(visual.FramePath); framePath != "" {
		frameLine = "- Screenshot: " + framePath
	}
	elementsLine := ""
	if len(elements) > 0 {
		elementsLine = "- UI elements: " + strings.Join(elements, ", ")
	}
	attempts := make([][]string, 0, 3)
	full := make([]string, 0, 3)
	if windowLine != "" {
		full = append(full, windowLine)
	}
	if elementsLine != "" {
		full = append(full, elementsLine)
	}
	if frameLine != "" {
		full = append(full, frameLine)
	}
	if len(full) > 0 {
		attempts = append(attempts, full)
	}
	if frameLine != "" {
		attempts = append(attempts, []string{frameLine})
	}
	if elementsLine != "" {
		attempts = append(attempts, []string{elementsLine})
	}
	const header = "\n\nVisual context captured by iCode Dive:\n"
	for _, candidate := range attempts {
		block := header + strings.Join(candidate, "\n")
		if utf8.RuneCountInString(prompt)+utf8.RuneCountInString(block) <= maxHandoffPromptRunes {
			return prompt + block
		}
	}
	return prompt
}

func harnessDispatchData(result harnessdispatch.DispatchResult) map[string]any {
	data := map[string]any{
		"status": result.Status,
	}
	if result.PendingID != "" {
		data["pending_id"] = result.PendingID
	}
	if result.Question != "" {
		data["question"] = result.Question
	}
	if result.DefaultWorkspaceID != "" {
		data["default_workspace_id"] = result.DefaultWorkspaceID
	}
	if result.DefaultHarness != "" {
		data["default_harness"] = result.DefaultHarness
	}
	if len(result.Workspaces) > 0 {
		data["workspaces"] = result.Workspaces
	}
	if len(result.Harnesses) > 0 {
		data["harnesses"] = result.Harnesses
	}
	if result.RequiresFolder {
		data["requires_folder"] = true
	}
	if result.WorkspaceID != "" {
		data["workspace_id"] = result.WorkspaceID
		data["workspace_name"] = result.WorkspaceName
	}
	if result.Harness != "" {
		data["harness"] = result.Harness
		data["harness_label"] = result.HarnessLabel
	}
	if result.SessionID != "" {
		data["session_id"] = result.SessionID
	}
	if result.Message != "" {
		data["message"] = result.Message
	}
	if result.Started {
		data["started"] = true
	}
	return data
}

// DispatchHarnessTool hands a coding prompt to a Harness after resolving (or
// explicitly confirming) one active workspace + Harness binding.
type DispatchHarnessTool struct {
	Coordinator *harnessdispatch.Coordinator
}

type dispatchHarnessInput struct {
	Prompt     string `json:"prompt"`
	Workspace  string `json:"workspace,omitempty"`
	Harness    string `json:"harness,omitempty"`
	NewSession bool   `json:"new_session,omitempty"`
}

func (DispatchHarnessTool) Name() string { return "dispatch_harness_task" }

func (DispatchHarnessTool) Description() string {
	return "Start a coding task in a headless coding Harness (Claude Code, Codex, OpenCode, Gemini CLI, Qwen Code, Cursor, etc.). " +
		"Use this whenever the user asks you to hand work to a coding agent. Pass the user's task as prompt; do not include file paths as workspace identifiers. " +
		"A confirmation card shows your prompt plus the captured visual context, and nothing starts until the user confirms. " +
		"If the tool returns needs_choice, briefly speak the returned question and candidate names, wait for confirmation, and then call resolve_harness_choice with the pending_id. " +
		"Never claim the task started until this tool or resolve_harness_choice returns started=true. Do not invent workspace IDs, harness IDs, or paths."
}

func (DispatchHarnessTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"prompt": map[string]any{
				"type":        "string",
				"maxLength":   20000,
				"description": "The coding task to give the Harness, in the user's language and with all relevant context.",
			},
			"workspace": map[string]any{
				"type":        "string",
				"maxLength":   120,
				"description": "Optional workspace short name or candidate id only when the user explicitly named it; never a filesystem path.",
			},
			"harness": map[string]any{
				"type":        "string",
				"maxLength":   64,
				"description": "Optional Harness id or label only when the user explicitly named one.",
			},
			"new_session": map[string]any{
				"type":        "boolean",
				"description": "Set true only when the user explicitly asks to start a new conversation.",
			},
		},
		"required":             []string{"prompt"},
		"additionalProperties": false,
	}
}

func (DispatchHarnessTool) Idempotent() bool { return false }

func (t DispatchHarnessTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	if t.Coordinator == nil {
		return ToolResult{OK: false, Status: StatusFailed, Error: "coding harness dispatch is not configured"}
	}
	var in dispatchHarnessInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
	}
	visualContext := buildVisualContext(env)
	result, err := t.Coordinator.Dispatch(ctx, harnessdispatch.DispatchInput{
		Prompt:              composeFinalPrompt(in.Prompt, visualContext),
		Workspace:           in.Workspace,
		Harness:             in.Harness,
		NewSession:          in.NewSession,
		OriginalText:        env.UserText,
		VisualContext:       visualContext,
		RequireConfirmation: true,
		UserTurn:            env.UserTurns,
	})
	if err != nil {
		return ToolResult{OK: false, Status: StatusFailed, Error: err.Error()}
	}
	data := harnessDispatchData(result)
	switch result.Status {
	case "started":
		return ToolResult{
			OK:     true,
			Status: StatusExecuted,
			Text:   result.Message,
			Data:   data,
		}
	case "needs_choice":
		text := fmt.Sprintf(
			"Target confirmation required. Ask the user exactly this question aloud: %q. "+
				"You may mention the short candidate names, but never read absolute paths. "+
				"Wait for the user's answer, then call resolve_harness_choice with pending_id %q. "+
				"If the user wants to choose a folder, call resolve_harness_choice with action choose_folder.",
			result.Question, result.PendingID,
		)
		return ToolResult{
			OK:       true,
			Status:   StatusExecuted,
			Text:     text,
			Question: result.Question,
			Data:     data,
		}
	default:
		return ToolResult{OK: true, Status: StatusExecuted, Text: result.Message, Data: data}
	}
}

// ResolveHarnessChoiceTool answers a pending binding confirmation with an
// explicit voice action. It cannot accept filesystem paths.
type ResolveHarnessChoiceTool struct {
	Coordinator *harnessdispatch.Coordinator
}

type resolveHarnessChoiceInput struct {
	PendingID   string `json:"pending_id"`
	Action      string `json:"action"`
	WorkspaceID string `json:"workspace_id,omitempty"`
	Harness     string `json:"harness,omitempty"`
}

func (ResolveHarnessChoiceTool) Name() string { return "resolve_harness_choice" }

func (ResolveHarnessChoiceTool) Description() string {
	return "Resolve a pending coding-harness target choice after the user has answered. " +
		"Use action confirm for the proposed default, select when the user named a candidate workspace or harness, " +
		"choose_folder when the user wants to pick a folder, or cancel. Only use candidate ids returned by dispatch_harness_task. " +
		"Never pass filesystem paths."
}

func (ResolveHarnessChoiceTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"pending_id": map[string]any{
				"type":        "string",
				"maxLength":   128,
				"description": "The pending_id returned by dispatch_harness_task.",
			},
			"action": map[string]any{
				"type":        "string",
				"enum":        []string{"confirm", "select", "choose_folder", "cancel"},
				"description": "confirm the default, select a candidate, choose a folder on screen, or cancel.",
			},
			"workspace_id": map[string]any{
				"type":        "string",
				"maxLength":   128,
				"description": "Candidate workspace id when action is select.",
			},
			"harness": map[string]any{
				"type":        "string",
				"maxLength":   64,
				"description": "Candidate harness id when action is select and the user wants to change the Harness.",
			},
		},
		"required":             []string{"pending_id", "action"},
		"additionalProperties": false,
	}
}

func (ResolveHarnessChoiceTool) Idempotent() bool { return false }

func (t ResolveHarnessChoiceTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	if t.Coordinator == nil {
		return ToolResult{OK: false, Status: StatusFailed, Error: "coding harness dispatch is not configured"}
	}
	var in resolveHarnessChoiceInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
	}
	result, err := t.Coordinator.ResolveChoice(ctx, harnessdispatch.ResolveInput{
		PendingID:   in.PendingID,
		Action:      in.Action,
		WorkspaceID: in.WorkspaceID,
		Harness:     in.Harness,
		UserTurn:    env.UserTurns,
	})
	if err != nil {
		return ToolResult{OK: false, Status: StatusFailed, Error: err.Error()}
	}
	data := harnessDispatchData(result)
	switch result.Status {
	case "started":
		return ToolResult{OK: true, Status: StatusExecuted, Text: result.Message, Data: data}
	case "needs_choice":
		text := fmt.Sprintf(
			"Still waiting for the user to choose a project folder. Ask them to select a folder on screen or confirm an option. "+
				"Question: %q",
			result.Question,
		)
		return ToolResult{OK: true, Status: StatusExecuted, Text: text, Question: result.Question, Data: data}
	default:
		text := result.Message
		if text == "" {
			text = "Target choice resolved."
		}
		return ToolResult{OK: true, Status: StatusExecuted, Text: text, Data: data}
	}
}

// GetHarnessTaskStatusTool reports the active harness session state.
type GetHarnessTaskStatusTool struct {
	Coordinator *harnessdispatch.Coordinator
}

func (GetHarnessTaskStatusTool) Name() string { return "get_harness_task_status" }

func (GetHarnessTaskStatusTool) Description() string {
	return "Report whether the active coding Harness task is running, completed, failed, or cancelled, and which workspace/Harness it uses."
}

func (GetHarnessTaskStatusTool) InputSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{},
		"additionalProperties": false,
	}
}

func (GetHarnessTaskStatusTool) Idempotent() bool { return true }

func (t GetHarnessTaskStatusTool) Execute(ctx context.Context, call model.ToolCall, _ ToolEnv) ToolResult {
	if t.Coordinator == nil {
		return ToolResult{OK: false, Status: StatusFailed, Error: "coding harness dispatch is not configured"}
	}
	result, err := t.Coordinator.Status(ctx)
	if err != nil {
		return ToolResult{OK: false, Status: StatusFailed, Error: err.Error()}
	}
	data := map[string]any{
		"state":  result.State,
		"active": result.Active,
	}
	if result.WorkspaceID != "" {
		data["workspace_id"] = result.WorkspaceID
		data["workspace_name"] = result.WorkspaceName
	}
	if result.Harness != "" {
		data["harness"] = result.Harness
		data["harness_label"] = result.HarnessLabel
	}
	if result.SessionID != "" {
		data["session_id"] = result.SessionID
	}
	if result.ExitCode != nil {
		data["exit_code"] = *result.ExitCode
	}
	if result.Error != "" {
		data["error"] = result.Error
	}
	text := fmt.Sprintf("Harness task state: %s", result.State)
	if result.WorkspaceName != "" || result.HarnessLabel != "" {
		text = fmt.Sprintf("Harness task state: %s (%s · %s)", result.State, result.WorkspaceName, result.HarnessLabel)
	}
	if result.Error != "" {
		text += "; error: " + result.Error
	}
	return ToolResult{OK: true, Status: StatusExecuted, Text: text, Data: data}
}

// StopHarnessTaskTool asks the Agent Host to terminate the live harness
// process tree for the active turn.
type StopHarnessTaskTool struct {
	Coordinator *harnessdispatch.Coordinator
}

func (StopHarnessTaskTool) Name() string { return "stop_harness_task" }

func (StopHarnessTaskTool) Description() string {
	return "Stop the currently running coding Harness task. Use when the user says stop, cancel, or wants to interrupt the active coding task."
}

func (StopHarnessTaskTool) InputSchema() map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           map[string]any{},
		"additionalProperties": false,
	}
}

func (StopHarnessTaskTool) Idempotent() bool { return false }

func (t StopHarnessTaskTool) Execute(ctx context.Context, call model.ToolCall, _ ToolEnv) ToolResult {
	if t.Coordinator == nil {
		return ToolResult{OK: false, Status: StatusFailed, Error: "coding harness dispatch is not configured"}
	}
	result, err := t.Coordinator.Stop(ctx)
	if err != nil {
		return ToolResult{OK: false, Status: StatusFailed, Error: err.Error()}
	}
	text := result.Message
	if text == "" {
		text = "Stop requested."
	}
	return ToolResult{OK: true, Status: StatusExecuted, Text: text, Data: harnessDispatchData(result)}
}
