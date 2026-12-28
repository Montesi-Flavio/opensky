package planner

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func claudeEvent(event string, payload any) string {
	data, _ := json.Marshal(payload)
	return "event: " + event + "\ndata: " + string(data) + "\n\n"
}

func claudeMessageStart(id, model string) string {
	return claudeEvent("message_start", map[string]any{
		"type": "message_start",
		"message": map[string]any{
			"id":            id,
			"type":          "message",
			"role":          "assistant",
			"model":         model,
			"content":       []any{},
			"stop_reason":   nil,
			"stop_sequence": nil,
			"stop_details":  nil,
			"usage":         map[string]any{"input_tokens": 20, "output_tokens": 1},
		},
	})
}

func claudeThinkingEvents(index int, text, signature string) string {
	out := claudeEvent("content_block_start", map[string]any{
		"type": "content_block_start", "index": index,
		"content_block": map[string]any{"type": "thinking", "thinking": "", "signature": ""},
	})
	out += claudeEvent("content_block_delta", map[string]any{
		"type": "content_block_delta", "index": index,
		"delta": map[string]any{"type": "thinking_delta", "thinking": text},
	})
	out += claudeEvent("content_block_delta", map[string]any{
		"type": "content_block_delta", "index": index,
		"delta": map[string]any{"type": "signature_delta", "signature": signature},
	})
	out += claudeEvent("content_block_stop", map[string]any{"type": "content_block_stop", "index": index})
	return out
}

func claudeTextEvents(index int, text string) string {
	out := claudeEvent("content_block_start", map[string]any{
		"type": "content_block_start", "index": index,
		"content_block": map[string]any{"type": "text", "text": ""},
	})
	out += claudeEvent("content_block_delta", map[string]any{
		"type": "content_block_delta", "index": index,
		"delta": map[string]any{"type": "text_delta", "text": text},
	})
	out += claudeEvent("content_block_stop", map[string]any{"type": "content_block_stop", "index": index})
	return out
}

func claudeToolUseEvents(index int, id, name, args string) string {
	out := claudeEvent("content_block_start", map[string]any{
		"type": "content_block_start", "index": index,
		"content_block": map[string]any{"type": "tool_use", "id": id, "name": name, "input": map[string]any{}},
	})
	out += claudeEvent("content_block_delta", map[string]any{
		"type": "content_block_delta", "index": index,
		"delta": map[string]any{"type": "input_json_delta", "partial_json": args},
	})
	out += claudeEvent("content_block_stop", map[string]any{"type": "content_block_stop", "index": index})
	return out
}

func claudeFallbackEvent(index int) string {
	out := claudeEvent("content_block_start", map[string]any{
		"type": "content_block_start", "index": index,
		"content_block": map[string]any{
			"type": "fallback",
			"from": map[string]any{"model": "claude-opus-5-6"},
			"to":   map[string]any{"model": "claude-opus-5-5"},
		},
	})
	out += claudeEvent("content_block_stop", map[string]any{"type": "content_block_stop", "index": index})
	return out
}

func claudeStreamEnd(stopReason string, stopDetails any) string {
	out := claudeEvent("message_delta", map[string]any{
		"type": "message_delta",
		"delta": map[string]any{
			"stop_reason":   stopReason,
			"stop_sequence": nil,
			"stop_details":  stopDetails,
		},
		"usage": map[string]any{"output_tokens": 7},
	})
	out += claudeEvent("message_stop", map[string]any{"type": "message_stop"})
	return out
}

func claudeTestConfig(server *httptest.Server, key string) ClaudeConfig {
	zero := 0
	return ClaudeConfig{
		BaseURL:    server.URL,
		Model:      DefaultClaudeModel,
		APIKey:     key,
		Effort:     "high",
		MaxTokens:  2048,
		Timeout:    10 * time.Second,
		HTTPClient: server.Client(),
		MaxRetries: &zero,
	}
}

func TestClaudeCompleteMapsRequestResponseAndReplaysProviderState(t *testing.T) {
	var requests []map[string]any
	var headers []http.Header
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		var body map[string]any
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("decode request: %v", err)
		}
		requests = append(requests, body)
		headers = append(headers, r.Header.Clone())
		w.Header().Set("Content-Type", "text/event-stream")
		if len(requests) == 1 {
			_, _ = fmt.Fprint(w, claudeMessageStart("msg_1", DefaultClaudeModel))
			_, _ = fmt.Fprint(w, claudeThinkingEvents(0, "the button is visible", "sig_1"))
			_, _ = fmt.Fprint(w, claudeTextEvents(1, "clicked"))
			_, _ = fmt.Fprint(w, claudeToolUseEvents(2, "call_2", "click", `{"x":1,"y":2}`))
			_, _ = fmt.Fprint(w, claudeStreamEnd("tool_use", nil))
			return
		}
		_, _ = fmt.Fprint(w, claudeMessageStart("msg_2", DefaultClaudeModel))
		_, _ = fmt.Fprint(w, claudeTextEvents(0, "done"))
		_, _ = fmt.Fprint(w, claudeStreamEnd("end_turn", nil))
	}))
	defer srv.Close()

	client, err := NewClaude(claudeTestConfig(srv, "test-key"))
	if err != nil {
		t.Fatalf("NewClaude: %v", err)
	}
	if client.Model() != DefaultClaudeModel {
		t.Fatalf("Model() = %q", client.Model())
	}
	image := Image{ID: "f_1", MIME: "image/png", Data: []byte{0x89, 0x50, 0x4e, 0x47}}
	req := Request{
		Instructions: "system rules",
		Tools: []model.ToolDefinition{{
			Name:        "click",
			Description: "click a point",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"x": map[string]any{"type": "integer"},
					"y": map[string]any{"type": "integer"},
				},
				"required":             []string{"x", "y"},
				"additionalProperties": false,
			},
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
				Images:     []Image{image},
			},
		},
	}
	resp, err := client.Complete(context.Background(), req)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Text != "clicked" || resp.Reasoning != "the button is visible" || resp.StopReason != "tool_use" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ID != "call_2" || resp.ToolCalls[0].Name != "click" || string(resp.ToolCalls[0].Input) != `{"x":1,"y":2}` {
		t.Fatalf("unexpected tool calls: %+v input=%s", resp.ToolCalls, string(resp.ToolCalls[0].Input))
	}
	if resp.Usage.InputTokens != 20 || resp.Usage.OutputTokens != 7 {
		t.Fatalf("unexpected usage: %+v", resp.Usage)
	}

	if len(requests) != 1 {
		t.Fatalf("requests = %d", len(requests))
	}
	body := requests[0]
	if body["model"] != DefaultClaudeModel || body["max_tokens"] != float64(2048) {
		t.Fatalf("unexpected metadata: %+v", body)
	}
	if _, exists := body["temperature"]; exists {
		t.Fatalf("Claude request must not send temperature: %+v", body)
	}
	if _, exists := body["top_p"]; exists {
		t.Fatalf("Claude request must not send top_p: %+v", body)
	}
	if _, exists := body["tool_choice"]; exists {
		t.Fatalf("Claude request must not force tool_choice: %+v", body)
	}
	if got := headers[0].Get("Authorization"); got != "Bearer test-key" {
		t.Fatalf("Authorization = %q", got)
	}
	if !strings.Contains(headers[0].Get("anthropic-beta"), "server-side-fallback-2026-07-01") {
		t.Fatalf("anthropic-beta = %q", headers[0].Get("anthropic-beta"))
	}
	thinking, _ := body["thinking"].(map[string]any)
	if thinking["type"] != "adaptive" || thinking["display"] != "summarized" {
		t.Fatalf("thinking = %#v", body["thinking"])
	}
	outputConfig, _ := body["output_config"].(map[string]any)
	if outputConfig["effort"] != "high" {
		t.Fatalf("output_config = %#v", body["output_config"])
	}
	if body["fallbacks"] != "default" {
		t.Fatalf("fallbacks = %#v", body["fallbacks"])
	}
	system, _ := body["system"].([]any)
	if len(system) != 1 || system[0].(map[string]any)["text"] != "system rules" {
		t.Fatalf("system = %#v", body["system"])
	}

	tools, _ := body["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("tools = %#v", body["tools"])
	}
	tool := tools[0].(map[string]any)
	if tool["name"] != "click" || tool["description"] != "click a point" {
		t.Fatalf("tool = %#v", tool)
	}
	schema, _ := tool["input_schema"].(map[string]any)
	if schema["type"] != "object" || schema["additionalProperties"] != false {
		t.Fatalf("tool schema = %#v", schema)
	}
	required, _ := schema["required"].([]any)
	if len(required) != 2 || required[0] != "x" || required[1] != "y" {
		t.Fatalf("required = %#v", schema["required"])
	}

	messages, _ := body["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("messages = %#v", body["messages"])
	}
	userMsg := messages[0].(map[string]any)
	userContent, _ := userMsg["content"].([]any)
	if userMsg["role"] != "user" || len(userContent) != 1 || userContent[0].(map[string]any)["text"] != "click the button" {
		t.Fatalf("user message = %#v", userMsg)
	}
	assistantMsg := messages[1].(map[string]any)
	assistantContent, _ := assistantMsg["content"].([]any)
	if assistantMsg["role"] != "assistant" || len(assistantContent) != 1 {
		t.Fatalf("assistant message = %#v", assistantMsg)
	}
	toolUse := assistantContent[0].(map[string]any)
	if toolUse["type"] != "tool_use" || toolUse["id"] != "call_1" || toolUse["name"] != "observe" {
		t.Fatalf("assistant tool_use = %#v", toolUse)
	}
	toolResultMsg := messages[2].(map[string]any)
	if toolResultMsg["role"] != "user" {
		t.Fatalf("tool result message role = %#v", toolResultMsg)
	}
	toolResultContent, _ := toolResultMsg["content"].([]any)
	if len(toolResultContent) != 1 {
		t.Fatalf("tool result content = %#v", toolResultContent)
	}
	resultBlock := toolResultContent[0].(map[string]any)
	if resultBlock["type"] != "tool_result" || resultBlock["tool_use_id"] != "call_1" {
		t.Fatalf("tool_result = %#v", resultBlock)
	}
	resultParts, _ := resultBlock["content"].([]any)
	if len(resultParts) != 2 {
		t.Fatalf("tool_result content parts = %#v", resultParts)
	}
	if resultParts[0].(map[string]any)["text"] != `{"ok":true}` {
		t.Fatalf("tool_result text = %#v", resultParts[0])
	}
	imageBlock := resultParts[1].(map[string]any)
	imageSource, _ := imageBlock["source"].(map[string]any)
	if imageBlock["type"] != "image" || imageSource["type"] != "base64" || imageSource["media_type"] != "image/png" || imageSource["data"] != base64.StdEncoding.EncodeToString(image.Data) {
		t.Fatalf("tool_result image = %#v", imageBlock)
	}

	// Second request replays the assistant response with its thinking block
	// and signature intact, and carries the tool result.
	resp2, err := client.Complete(context.Background(), Request{
		Instructions: req.Instructions,
		Tools:        req.Tools,
		Messages: []Message{
			req.Messages[0],
			{Role: RoleAssistant, Text: resp.Text, Reasoning: resp.Reasoning, ToolCalls: resp.ToolCalls, ProviderState: resp.ProviderState},
			{Role: RoleTool, ToolCallID: "call_2", ToolName: "click", Text: `{"ok":true}`},
		},
	})
	if err != nil {
		t.Fatalf("second Complete: %v", err)
	}
	if resp2.Text != "done" || len(resp2.ToolCalls) != 0 {
		t.Fatalf("unexpected second response: %+v", resp2)
	}
	if len(requests) != 2 {
		t.Fatalf("requests = %d", len(requests))
	}
	second := requests[1]
	secondMessages, _ := second["messages"].([]any)
	secondAssistant := secondMessages[1].(map[string]any)
	secondContent, _ := secondAssistant["content"].([]any)
	if len(secondContent) != 3 {
		t.Fatalf("replayed assistant content = %#v", secondContent)
	}
	thinkingBlock := secondContent[0].(map[string]any)
	if thinkingBlock["type"] != "thinking" || thinkingBlock["thinking"] != "the button is visible" || thinkingBlock["signature"] != "sig_1" {
		t.Fatalf("replayed thinking block = %#v", thinkingBlock)
	}
	if secondContent[1].(map[string]any)["text"] != "clicked" {
		t.Fatalf("replayed text = %#v", secondContent[1])
	}
	replayedToolUse := secondContent[2].(map[string]any)
	if replayedToolUse["type"] != "tool_use" || replayedToolUse["id"] != "call_2" {
		t.Fatalf("replayed tool_use = %#v", replayedToolUse)
	}
	secondToolResult := secondMessages[2].(map[string]any)
	secondResultContent, _ := secondToolResult["content"].([]any)
	if len(secondResultContent) != 1 || secondResultContent[0].(map[string]any)["tool_use_id"] != "call_2" {
		t.Fatalf("second tool result = %#v", secondToolResult)
	}
	// Earlier system, tools and messages must remain byte-identical for preserved thinking.
	if string(mustJSON(second["system"])) != string(mustJSON(body["system"])) ||
		string(mustJSON(second["tools"])) != string(mustJSON(body["tools"])) {
		t.Fatal("system/tools prefix changed between requests")
	}
	// The first user message is part of the append-only prefix.
	if string(mustJSON(secondMessages[0])) != string(mustJSON(messages[0])) {
		t.Fatalf("message 0 prefix changed:\nfirst=%v\nsecond=%v", mustJSON(messages[0]), mustJSON(secondMessages[0]))
	}
}

func TestClaudeMergesToolResultsAndSynthesizesMissingResults(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, claudeMessageStart("msg_1", DefaultClaudeModel))
		_, _ = fmt.Fprint(w, claudeTextEvents(0, "ok"))
		_, _ = fmt.Fprint(w, claudeStreamEnd("end_turn", nil))
	}))
	defer srv.Close()
	client, err := NewClaude(claudeTestConfig(srv, "test-key"))
	if err != nil {
		t.Fatalf("NewClaude: %v", err)
	}
	_, err = client.Complete(context.Background(), Request{
		Messages: []Message{
			{Role: RoleUser, Text: "do two things"},
			{Role: RoleAssistant, ToolCalls: []model.ToolCall{
				{ID: "call_1", Name: "observe", Input: json.RawMessage(`{}`)},
				{ID: "call_2", Name: "click", Input: json.RawMessage(`{"x":1,"y":2}`)},
			}},
			{Role: RoleTool, ToolCallID: "call_1", ToolName: "observe", Text: `{"ok":true}`},
			{Role: RoleTool, ToolCallID: "call_2", ToolName: "click", Text: "permission denied", IsError: true},
		},
	})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	messages, _ := got["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("messages = %#v", messages)
	}
	// Two consecutive tool messages become one user message with both results.
	toolMsg := messages[2].(map[string]any)
	blocks, _ := toolMsg["content"].([]any)
	if len(blocks) != 2 {
		t.Fatalf("tool result blocks = %#v", blocks)
	}
	if blocks[0].(map[string]any)["tool_use_id"] != "call_1" || blocks[1].(map[string]any)["tool_use_id"] != "call_2" {
		t.Fatalf("tool result ids = %#v", blocks)
	}
	if blocks[1].(map[string]any)["is_error"] != true {
		t.Fatalf("second tool result should be is_error: %#v", blocks[1])
	}

	// Missing tool result gets a synthetic error result.
	got = nil
	_, err = client.Complete(context.Background(), Request{
		Messages: []Message{
			{Role: RoleUser, Text: "do two things"},
			{Role: RoleAssistant, ToolCalls: []model.ToolCall{
				{ID: "call_1", Name: "observe", Input: json.RawMessage(`{}`)},
				{ID: "call_2", Name: "click", Input: json.RawMessage(`{"x":1,"y":2}`)},
			}},
			{Role: RoleTool, ToolCallID: "call_1", ToolName: "observe", Text: `{"ok":true}`},
			{Role: RoleUser, Text: "actually stop"},
		},
	})
	if err != nil {
		t.Fatalf("Complete missing result: %v", err)
	}
	messages, _ = got["messages"].([]any)
	// user, assistant, [tool_result call_1 + synthetic call_2], actual user text
	if len(messages) != 4 {
		t.Fatalf("messages with synthetic result = %#v", messages)
	}
	syntheticMsg := messages[2].(map[string]any)
	syntheticBlocks, _ := syntheticMsg["content"].([]any)
	if len(syntheticBlocks) != 2 {
		t.Fatalf("synthetic tool result blocks = %#v", syntheticBlocks)
	}
	missing := syntheticBlocks[1].(map[string]any)
	if missing["tool_use_id"] != "call_2" || missing["is_error"] != true {
		t.Fatalf("synthetic tool result = %#v", missing)
	}
}

func TestClaudeFallbackFiltersStaleBlocksAndPreservesBoundary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, claudeMessageStart("msg_1", DefaultClaudeModel))
		_, _ = fmt.Fprint(w, claudeThinkingEvents(0, "pre-fallback thinking", "sig_pre"))
		_, _ = fmt.Fprint(w, claudeToolUseEvents(1, "call_stale", "click", `{"x":9,"y":9}`))
		_, _ = fmt.Fprint(w, claudeFallbackEvent(2))
		_, _ = fmt.Fprint(w, claudeThinkingEvents(3, "post-fallback thinking", "sig_post"))
		_, _ = fmt.Fprint(w, claudeTextEvents(4, "fallback answer"))
		_, _ = fmt.Fprint(w, claudeToolUseEvents(5, "call_live", "observe", `{}`))
		_, _ = fmt.Fprint(w, claudeStreamEnd("tool_use", nil))
	}))
	defer srv.Close()
	client, err := NewClaude(claudeTestConfig(srv, "test-key"))
	if err != nil {
		t.Fatalf("NewClaude: %v", err)
	}
	resp, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "go"}}})
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if resp.Text != "fallback answer" {
		t.Fatalf("text = %q", resp.Text)
	}
	if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].ID != "call_live" {
		t.Fatalf("stale pre-fallback tool calls must not be mapped: %+v", resp.ToolCalls)
	}
	state, ok := resp.ProviderState.(claudeProviderState)
	if !ok || state.Message.OfAssistant == nil {
		t.Fatalf("provider state = %#v", resp.ProviderState)
	}
	if len(state.Message.OfAssistant.Content) != 4 {
		t.Fatalf("filtered provider state blocks = %d: %#v", len(state.Message.OfAssistant.Content), state.Message.OfAssistant.Content)
	}
	// fallback block + post-fallback thinking + text + tool_use (pre blocks dropped)
	if state.Message.OfAssistant.Content[0].OfFallback == nil {
		t.Fatalf("fallback boundary missing: %#v", state.Message.OfAssistant.Content[0])
	}
	if state.Message.OfAssistant.Content[1].OfThinking == nil || state.Message.OfAssistant.Content[1].OfThinking.Signature != "sig_post" {
		t.Fatalf("post-fallback thinking = %#v", state.Message.OfAssistant.Content[1])
	}
}

func TestClaudeRefusalAndErrors(t *testing.T) {
	refusalServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, claudeMessageStart("msg_1", DefaultClaudeModel))
		_, _ = fmt.Fprint(w, claudeStreamEnd("refusal", map[string]any{
			"type": "refusal", "category": "cyber", "explanation": "policy",
		}))
	}))
	defer refusalServer.Close()
	client, err := NewClaude(claudeTestConfig(refusalServer, "test-key"))
	if err != nil {
		t.Fatalf("NewClaude: %v", err)
	}
	if _, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); err == nil || !strings.Contains(err.Error(), "refused") || !strings.Contains(err.Error(), "cyber") {
		t.Fatalf("expected refusal error, got %v", err)
	}

	cases := []struct {
		status int
		body   string
		want   []string
	}{
		{http.StatusBadRequest, `{"type":"error","error":{"type":"invalid_request_error","message":"bad request"}}`, []string{"400", "preserved thinking"}},
		{http.StatusUnauthorized, `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`, []string{"401", "Anthropic API key"}},
		{http.StatusForbidden, `{"type":"error","error":{"type":"permission_error","message":"denied"}}`, []string{"403", "permission"}},
		{http.StatusNotFound, `{"type":"error","error":{"type":"not_found_error","message":"missing"}}`, []string{"404", "model id"}},
		{http.StatusTooManyRequests, `{"type":"error","error":{"type":"rate_limit_error","message":"slow down"}}`, []string{"429", "rate limit"}},
		{http.StatusInternalServerError, `{"type":"error","error":{"type":"api_error","message":"oops"}}`, []string{"500", "service error"}},
		{529, `{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`, []string{"529", "overloaded"}},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, tc.body, tc.status)
		}))
		c, err := NewClaude(claudeTestConfig(srv, "secret-key"))
		if err != nil {
			srv.Close()
			t.Fatalf("NewClaude: %v", err)
		}
		_, err = c.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}})
		srv.Close()
		if err == nil {
			t.Fatalf("status %d: expected error", tc.status)
		}
		for _, want := range tc.want {
			if !strings.Contains(err.Error(), want) {
				t.Fatalf("status %d error = %q, want %q", tc.status, err, want)
			}
		}
		if strings.Contains(err.Error(), "secret-key") {
			t.Fatalf("error leaked API key: %v", err)
		}
	}
}

func TestClaudeConfigValidationAndAmbientEnvIsolation(t *testing.T) {
	if _, err := NewClaude(ClaudeConfig{BaseURL: "not a url"}); err == nil {
		t.Fatal("expected invalid base URL error")
	}
	if _, err := NewClaude(ClaudeConfig{BaseURL: "ftp://example.com"}); err == nil {
		t.Fatal("expected unsupported scheme error")
	}
	if _, err := NewClaude(ClaudeConfig{MaxTokens: -1}); err == nil {
		t.Fatal("expected negative max tokens error")
	}
	if _, err := NewClaude(ClaudeConfig{MaxTokens: claudeMaxTokensLimit + 1}); err == nil {
		t.Fatal("expected max tokens limit error")
	}
	if _, err := NewClaude(ClaudeConfig{Effort: "none"}); err == nil {
		t.Fatal("expected invalid effort error")
	}
	for raw, want := range map[string]string{"": "medium", "low": "low", "medium": "medium", "high": "high", "xhigh": "xhigh", "max": "max"} {
		got, err := normalizeClaudeEffort(raw)
		if err != nil || string(got) != want {
			t.Fatalf("normalizeClaudeEffort(%q) = %q, %v; want %q", raw, got, err, want)
		}
	}

	t.Setenv("ANTHROPIC_BASE_URL", "http://127.0.0.1:1")
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "ambient-token")
	t.Setenv("ANTHROPIC_API_KEY", "ambient-key")
	noKey, err := NewClaude(ClaudeConfig{BaseURL: "http://127.0.0.1:1"})
	if err != nil {
		t.Fatalf("NewClaude no key: %v", err)
	}
	if _, err := noKey.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); err == nil || !strings.Contains(err.Error(), "API key") || !strings.Contains(err.Error(), "ICODE_DIVE_CLAUDE_API_KEY") {
		t.Fatalf("expected explicit API key error without using ambient credentials, got %v", err)
	}

	var gotKey, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, claudeMessageStart("msg_1", DefaultClaudeModel))
		_, _ = fmt.Fprint(w, claudeTextEvents(0, "ok"))
		_, _ = fmt.Fprint(w, claudeStreamEnd("end_turn", nil))
	}))
	defer srv.Close()
	client, err := NewClaude(claudeTestConfig(srv, "explicit-key"))
	if err != nil {
		t.Fatalf("NewClaude: %v", err)
	}
	if _, err := client.Complete(context.Background(), Request{Messages: []Message{{Role: RoleUser, Text: "hi"}}}); err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if gotKey != "Bearer explicit-key" || gotPath != "/v1/messages" {
		t.Fatalf("request used key/path %q %q; ambient env must be ignored", gotKey, gotPath)
	}
}
