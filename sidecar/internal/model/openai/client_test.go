package openai

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

type capturedHTTPRequest struct {
	Method      string
	Path        string
	Auth        string
	ContentType string
	Body        []byte
}

func newTestClient(t *testing.T, baseURL, apiKey string) *Client {
	t.Helper()
	client, err := New(Config{
		BaseURL: baseURL,
		APIKey:  apiKey,
		Model:   "test-model",
	})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	return client
}

func writeSSEChunk(w io.Writer, payload any) {
	data, err := json.Marshal(payload)
	if err != nil {
		panic(err)
	}
	fmt.Fprintf(w, "data: %s\n\n", data)
}

func sseChoice(index int, delta map[string]any, finishReason any) map[string]any {
	choice := map[string]any{
		"index": index,
		"delta": delta,
	}
	if finishReason != nil {
		choice["finish_reason"] = finishReason
	} else {
		choice["finish_reason"] = nil
	}
	return map[string]any{"choices": []any{choice}}
}

func TestStreamTextToolCallsAndImageRequest(t *testing.T) {
	framePath := filepath.Join(t.TempDir(), "f_1.jpg")
	frameBytes := []byte("fake-jpeg-frame-bytes")
	if err := os.WriteFile(framePath, frameBytes, 0o644); err != nil {
		t.Fatalf("write frame fixture: %v", err)
	}

	capturedCh := make(chan capturedHTTPRequest, 1)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		capturedCh <- capturedHTTPRequest{
			Method:      r.Method,
			Path:        r.URL.Path,
			Auth:        r.Header.Get("Authorization"),
			ContentType: r.Header.Get("Content-Type"),
			Body:        body,
		}

		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		flush := func() {
			if flusher != nil {
				flusher.Flush()
			}
		}

		writeSSEChunk(w, sseChoice(0, map[string]any{"content": "Look"}, nil))
		flush()
		writeSSEChunk(w, sseChoice(0, map[string]any{"content": "ing"}, nil))
		flush()
		writeSSEChunk(w, sseChoice(0, map[string]any{
			"tool_calls": []any{
				map[string]any{
					"index": 0,
					"id":    "call_1",
					"type":  "function",
					"function": map[string]any{
						"name":      "click",
						"arguments": `{"x":`,
					},
				},
				map[string]any{
					"index": 1,
					"id":    "call_2",
					"type":  "function",
					"function": map[string]any{
						"name":      "press",
						"arguments": `{"keys":[`,
					},
				},
			},
		}, nil))
		flush()
		writeSSEChunk(w, sseChoice(0, map[string]any{
			"tool_calls": []any{
				map[string]any{
					"index": 0,
					"function": map[string]any{
						"arguments": `500,"y":300}`,
					},
				},
				map[string]any{
					"index": 1,
					"function": map[string]any{
						"arguments": `"enter"]}`,
					},
				},
			},
		}, nil))
		flush()
		writeSSEChunk(w, sseChoice(0, map[string]any{}, "tool_calls"))
		fmt.Fprint(w, "data: [DONE]\n\n")
		flush()
	}))
	defer server.Close()

	client := newTestClient(t, server.URL+"/v1", "test-key")
	messages := []model.Message{
		model.TextMessage(model.RoleSystem, "You are a computer-use agent."),
		model.TextMessage(model.RoleUser, "Click the button"),
		model.AssistantToolCallsMessage([]model.ToolCall{{
			ID:    "call_0",
			Name:  "observe",
			Input: json.RawMessage(`{}`),
		}}),
		model.ToolResultMessage("call_0", "observe", "Captured frame f_1", true),
		{
			Role: model.RoleUser,
			Parts: []model.ContentPart{
				{Type: "text", Text: "Current observation: frame f_1"},
				model.ImagePart("f_1", framePath, "image/jpeg"),
			},
		},
	}
	req := model.ModelRequest{
		Messages: messages,
		Tools: []model.ToolDefinition{{
			Name:        "observe",
			Description: "Observe screen",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		}},
	}

	var events []model.ModelEvent
	resp, err := client.Stream(context.Background(), req, func(ev model.ModelEvent) error {
		events = append(events, ev)
		return nil
	})
	if err != nil {
		t.Fatalf("Stream(): %v", err)
	}

	if resp.Text != "Looking" {
		t.Fatalf("response text = %q, want %q", resp.Text, "Looking")
	}
	if resp.FinishReason != "tool_calls" {
		t.Fatalf("finish reason = %q, want tool_calls", resp.FinishReason)
	}
	if len(resp.ToolCalls) != 2 {
		t.Fatalf("got %d tool calls, want 2: %+v", len(resp.ToolCalls), resp.ToolCalls)
	}
	if resp.ToolCalls[0].ID != "call_1" || resp.ToolCalls[0].Name != "click" {
		t.Fatalf("unexpected tool call 0: %+v", resp.ToolCalls[0])
	}
	var clickInput struct {
		X int `json:"x"`
		Y int `json:"y"`
	}
	if err := json.Unmarshal(resp.ToolCalls[0].Input, &clickInput); err != nil {
		t.Fatalf("unmarshal click input: %v", err)
	}
	if clickInput.X != 500 || clickInput.Y != 300 {
		t.Fatalf("unexpected click input: %+v", clickInput)
	}
	if resp.ToolCalls[1].ID != "call_2" || resp.ToolCalls[1].Name != "press" {
		t.Fatalf("unexpected tool call 1: %+v", resp.ToolCalls[1])
	}
	var pressInput struct {
		Keys []string `json:"keys"`
	}
	if err := json.Unmarshal(resp.ToolCalls[1].Input, &pressInput); err != nil {
		t.Fatalf("unmarshal press input: %v", err)
	}
	if len(pressInput.Keys) != 1 || pressInput.Keys[0] != "enter" {
		t.Fatalf("unexpected press input: %+v", pressInput)
	}

	if len(events) != 3 {
		t.Fatalf("got %d stream events, want 3: %+v", len(events), events)
	}
	if events[0].Type != "text_delta" || events[0].Text != "Look" {
		t.Fatalf("unexpected event 0: %+v", events[0])
	}
	if events[1].Type != "text_delta" || events[1].Text != "ing" {
		t.Fatalf("unexpected event 1: %+v", events[1])
	}
	if events[2].Type != "finish" || events[2].FinishReason != "tool_calls" {
		t.Fatalf("unexpected event 2: %+v", events[2])
	}

	captured := <-capturedCh
	if captured.Method != http.MethodPost || captured.Path != "/v1/chat/completions" {
		t.Fatalf("unexpected request %s %s", captured.Method, captured.Path)
	}
	if captured.Auth != "Bearer test-key" {
		t.Fatalf("unexpected Authorization header: %q", captured.Auth)
	}
	if captured.ContentType != "application/json" {
		t.Fatalf("unexpected Content-Type: %q", captured.ContentType)
	}

	var body map[string]any
	if err := json.Unmarshal(captured.Body, &body); err != nil {
		t.Fatalf("unmarshal captured request: %v", err)
	}
	if body["model"] != "test-model" || body["stream"] != true {
		t.Fatalf("unexpected request headers: %#v", body)
	}

	tools, ok := body["tools"].([]any)
	if !ok || len(tools) != 1 {
		t.Fatalf("unexpected tools payload: %#v", body["tools"])
	}
	tool := tools[0].(map[string]any)
	if tool["type"] != "function" {
		t.Fatalf("unexpected tool type: %#v", tool)
	}
	fn := tool["function"].(map[string]any)
	if fn["name"] != "observe" || fn["description"] != "Observe screen" {
		t.Fatalf("unexpected tool function: %#v", fn)
	}
	if _, ok := fn["parameters"].(map[string]any); !ok {
		t.Fatalf("missing tool parameters: %#v", fn["parameters"])
	}

	rawMessages, ok := body["messages"].([]any)
	if !ok || len(rawMessages) != 5 {
		t.Fatalf("got messages %#v, want 5", body["messages"])
	}
	system := rawMessages[0].(map[string]any)
	if system["role"] != "system" || system["content"] != "You are a computer-use agent." {
		t.Fatalf("unexpected system message: %#v", system)
	}
	assistant := rawMessages[2].(map[string]any)
	if assistant["role"] != "assistant" || assistant["content"] != nil {
		t.Fatalf("unexpected assistant message: %#v", assistant)
	}
	assistantCalls := assistant["tool_calls"].([]any)
	if len(assistantCalls) != 1 {
		t.Fatalf("unexpected assistant tool_calls: %#v", assistantCalls)
	}
	assistantCall := assistantCalls[0].(map[string]any)
	if assistantCall["id"] != "call_0" || assistantCall["type"] != "function" {
		t.Fatalf("unexpected assistant tool call: %#v", assistantCall)
	}
	assistantFn := assistantCall["function"].(map[string]any)
	if assistantFn["name"] != "observe" || assistantFn["arguments"] != "{}" {
		t.Fatalf("unexpected assistant tool function: %#v", assistantFn)
	}
	toolMsg := rawMessages[3].(map[string]any)
	if toolMsg["role"] != "tool" || toolMsg["tool_call_id"] != "call_0" || toolMsg["content"] != "Captured frame f_1" {
		t.Fatalf("unexpected tool message: %#v", toolMsg)
	}
	observation := rawMessages[4].(map[string]any)
	if observation["role"] != "user" {
		t.Fatalf("unexpected observation role: %#v", observation)
	}
	observationParts, ok := observation["content"].([]any)
	if !ok || len(observationParts) != 2 {
		t.Fatalf("unexpected observation content: %#v", observation["content"])
	}
	textPart := observationParts[0].(map[string]any)
	if textPart["type"] != "text" || textPart["text"] != "Current observation: frame f_1" {
		t.Fatalf("unexpected text part: %#v", textPart)
	}
	imagePart := observationParts[1].(map[string]any)
	if imagePart["type"] != "image_url" {
		t.Fatalf("unexpected image part: %#v", imagePart)
	}
	imageURL := imagePart["image_url"].(map[string]any)
	wantURL := "data:image/jpeg;base64," + base64.StdEncoding.EncodeToString(frameBytes)
	if imageURL["url"] != wantURL {
		t.Fatalf("unexpected image data URL: %#v", imageURL["url"])
	}
}

func TestStreamHTTPAndProtocolErrors(t *testing.T) {
	t.Run("http error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, `{"error":{"type":"server_error","message":"bad upstream"}}`)
		}))
		defer server.Close()

		client := newTestClient(t, server.URL, "secret-key")
		_, err := client.Stream(context.Background(), model.ModelRequest{
			Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")},
		}, nil)
		if err == nil {
			t.Fatal("expected HTTP error")
		}
		if !strings.Contains(err.Error(), "status 500") || !strings.Contains(err.Error(), "server_error: bad upstream") {
			t.Fatalf("unexpected error: %v", err)
		}
		if strings.Contains(err.Error(), "secret-key") {
			t.Fatalf("error leaked API key: %v", err)
		}
	})

	t.Run("stream error chunk", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			writeSSEChunk(w, map[string]any{
				"error": map[string]any{"type": "rate_limit", "message": "too many requests"},
			})
		}))
		defer server.Close()

		client := newTestClient(t, server.URL, "")
		_, err := client.Stream(context.Background(), model.ModelRequest{
			Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")},
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "stream error: rate_limit: too many requests") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("invalid tool arguments", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			writeSSEChunk(w, sseChoice(0, map[string]any{
				"tool_calls": []any{map[string]any{
					"index": 0,
					"id":    "call_1",
					"type":  "function",
					"function": map[string]any{
						"name":      "click",
						"arguments": `not-json`,
					},
				}},
			}, nil))
			writeSSEChunk(w, sseChoice(0, map[string]any{}, "tool_calls"))
			fmt.Fprint(w, "data: [DONE]\n\n")
		}))
		defer server.Close()

		client := newTestClient(t, server.URL, "")
		_, err := client.Stream(context.Background(), model.ModelRequest{
			Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")},
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "invalid arguments for tool") {
			t.Fatalf("unexpected error: %v", err)
		}
	})

	t.Run("missing image file", func(t *testing.T) {
		requests := 0
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			requests++
		}))
		defer server.Close()

		client := newTestClient(t, server.URL, "")
		_, err := client.Stream(context.Background(), model.ModelRequest{
			Messages: []model.Message{{
				Role: model.RoleUser,
				Parts: []model.ContentPart{
					{Type: "text", Text: "look"},
					model.ImagePart("f_missing", filepath.Join(t.TempDir(), "missing.jpg"), "image/jpeg"),
				},
			}},
		}, nil)
		if err == nil || !strings.Contains(err.Error(), "read image") {
			t.Fatalf("unexpected error: %v", err)
		}
		if requests != 0 {
			t.Fatalf("HTTP requests = %d, want 0", requests)
		}
	})
}

func TestStreamContextCancel(t *testing.T) {
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		flusher, _ := w.(http.Flusher)
		writeSSEChunk(w, sseChoice(0, map[string]any{"content": "partial"}, nil))
		if flusher != nil {
			flusher.Flush()
		}
		close(started)
		<-r.Context().Done()
	}))
	defer server.Close()

	client := newTestClient(t, server.URL, "")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	errCh := make(chan error, 1)
	go func() {
		_, err := client.Stream(ctx, model.ModelRequest{
			Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")},
		}, nil)
		errCh <- err
	}()

	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("server did not start streaming")
	}
	cancel()

	select {
	case err := <-errCh:
		if err == nil {
			t.Fatal("expected cancellation error")
		}
		if !strings.Contains(err.Error(), "context canceled") {
			t.Fatalf("unexpected cancellation error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("Stream did not return after context cancel")
	}
}

func TestNewValidationAndOptionalAuth(t *testing.T) {
	if _, err := New(Config{BaseURL: "", Model: "m"}); err == nil {
		t.Fatal("expected error for missing base URL")
	}
	if _, err := New(Config{BaseURL: "http://example.com", Model: ""}); err == nil {
		t.Fatal("expected error for missing model")
	}

	var authHeader string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		authHeader = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSEChunk(w, sseChoice(0, map[string]any{"content": "ok"}, nil))
		writeSSEChunk(w, sseChoice(0, map[string]any{}, "stop"))
		fmt.Fprint(w, "data: [DONE]\n\n")
	}))
	defer server.Close()

	client := newTestClient(t, server.URL+"/chat/completions", "")
	resp, err := client.Stream(context.Background(), model.ModelRequest{
		Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")},
	}, nil)
	if err != nil {
		t.Fatalf("Stream(): %v", err)
	}
	if resp.Text != "ok" || resp.FinishReason != "stop" {
		t.Fatalf("unexpected response: %+v", resp)
	}
	if authHeader != "" {
		t.Fatalf("expected no Authorization header, got %q", authHeader)
	}
}

func TestStreamEndedBeforeCompletion(t *testing.T) {
	req := model.ModelRequest{Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")}}
	stream := func(t *testing.T, contentType, body string) (model.ModelResponse, error) {
		t.Helper()
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", contentType)
			_, _ = io.WriteString(w, body)
		}))
		defer server.Close()
		return newTestClient(t, server.URL, "").Stream(context.Background(), req, nil)
	}
	chunk := `data: {"choices":[{"index":0,"delta":{"content":"I will click"},"finish_reason":null}]}` + "\n\n"
	t.Run("cut off mid-reply is an error", func(t *testing.T) {
		_, err := stream(t, "text/event-stream", chunk)
		if err == nil || !strings.Contains(err.Error(), "ended before completion") {
			t.Fatalf("err = %v, want an 'ended before completion' error", err)
		}
	})
	t.Run("200 with a JSON body instead of events is an error", func(t *testing.T) {
		_, err := stream(t, "application/json", `{"error":{"message":"invalid api key"}}`)
		if err == nil || !strings.Contains(err.Error(), "ended before completion") {
			t.Fatalf("err = %v, want an 'ended before completion' error", err)
		}
	})
	t.Run("finish_reason without [DONE] is complete", func(t *testing.T) {
		body := chunk + `data: {"choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}` + "\n\n"
		resp, err := stream(t, "text/event-stream", body)
		if err != nil || resp.Text != "I will click" || resp.FinishReason != "stop" {
			t.Fatalf("resp = %+v, err = %v", resp, err)
		}
	})
	t.Run("[DONE] without finish_reason is complete", func(t *testing.T) {
		resp, err := stream(t, "text/event-stream", chunk+"data: [DONE]\n\n")
		if err != nil || resp.Text != "I will click" {
			t.Fatalf("resp = %+v, err = %v", resp, err)
		}
	})
}

func TestStreamRepeatedToolNameInDeltas(t *testing.T) {
	req := model.ModelRequest{Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")}}
	cases := []struct {
		name  string
		parts []string
		want  string
	}{
		{name: "name resent on every delta", parts: []string{"click", "click"}, want: "click"},
		{name: "name split across deltas", parts: []string{"cli", "ck"}, want: "click"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "text/event-stream")
				writeSSEChunk(w, sseChoice(0, map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "id": "call_1", "type": "function",
					"function": map[string]any{"name": tc.parts[0], "arguments": `{"x":1,`},
				}}}, nil))
				writeSSEChunk(w, sseChoice(0, map[string]any{"tool_calls": []any{map[string]any{
					"index": 0, "function": map[string]any{"name": tc.parts[1], "arguments": `"y":2}`},
				}}}, "tool_calls"))
				_, _ = io.WriteString(w, "data: [DONE]\n\n")
			}))
			defer server.Close()
			resp, err := newTestClient(t, server.URL, "").Stream(context.Background(), req, nil)
			if err != nil {
				t.Fatalf("Stream(): %v", err)
			}
			if len(resp.ToolCalls) != 1 || resp.ToolCalls[0].Name != tc.want {
				t.Fatalf("tool calls = %+v, want one named %q", resp.ToolCalls, tc.want)
			}
		})
	}
}
