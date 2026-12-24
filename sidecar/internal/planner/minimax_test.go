package planner

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestMiniMaxCompleteMapsMessagesToolsAndImages(t *testing.T) {
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"choices":[{
				"message":{
					"role":"assistant",
					"content":"clicked",
					"reasoning_content":"because the button is visible",
					"tool_calls":[{"id":"call_2","type":"function","function":{"name":"click","arguments":"{\"x\":1,\"y\":2}"}}]
				},
				"finish_reason":"tool_calls"
			}],
			"usage":{"prompt_tokens":10,"completion_tokens":5,"total_tokens":15}
		}`))
	}))
	defer srv.Close()

	client, err := NewMiniMax(MiniMaxConfig{
		BaseURL:             srv.URL + "/v1",
		Model:               "MiniMax-M4",
		APIKey:              "test-key",
		ReasoningEffort:     "low",
		MaxCompletionTokens: 2048,
		HTTPClient:          srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewMiniMax: %v", err)
	}
	resp, err := client.Complete(context.Background(), Request{
		Instructions: "system rules",
		Tools: []model.ToolDefinition{{
			Name:        "click",
			Description: "click a point",
			InputSchema: map[string]any{"type": "object"},
		}},
		Messages: []Message{
			{Role: RoleUser, Text: "click the button"},
			{
				Role:      RoleAssistant,
				Reasoning: "I should observe first",
				ToolCalls: []model.ToolCall{{ID: "call_1", Name: "observe", Input: json.RawMessage(`{}`)}},
			},
			{
				Role:       RoleTool,
				ToolCallID: "call_1",
				ToolName:   "observe",
				Text:       `{"ok":true}`,
				Images:     []Image{{ID: "f_1", MIME: "image/jpeg", Data: []byte{0xff, 0xd8, 0xff}}},
			},
		},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}

	if gotPath != "/v1/chat/completions" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer test-key" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotBody["model"] != "MiniMax-M4" || gotBody["reasoning_effort"] != "low" {
		t.Fatalf("unexpected request metadata: %+v", gotBody)
	}
	messages, ok := gotBody["messages"].([]any)
	if !ok || len(messages) != 5 {
		t.Fatalf("messages = %#v", gotBody["messages"])
	}
	assistant, _ := messages[2].(map[string]any)
	if assistant["reasoning_content"] != "I should observe first" {
		t.Fatalf("missing reasoning_content: %+v", assistant)
	}
	toolCalls, _ := assistant["tool_calls"].([]any)
	if len(toolCalls) != 1 {
		t.Fatalf("assistant tool_calls = %+v", assistant["tool_calls"])
	}
	toolMessage, _ := messages[3].(map[string]any)
	if toolMessage["role"] != "tool" || toolMessage["tool_call_id"] != "call_1" {
		t.Fatalf("tool message = %+v", toolMessage)
	}
	imageMessage, _ := messages[4].(map[string]any)
	imageContent, _ := imageMessage["content"].([]any)
	if len(imageContent) != 2 || !strings.Contains(strings.ToLower(mustJSON(imageContent[1])), "data:image/jpeg;base64") {
		t.Fatalf("expected image content part, got %+v", imageMessage)
	}
	tools, _ := gotBody["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %+v", gotBody["tools"])
	}

	if resp.Text != "clicked" || resp.Reasoning != "because the button is visible" || resp.StopReason != "tool_calls" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ID != "call_2" || resp.ToolCalls[0].Name != "click" {
		t.Fatalf("unexpected tool calls: %+v", resp.ToolCalls)
	}
	if resp.Usage.InputTokens != 10 || resp.Usage.OutputTokens != 5 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestMiniMaxCompleteHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"bad key"}}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	client, err := NewMiniMax(MiniMaxConfig{
		BaseURL:    srv.URL,
		APIKey:     "test-key",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewMiniMax: %v", err)
	}
	_, err = client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "401") || strings.Contains(err.Error(), "test-key") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMiniMaxRequiresAPIKey(t *testing.T) {
	client, err := NewMiniMax(MiniMaxConfig{})
	if err != nil {
		t.Fatalf("NewMiniMax: %v", err)
	}
	_, err = client.Complete(context.Background(), Request{})
	if err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("expected API key error, got %v", err)
	}
}

func mustJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}
