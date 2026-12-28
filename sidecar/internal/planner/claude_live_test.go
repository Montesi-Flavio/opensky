package planner

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

// TestClaudePlannerLive is opt-in: it never runs in CI and is skipped unless
// ICODE_DIVE_CLAUDE_API_KEY is set. It exercises the real Anthropic Messages
// API with adaptive thinking, a tool call, and provider-state replay.
//
//	ICODE_DIVE_CLAUDE_API_KEY=... go test ./internal/planner -run TestClaudePlannerLive -v
//
// Optional: ICODE_DIVE_CLAUDE_BASE_URL, ICODE_DIVE_CLAUDE_MODEL,
// ICODE_DIVE_CLAUDE_EFFORT.
func TestClaudePlannerLive(t *testing.T) {
	key := strings.TrimSpace(os.Getenv("ICODE_DIVE_CLAUDE_API_KEY"))
	if key == "" {
		t.Skip("ICODE_DIVE_CLAUDE_API_KEY is not set; Claude live verification is opt-in")
	}
	modelID := strings.TrimSpace(os.Getenv("ICODE_DIVE_CLAUDE_MODEL"))
	if modelID == "" {
		modelID = DefaultClaudeModel
	}
	client, err := NewClaude(ClaudeConfig{
		BaseURL:   strings.TrimSpace(os.Getenv("ICODE_DIVE_CLAUDE_BASE_URL")),
		Model:     modelID,
		APIKey:    key,
		Effort:    strings.TrimSpace(os.Getenv("ICODE_DIVE_CLAUDE_EFFORT")),
		Timeout:   180 * time.Second,
		MaxTokens: 16000,
	})
	if err != nil {
		t.Fatalf("NewClaude: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Minute)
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
		t.Fatalf("expected a tool call, got text=%q reasoning=%q stop=%q", first.Text, first.Reasoning, first.StopReason)
	}
	call := first.ToolCalls[0]
	second, err := client.Complete(ctx, Request{
		Instructions: "You are testing tool calling. The ping tool succeeded; answer with a short text reply.",
		Tools:        tools,
		Messages: []Message{
			firstMessages[0],
			{Role: RoleAssistant, Text: first.Text, Reasoning: first.Reasoning, ToolCalls: first.ToolCalls, ProviderState: first.ProviderState},
			{Role: RoleTool, ToolCallID: call.ID, ToolName: call.Name, Text: `{"ok":true,"value":"pong"}`},
		},
	})
	if err != nil {
		t.Fatalf("second Complete: %v", err)
	}
	if strings.TrimSpace(second.Text) == "" {
		t.Fatalf("expected final text, got %+v", second)
	}
	t.Logf("claude live planner ok: model=%s tool=%s text=%q", client.Model(), call.Name, strings.TrimSpace(second.Text))
}
