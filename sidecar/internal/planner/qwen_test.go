package planner

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestQwenCompleteMapsMessagesToolsImagesAndReasoning(t *testing.T) {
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

	client, err := NewQwen(QwenConfig{
		BaseURL:         srv.URL + "/compatible-mode/v1",
		Model:           "qwen3.8-max",
		APIKey:          "test-key",
		ReasoningEffort: "medium",
		MaxTokens:       2048,
		HTTPClient:      srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewQwen: %v", err)
	}
	if client.Model() != "qwen3.8-max" {
		t.Fatalf("Model() = %q", client.Model())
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

	if gotPath != "/compatible-mode/v1/chat/completions" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer test-key" {
		t.Fatalf("auth = %q", gotAuth)
	}
	if gotBody["model"] != "qwen3.8-max" || gotBody["reasoning_effort"] != "medium" || gotBody["max_tokens"] != float64(2048) {
		t.Fatalf("unexpected request metadata: %+v", gotBody)
	}
	if _, exists := gotBody["max_completion_tokens"]; exists {
		t.Fatalf("Qwen request must use max_tokens, got %+v", gotBody)
	}
	if _, exists := gotBody["enable_search"]; exists {
		t.Fatalf("Qwen request must not enable provider-side search: %+v", gotBody)
	}
	if _, exists := gotBody["thinking"]; exists {
		t.Fatalf("Qwen request should use reasoning_effort, not DeepSeek thinking: %+v", gotBody)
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

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestQwenDerivesWorkspaceHostAndDefaults(t *testing.T) {
	var gotURL, gotBody string
	client, err := NewQwen(QwenConfig{
		WorkspaceID: "ws-test",
		Region:      "cn-beijing",
		APIKey:      "test-key",
		HTTPClient: &http.Client{Transport: roundTripFunc(func(r *http.Request) (*http.Response, error) {
			gotURL = r.URL.String()
			data, _ := io.ReadAll(r.Body)
			gotBody = string(data)
			return &http.Response{
				StatusCode: http.StatusOK,
				Header:     http.Header{"Content-Type": []string{"application/json"}},
				Body:       io.NopCloser(strings.NewReader(`{"choices":[{"message":{"role":"assistant","content":"ok"},"finish_reason":"stop"}]}`)),
				Request:    r,
			}, nil
		})},
	})
	if err != nil {
		t.Fatalf("NewQwen: %v", err)
	}
	resp, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err != nil || resp.Text != "ok" {
		t.Fatalf("Complete = %+v, %v", resp, err)
	}
	if gotURL != "https://ws-test.cn-beijing.maas.aliyuncs.com/compatible-mode/v1/chat/completions" {
		t.Fatalf("url = %q", gotURL)
	}
	var body map[string]any
	if err := json.Unmarshal([]byte(gotBody), &body); err != nil {
		t.Fatalf("decode body: %v", err)
	}
	if body["model"] != DefaultQwenModel || body["reasoning_effort"] != DefaultQwenReasoningEffort || body["max_tokens"] != float64(DefaultQwenMaxTokens) {
		t.Fatalf("defaults not applied: %+v", body)
	}
}

func TestQwenReasoningEffortNormalization(t *testing.T) {
	cases := map[string]string{
		"":       "medium",
		"low":    "low",
		"medium": "medium",
		"high":   "xhigh",
		"xhigh":  "xhigh",
		"max":    "xhigh",
		"none":   "none",
	}
	for raw, want := range cases {
		got, err := normalizeQwenEffort(raw)
		if err != nil || got != want {
			t.Fatalf("normalizeQwenEffort(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}
	if _, err := normalizeQwenEffort("extreme"); err == nil || !strings.Contains(err.Error(), "invalid reasoning effort") {
		t.Fatalf("expected invalid effort error, got %v", err)
	}
}

func TestQwenConfigValidationAndErrors(t *testing.T) {
	if _, err := NewQwen(QwenConfig{APIKey: "test-key"}); err == nil || !strings.Contains(err.Error(), "workspace") {
		t.Fatalf("expected workspace error, got %v", err)
	}
	if _, err := NewQwen(QwenConfig{WorkspaceID: "ws-test", Region: "moon", APIKey: "k"}); err == nil || !strings.Contains(err.Error(), "region") {
		t.Fatalf("expected region error, got %v", err)
	}
	if _, err := NewQwen(QwenConfig{WorkspaceID: "bad/ws"}); err == nil {
		t.Fatal("expected invalid workspace error")
	}
	if _, err := NewQwen(QwenConfig{BaseURL: "not a url"}); err == nil {
		t.Fatal("expected invalid base URL error")
	}
	if _, err := NewQwen(QwenConfig{BaseURL: "http://127.0.0.1", MaxTokens: -1}); err == nil {
		t.Fatal("expected negative max tokens error")
	}
	if _, err := NewQwen(QwenConfig{BaseURL: "http://127.0.0.1", MaxTokens: qwenMaxTokensLimit + 1}); err == nil {
		t.Fatal("expected max tokens limit error")
	}

	cases := []struct {
		status int
		body   string
		want   []string
	}{
		{http.StatusUnauthorized, `{"error":{"message":"bad key"}}`, []string{"401", "workspace ID and region"}},
		{http.StatusBadRequest, `{"error":{"message":"reasoning_content missing"}}`, []string{"400", "reasoning_content"}},
		{http.StatusTooManyRequests, `{"error":{"message":"too many"}}`, []string{"429", "rate limit"}},
		{http.StatusServiceUnavailable, `{"error":{"message":"busy"}}`, []string{"503", "retry later"}},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, tc.body, tc.status)
		}))
		client, err := NewQwen(QwenConfig{BaseURL: srv.URL, APIKey: "test-key", HTTPClient: srv.Client()})
		if err != nil {
			srv.Close()
			t.Fatalf("NewQwen: %v", err)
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

	noKey, err := NewQwen(QwenConfig{BaseURL: "http://127.0.0.1"})
	if err != nil {
		t.Fatalf("NewQwen no key: %v", err)
	}
	_, err = noKey.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
	if err == nil || !strings.Contains(err.Error(), "API key") || !strings.Contains(err.Error(), "ICODE_DIVE_QWEN_API_KEY") {
		t.Fatalf("expected API key error, got %v", err)
	}
}
