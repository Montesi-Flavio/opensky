package anthropic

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

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func writeSSEEvents(w io.Writer, events ...string) {
	for _, event := range events {
		fmt.Fprintf(w, "data: %s\n\n", event)
	}
}

func TestStreamTextToolsImagesAndThinking(t *testing.T) {
	imagePath := filepath.Join(t.TempDir(), "frame.jpg")
	imageBytes := []byte("fake-jpeg-bytes")
	if err := os.WriteFile(imagePath, imageBytes, 0o644); err != nil {
		t.Fatalf("write image: %v", err)
	}

	var captured struct {
		Method  string
		Path    string
		Headers http.Header
		Body    apiRequest
		Raw     map[string]any
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		captured.Method = r.Method
		captured.Path = r.URL.Path
		captured.Headers = r.Header.Clone()
		_ = json.Unmarshal(body, &captured.Body)
		_ = json.Unmarshal(body, &captured.Raw)
		w.Header().Set("Content-Type", "text/event-stream")
		writeSSEEvents(w,
			`{"type":"message_start","message":{"id":"m1","role":"assistant","content":[]}}`,
			`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"secret reasoning"}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig"}}`,
			`{"type":"content_block_stop","index":0}`,
			`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_1","name":"click","input":{}}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"x\":500,"}}`,
			`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"\"y\":300}"}}`,
			`{"type":"content_block_stop","index":1}`,
			`{"type":"content_block_start","index":2,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":2,"delta":{"type":"text_delta","text":"Done"}}`,
			`{"type":"content_block_stop","index":2}`,
			`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
			`{"type":"message_stop"}`,
		)
	}))
	defer server.Close()

	client, err := New(Config{
		BaseURL:   server.URL + "/anthropic",
		APIKey:    "secret-key",
		Model:     "deepseek-flash[1m]",
		MaxTokens: 1234,
	})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}

	okFalse := false
	req := model.ModelRequest{
		Messages: []model.Message{
			model.TextMessage(model.RoleSystem, "You are helpful."),
			{
				Role: model.RoleUser,
				Parts: []model.ContentPart{
					{Type: "text", Text: "What is on screen?"},
					{Type: "image", FrameID: "f_1", Path: imagePath, MimeType: "image/jpeg"},
				},
			},
			model.AssistantToolCallsMessage([]model.ToolCall{{
				ID:    "call_prev",
				Name:  "observe",
				Input: json.RawMessage(`{"region":"full"}`),
			}}),
			model.ToolResultMessage("call_prev", "observe", "frame f_1", true),
			{ // second consecutive tool message must merge into the same user turn
				Role: model.RoleTool,
				Parts: []model.ContentPart{{
					Type:       "tool_result",
					ToolCallID: "call_prev2",
					OK:         &okFalse,
					Text:       "failed output",
				}},
			},
		},
		Tools: []model.ToolDefinition{{
			Name:        "click",
			Description: "Click somewhere",
			InputSchema: map[string]any{"type": "object"},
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

	if captured.Method != http.MethodPost || captured.Path != "/anthropic/v1/messages" {
		t.Fatalf("request = %s %s", captured.Method, captured.Path)
	}
	if got := captured.Headers.Get("x-api-key"); got != "secret-key" {
		t.Fatalf("x-api-key = %q", got)
	}
	if got := captured.Headers.Get("anthropic-version"); got != defaultVersion {
		t.Fatalf("anthropic-version = %q", got)
	}
	if got := captured.Headers.Get("Authorization"); got != "" {
		t.Fatalf("unexpected Authorization header %q", got)
	}
	if captured.Body.Model != "deepseek-flash[1m]" || captured.Body.MaxTokens != 1234 || !captured.Body.Stream {
		t.Fatalf("unexpected body fields: %+v", captured.Body)
	}
	if captured.Body.System != "You are helpful." {
		t.Fatalf("system = %q", captured.Body.System)
	}
	if len(captured.Body.Messages) != 3 {
		t.Fatalf("messages len = %d, want 3: %+v", len(captured.Body.Messages), captured.Body.Messages)
	}
	if captured.Body.Messages[0].Role != "user" || len(captured.Body.Messages[0].Content) != 2 {
		t.Fatalf("user content = %+v", captured.Body.Messages[0])
	}
	imageBlock := captured.Body.Messages[0].Content[1].(map[string]any)
	source := imageBlock["source"].(map[string]any)
	if source["type"] != "base64" || source["media_type"] != "image/jpeg" ||
		source["data"] != base64.StdEncoding.EncodeToString(imageBytes) {
		t.Fatalf("image source = %#v", source)
	}
	assistant := captured.Body.Messages[1]
	if assistant.Role != "assistant" || len(assistant.Content) != 1 {
		t.Fatalf("assistant content = %+v", assistant)
	}
	toolUse := assistant.Content[0].(map[string]any)
	if toolUse["type"] != "tool_use" || toolUse["id"] != "call_prev" || toolUse["name"] != "observe" {
		t.Fatalf("tool_use block = %#v", toolUse)
	}
	if input, ok := toolUse["input"].(map[string]any); !ok || input["region"] != "full" {
		t.Fatalf("tool_use input = %#v", toolUse["input"])
	}
	toolTurn := captured.Body.Messages[2]
	if toolTurn.Role != "user" || len(toolTurn.Content) != 2 {
		t.Fatalf("merged tool results = %+v", toolTurn)
	}
	firstResult := toolTurn.Content[0].(map[string]any)
	if firstResult["type"] != "tool_result" || firstResult["tool_use_id"] != "call_prev" ||
		firstResult["content"] != "frame f_1" || firstResult["is_error"] != nil {
		t.Fatalf("first tool_result = %#v", firstResult)
	}
	secondResult := toolTurn.Content[1].(map[string]any)
	if secondResult["tool_use_id"] != "call_prev2" || secondResult["content"] != "failed output" || secondResult["is_error"] != true {
		t.Fatalf("second tool_result = %#v", secondResult)
	}
	if len(captured.Body.Tools) != 1 || captured.Body.Tools[0].Name != "click" {
		t.Fatalf("tools = %+v", captured.Body.Tools)
	}

	if resp.Text != "Done" || resp.FinishReason != "tool_calls" {
		t.Fatalf("response = %+v", resp)
	}
	if len(resp.ToolCalls) != 1 {
		t.Fatalf("tool calls = %+v", resp.ToolCalls)
	}
	call := resp.ToolCalls[0]
	if call.ID != "toolu_1" || call.Name != "click" || string(call.Input) != `{"x":500,"y":300}` {
		t.Fatalf("tool call = %+v input=%s", call, call.Input)
	}
	foundText := false
	foundFinish := false
	for _, ev := range events {
		if ev.Type == "text_delta" && ev.Text == "Done" {
			foundText = true
		}
		if ev.Type == "finish" && ev.FinishReason == "tool_calls" {
			foundFinish = true
		}
		if strings.Contains(ev.Text, "secret reasoning") {
			t.Fatalf("thinking leaked into events: %+v", eventSummary(events))
		}
	}
	if !foundText || !foundFinish {
		t.Fatalf("events = %+v", events)
	}
}

type eventSummary []model.ModelEvent

func (e eventSummary) String() string {
	data, _ := json.Marshal(e)
	return string(data)
}

func TestStreamBearerAuthAndEndpointWithV1(t *testing.T) {
	var gotPath, gotAuth, gotKey string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotKey = r.Header.Get("x-api-key")
		writeSSEEvents(w,
			`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
			`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"hi"}}`,
			`{"type":"message_delta","delta":{"stop_reason":"end_turn"}}`,
		)
	}))
	defer server.Close()
	client, err := New(Config{
		BaseURL:    server.URL + "/v1",
		APIKey:     "token-123",
		Model:      "model-x",
		AuthScheme: "bearer",
		Version:    "2024-01-01",
	})
	if err != nil {
		t.Fatalf("New(): %v", err)
	}
	resp, err := client.Stream(context.Background(), model.ModelRequest{
		Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")},
	}, nil)
	if err != nil {
		t.Fatalf("Stream(): %v", err)
	}
	if gotPath != "/v1/messages" || gotAuth != "Bearer token-123" || gotKey != "" {
		t.Fatalf("request path=%q auth=%q key=%q", gotPath, gotAuth, gotKey)
	}
	if resp.Text != "hi" || resp.FinishReason != "stop" {
		t.Fatalf("response = %+v", resp)
	}
}

func TestStreamErrors(t *testing.T) {
	t.Run("stream error event", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeSSEEvents(w, `{"type":"error","error":{"type":"overloaded_error","message":"try later"}}`)
		}))
		defer server.Close()
		client, _ := New(Config{BaseURL: server.URL, Model: "m"})
		_, err := client.Stream(context.Background(), model.ModelRequest{Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")}}, nil)
		if err == nil || !strings.Contains(err.Error(), "overloaded_error") || !strings.Contains(err.Error(), "try later") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("http error", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`)
		}))
		defer server.Close()
		client, _ := New(Config{BaseURL: server.URL, Model: "m", APIKey: "super-secret"})
		_, err := client.Stream(context.Background(), model.ModelRequest{Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")}}, nil)
		if err == nil || !strings.Contains(err.Error(), "status 401") || !strings.Contains(err.Error(), "bad key") {
			t.Fatalf("err = %v", err)
		}
		if strings.Contains(err.Error(), "super-secret") {
			t.Fatalf("error leaked api key: %v", err)
		}
	})
	t.Run("invalid tool json", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			writeSSEEvents(w,
				`{"type":"content_block_start","index":0,"content_block":{"type":"tool_use","id":"t1","name":"click","input":{}}}`,
				`{"type":"content_block_delta","index":0,"delta":{"type":"input_json_delta","partial_json":"{bad"}}`,
				`{"type":"message_delta","delta":{"stop_reason":"tool_use"}}`,
			)
		}))
		defer server.Close()
		client, _ := New(Config{BaseURL: server.URL, Model: "m"})
		_, err := client.Stream(context.Background(), model.ModelRequest{Messages: []model.Message{model.TextMessage(model.RoleUser, "hi")}}, nil)
		if err == nil || !strings.Contains(err.Error(), "invalid input") {
			t.Fatalf("err = %v", err)
		}
	})
}

func TestNewValidation(t *testing.T) {
	if _, err := New(Config{}); err == nil {
		t.Fatal("expected base URL error")
	}
	if _, err := New(Config{BaseURL: "http://127.0.0.1:1"}); err == nil {
		t.Fatal("expected model error")
	}
	if _, err := New(Config{BaseURL: "http://127.0.0.1:1", Model: "m", AuthScheme: "bogus"}); err == nil {
		t.Fatal("expected auth scheme error")
	}
}

func TestCheckModelsAndFallbackProbe(t *testing.T) {
	t.Run("models endpoint with vision", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/anthropic/v1/models" {
				t.Errorf("path = %s", r.URL.Path)
			}
			_, _ = io.WriteString(w, `{"data":[{"id":"deepseek-flash[1m]","input_modalities":["text","image"]}]}`)
		}))
		defer server.Close()
		client, _ := New(Config{BaseURL: server.URL + "/anthropic", Model: "deepseek-flash[1m]", APIKey: "k"})
		res := client.Check(context.Background())
		if !res.OK || !res.Available || res.Vision == nil || !*res.Vision {
			t.Fatalf("check = %+v", res)
		}
		if res.Provider != "anthropic-compatible" || res.Model != "deepseek-flash[1m]" {
			t.Fatalf("check fields = %+v", res)
		}
	})

	t.Run("404 falls back to minimal messages probe", func(t *testing.T) {
		var probed bool
		var probeBody map[string]any
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/anthropic/v1/models":
				w.WriteHeader(http.StatusNotFound)
				_, _ = io.WriteString(w, `{"error":{"type":"not_found_error","message":"Not Found"}}`)
			case "/anthropic/v1/messages":
				probed = true
				raw, _ := io.ReadAll(r.Body)
				_ = json.Unmarshal(raw, &probeBody)
				if got := r.Header.Get("Authorization"); got != "Bearer secret" {
					t.Errorf("Authorization = %q", got)
				}
				_, _ = io.WriteString(w, `{"type":"message","content":[{"type":"text","text":"pong"}]}`)
			default:
				t.Errorf("unexpected path %s", r.URL.Path)
			}
		}))
		defer server.Close()
		client, _ := New(Config{
			BaseURL:    server.URL + "/anthropic",
			Model:      "deepseek-flash[1m]",
			APIKey:     "secret",
			AuthScheme: "bearer",
		})
		res := client.Check(context.Background())
		if !res.OK || !res.Available || res.Vision != nil {
			t.Fatalf("check = %+v", res)
		}
		if !probed || probeBody["model"] != "deepseek-flash[1m]" {
			t.Fatalf("probe body = %#v probed=%v", probeBody, probed)
		}
		if stream, ok := probeBody["stream"]; ok && stream != false {
			t.Fatalf("probe should be non-streaming: %#v", probeBody)
		}
		if res.Detail == "" || !strings.Contains(res.Detail, "probe") {
			t.Fatalf("detail = %q", res.Detail)
		}
	})

	t.Run("missing model", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = io.WriteString(w, `{"data":[{"id":"other-model"}]}`)
		}))
		defer server.Close()
		client, _ := New(Config{BaseURL: server.URL, Model: "wanted"})
		res := client.Check(context.Background())
		if !res.OK || res.Available || res.Detail == "" {
			t.Fatalf("check = %+v", res)
		}
	})

	t.Run("unauthorized", func(t *testing.T) {
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = io.WriteString(w, `{"error":{"type":"authentication_error","message":"bad key"}}`)
		}))
		defer server.Close()
		client, _ := New(Config{BaseURL: server.URL, Model: "m", APIKey: "super-secret"})
		res := client.Check(context.Background())
		if res.OK || res.Available || !strings.Contains(res.Detail, "401") {
			t.Fatalf("check = %+v", res)
		}
		if strings.Contains(res.Detail, "super-secret") {
			t.Fatalf("detail leaked key: %+v", res)
		}
	})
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
		client, _ := New(Config{BaseURL: server.URL, Model: "m"})
		return client.Stream(context.Background(), req, nil)
	}
	text := `data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}` + "\n\n" +
		`data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"I will click"}}` + "\n\n"
	t.Run("cut off mid-reply is an error", func(t *testing.T) {
		_, err := stream(t, "text/event-stream", text)
		if err == nil || !strings.Contains(err.Error(), "ended before completion") {
			t.Fatalf("err = %v, want an 'ended before completion' error", err)
		}
	})
	t.Run("200 with a JSON body instead of events is an error", func(t *testing.T) {
		_, err := stream(t, "application/json", `{"type":"error","error":{"type":"authentication_error","message":"bad key"}}`)
		if err == nil || !strings.Contains(err.Error(), "ended before completion") {
			t.Fatalf("err = %v, want an 'ended before completion' error", err)
		}
	})
	t.Run("stop_reason without message_stop is complete", func(t *testing.T) {
		body := text + `data: {"type":"message_delta","delta":{"stop_reason":"end_turn"}}` + "\n\n"
		resp, err := stream(t, "text/event-stream", body)
		if err != nil || resp.Text != "I will click" {
			t.Fatalf("resp = %+v, err = %v", resp, err)
		}
	})
	t.Run("message_stop without stop_reason is complete", func(t *testing.T) {
		resp, err := stream(t, "text/event-stream", text+`data: {"type":"message_stop"}`+"\n\n")
		if err != nil || resp.Text != "I will click" {
			t.Fatalf("resp = %+v, err = %v", resp, err)
		}
	})
}
