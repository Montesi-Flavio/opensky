package planner

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

// TestQwenPlannerLive exercises the real workspace-scoped Qwen planner with
// tools, thinking, and a reasoning_content tool-call round-trip. It is skipped
// unless credentials are provided via the environment, for example:
//
//	ICODE_DIVE_QWEN_API_KEY=... ICODE_DIVE_QWEN_WORKSPACE_ID=ws-... \
//	  go test ./internal/planner -run TestQwenPlannerLive -v
//
// Optional: ICODE_DIVE_QWEN_REGION (default cn-beijing),
// ICODE_DIVE_QWEN_MODEL (default qwen3.8-max), ICODE_DIVE_QWEN_REASONING_EFFORT.
func TestQwenPlannerLive(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_API_KEY"))
	workspace := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_WORKSPACE_ID"))
	if key == "" || workspace == "" {
		t.Skip("set ICODE_DIVE_QWEN_API_KEY and ICODE_DIVE_QWEN_WORKSPACE_ID to run the Qwen planner live test")
	}
	modelID := strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_MODEL"))
	if modelID == "" {
		modelID = DefaultQwenModel
	}
	client, err := NewQwen(QwenConfig{
		WorkspaceID:     workspace,
		Region:          strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_REGION")),
		Model:           modelID,
		APIKey:          key,
		ReasoningEffort: strings.TrimSpace(os.Getenv("ICODE_DIVE_QWEN_REASONING_EFFORT")),
		MaxTokens:       4096,
		Timeout:         180 * time.Second,
	})
	if err != nil {
		t.Fatalf("NewQwen: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Second)
	defer cancel()
	tools := []model.ToolDefinition{{
		Name:        "ping",
		Description: "Return the supplied value.",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"value": map[string]any{"type": "string"},
			},
			"required":             []string{"value"},
			"additionalProperties": false,
		},
	}}
	firstMessages := []Message{{Role: RoleUser, Text: "Call the ping tool with value pong."}}
	first, err := client.Complete(ctx, Request{
		Instructions: "You are testing tool calling. When asked to call ping, call it with the requested value.",
		Tools:        tools,
		Messages:     firstMessages,
	})
	if err != nil {
		t.Fatalf("first Complete: %v", err)
	}
	if len(first.ToolCalls) == 0 {
		t.Fatalf("expected a tool call, got text=%q reasoning=%q finish=%q", first.Text, first.Reasoning, first.StopReason)
	}
	call := first.ToolCalls[0]
	if call.Name != "ping" || !strings.Contains(string(call.Input), "pong") {
		t.Fatalf("unexpected tool call: %+v input=%s", call, string(call.Input))
	}
	second, err := client.Complete(ctx, Request{
		Instructions: "You are testing tool calling. The ping tool succeeded; answer with a short text reply.",
		Tools:        tools,
		Messages: []Message{
			firstMessages[0],
			{Role: RoleAssistant, Text: first.Text, Reasoning: first.Reasoning, ToolCalls: first.ToolCalls},
			{Role: RoleTool, ToolCallID: call.ID, ToolName: call.Name, Text: `{"ok":true,"value":"pong"}`},
		},
	})
	if err != nil {
		t.Fatalf("second Complete (reasoning_content round-trip): %v", err)
	}
	if strings.TrimSpace(second.Text) == "" {
		t.Fatalf("expected final text after tool result, got text=%q reasoning=%q tool_calls=%d finish=%q", second.Text, second.Reasoning, len(second.ToolCalls), second.StopReason)
	}
	t.Logf("qwen live planner ok: model=%s first reasoning=%d chars tool=%s second text=%q reasoning=%d chars",
		client.Model(), len(first.Reasoning), call.Name, strings.TrimSpace(second.Text), len(second.Reasoning))
}
