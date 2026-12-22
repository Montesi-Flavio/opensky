package tools

import (
	"context"
	"fmt"

	"github.com/icodehq/icode-dive/sidecar/internal/harnessdispatch"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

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
		"If the tool returns needs_choice, speak the returned question and candidate names to the user, wait for confirmation, and then call resolve_harness_choice with the pending_id. " +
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
	result, err := t.Coordinator.Dispatch(ctx, harnessdispatch.DispatchInput{
		Prompt:     in.Prompt,
		Workspace:  in.Workspace,
		Harness:    in.Harness,
		NewSession: in.NewSession,
		UserTurn:   env.UserTurns,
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
