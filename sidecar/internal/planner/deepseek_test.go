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

func TestDeepSeekCompleteMapsMessagesToolsImagesAndThinking(t *testing.T) {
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
					"reasoning_content":"the button is visible",
					"tool_calls":[{"id":"call_2","type":"function","function":{"name":"click","arguments":"{\"x\":1,\"y\":2}"}}]
				},
				"finish_reason":"tool_calls"
			}],
			"usage":{"prompt_tokens":20,"completion_tokens":7,"total_tokens":27}
		}`))
	}))
	defer srv.Close()

	client, err := NewDeepSeek(DeepSeekConfig{
		BaseURL:         srv.URL,
		Model:           "deepseek-flash",
		APIKey:          "test-key",
		ReasoningEffort: "low",
		MaxTokens:       2048,
		HTTPClient:      srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewDeepSeek: %v", err)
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

	if gotPath != "/chat/completions" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer test-key" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotBody["model"] != "deepseek-flash" || gotBody["reasoning_effort"] != "low" || gotBody["max_tokens"] != float64(2048) {
		t.Fatalf("unexpected request metadata: %+v", gotBody)
	}
	if _, exists := gotBody["max_completion_tokens"]; exists {
		t.Fatalf("DeepSeek request must use max_tokens, got %+v", gotBody)
	}
	thinking, _ := gotBody["thinking"].(map[string]any)
	if thinking["type"] != "enabled" {
		t.Fatalf("thinking = %#v", gotBody["thinking"])
	}
	if _, exists := gotBody["tool_choice"]; exists {
		t.Fatalf("request should leave tool_choice at provider default: %+v", gotBody)
	}
	messages, ok := gotBody["messages"].([]any)
	if !ok || len(messages) != 5 {
		t.Fatalf("messages = %#v", gotBody["messages"])
	}
	assistant, _ := messages[2].(map[string]any)
	if assistant["reasoning_content"] != "I should observe first" {
		t.Fatalf("missing reasoning_content round-trip: %+v", assistant)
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
	if len(imageContent) != 2 {
		t.Fatalf("expected text + image content, got %+v", imageMessage)
	}
	imagePart, _ := imageContent[1].(map[string]any)
	imageURL, _ := imagePart["image_url"].(map[string]any)
	if !strings.Contains(strings.ToLower(mustJSON(imageURL["url"])), "data:image/jpeg;base64") || imageURL["detail"] != "high" {
		t.Fatalf("expected high-detail data URL image, got %+v", imagePart)
	}
	tools, _ := gotBody["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %+v", tools)
	}
	tool, _ := tools[0].(map[string]any)
	if tool["type"] != "function" {
		t.Fatalf("expected only function tools, got %+v", tool)
	}

	if resp.Text != "clicked" || resp.Reasoning != "the button is visible" || resp.StopReason != "tool_calls" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ID != "call_2" || resp.ToolCalls[0].Name != "click" {
		t.Fatalf("unexpected tool calls: %+v", resp.ToolCalls)
	}
	if resp.Usage.InputTokens != 20 || resp.Usage.OutputTokens != 7 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}
}

func TestDeepSeekDisableThinkingOmitsReasoningEffort(t *testing.T) {
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode: %v", err)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`))
	}))
	defer srv.Close()
	client, err := NewDeepSeek(DeepSeekConfig{
		BaseURL:         srv.URL,
		APIKey:          "test-key",
		DisableThinking: true,
		HTTPClient:      srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewDeepSeek: %v", err)
	}
	if _, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	thinking, _ := gotBody["thinking"].(map[string]any)
	if thinking["type"] != "disabled" {
		t.Fatalf("thinking = %#v", gotBody["thinking"])
	}
	if _, exists := gotBody["reasoning_effort"]; exists {
		t.Fatalf("reasoning_effort should be omitted when thinking is disabled: %+v", gotBody)
	}
}

func TestDeepSeekHTTPErrorsAndDefaults(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   []string
	}{
		{http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, []string{"401", "check API key"}},
		{http.StatusBadRequest, `{"error":{"message":"reasoning_content missing"}}`, []string{"400", "reasoning_content"}},
		{http.StatusTooManyRequests, `{"error":{"message":"too many"}}`, []string{"429", "too many requests"}},
		{http.StatusServiceUnavailable, `{"error":{"message":"busy"}}`, []string{"503", "retry later"}},
		{http.StatusGatewayTimeout, `{"error":{"message":"timeout"}}`, []string{"504", "retry later"}},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, tc.body, tc.status)
		}))
		client, err := NewDeepSeek(DeepSeekConfig{BaseURL: srv.URL, APIKey: "test-key", HTTPClient: srv.Client()})
		if err != nil {
			srv.Close()
			t.Fatalf("NewDeepSeek: %v", err)
		}
		_, err = client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
		srv.Close()
		if err == nil {
			t.Fatalf("status %d: expected error", tc.status)
		}
		for _, part := range tc.want {
			if !strings.Contains(err.Error(), part) {
				t.Fatalf("status %d error = %q, want %q", tc.status, err, part)
			}
		}
		if strings.Contains(err.Error(), "test-key") {
			t.Fatalf("error leaked API key: %v", err)
		}
	}

	client, err := NewDeepSeek(DeepSeekConfig{})
	if err != nil {
		t.Fatalf("NewDeepSeek defaults: %v", err)
	}
	if client.Model() != DefaultDeepSeekModel {
		t.Fatalf("model = %q", client.Model())
	}
	_, err = client.Complete(context.Background(), Request{})
	if err == nil || !strings.Contains(err.Error(), "API key") || !strings.Contains(err.Error(), "ICODE_DIVE_DEEPSEEK_API_KEY") {
		t.Fatalf("expected API key error, got %v", err)
	}
}

func TestDeepSeekConstructorValidationAndEffortAliases(t *testing.T) {
	if _, err := NewDeepSeek(DeepSeekConfig{BaseURL: "://bad"}); err == nil {
		t.Fatal("expected invalid base URL error")
	}
	if _, err := NewDeepSeek(DeepSeekConfig{ReasoningEffort: "giant"}); err == nil {
		t.Fatal("expected invalid reasoning effort error")
	}
	if _, err := NewDeepSeek(DeepSeekConfig{MaxTokens: -1}); err == nil {
		t.Fatal("expected negative max tokens error")
	}
	for raw, want := range map[string]string{"": "low", "minimal": "low", "medium": "high", "xhigh": "high", "high": "high", "ultra": "max", "max": "max"} {
		got, err := normalizeDeepSeekEffort(raw)
		if err != nil || got != want {
			t.Fatalf("normalizeDeepSeekEffort(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if got, err := normalizeDeepSeekEffort("none"); err != nil || got != "none" {
		t.Fatalf("none = %q, %v", got, err)
	}
}
