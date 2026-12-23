package providers

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func TestQwenEndpoint(t *testing.T) {
	cases := []struct {
		name    string
		cfg     live.Config
		want    string
		wantErr bool
	}{
		{
			name: "beijing default",
			cfg:  live.Config{APIKey: "k", WorkspaceID: "ws-1", Model: "qwen3.8-omni-flash-realtime"},
			want: "wss://ws-1.cn-beijing.maas.aliyuncs.com/api-ws/v1/realtime?model=qwen3.8-omni-flash-realtime",
		},
		{
			name: "singapore",
			cfg:  live.Config{APIKey: "k", WorkspaceID: "ws-1", Region: "cn-singapore", Model: "qwen3.5-omni-plus-realtime"},
			want: "wss://ws-1.ap-southeast-1.maas.aliyuncs.com/api-ws/v1/realtime?model=qwen3.5-omni-plus-realtime",
		},
		{
			name: "base url override",
			cfg:  live.Config{APIKey: "k", BaseURL: "ws://127.0.0.1:1234/api-ws/v1/realtime", Model: "qwen3.8-omni-flash-realtime"},
			want: "ws://127.0.0.1:1234/api-ws/v1/realtime?model=qwen3.8-omni-flash-realtime",
		},
		{name: "missing key", cfg: live.Config{WorkspaceID: "ws-1"}, wantErr: true},
		{name: "missing workspace", cfg: live.Config{APIKey: "k"}, wantErr: true},
		{name: "bad workspace", cfg: live.Config{APIKey: "k", WorkspaceID: "bad/ws"}, wantErr: true},
		{name: "bad region", cfg: live.Config{APIKey: "k", WorkspaceID: "ws-1", Region: "mars"}, wantErr: true},
		{name: "bad model", cfg: live.Config{APIKey: "k", WorkspaceID: "ws-1", Model: "bad model"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := qwenEndpoint(tc.cfg)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("qwenEndpoint: %v", err)
			}
			if got != tc.want {
				t.Fatalf("qwenEndpoint = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestQwenSessionUpdateVADModes(t *testing.T) {
	cases := []struct {
		mode      string
		wantType  string
		wantNil   bool
		threshold any
	}{
		{mode: "", wantType: "semantic_vad"},
		{mode: "semantic", wantType: "semantic_vad"},
		{mode: "server", wantType: "server_vad", threshold: qwenServerVADThreshold},
		{mode: "manual", wantNil: true},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			update := qwenSessionUpdate(live.Config{VADMode: tc.mode})
			session, _ := update["session"].(map[string]any)
			turn, hasTurn := session["turn_detection"]
			if tc.wantNil {
				if hasTurn && turn != nil {
					t.Fatalf("turn_detection = %#v, want nil", turn)
				}
				return
			}
			cfg, _ := turn.(map[string]any)
			if cfg["type"] != tc.wantType {
				t.Fatalf("turn_detection = %#v, want type %q", turn, tc.wantType)
			}
			if tc.threshold != nil && cfg["threshold"] != tc.threshold {
				t.Fatalf("turn_detection threshold = %#v, want %v", cfg["threshold"], tc.threshold)
			}
		})
	}
}

func TestQwenHandshakeAudioFlow(t *testing.T) {
	clientMsgs := make(chan map[string]any, 32)
	serverReady := make(chan struct{})
	var seenModel, seenAuth string
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenModel = r.URL.Query().Get("model")
		seenAuth = r.Header.Get("Authorization")
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created", "session": map[string]any{"id": "sess_1"}})
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("read session.update: %v", err)
			return
		}
		var update map[string]any
		if err := json.Unmarshal(data, &update); err != nil {
			t.Errorf("unmarshal session.update: %v", err)
			return
		}
		clientMsgs <- update
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		close(serverReady)
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			clientMsgs <- msg
			switch msg["type"] {
			case "input_audio_buffer.append":
				_ = conn.WriteJSON(map[string]any{
					"type":    "conversation.item.input_audio_transcription.delta",
					"item_id": "item_1",
					"delta":   "你好",
				})
				_ = conn.WriteJSON(map[string]any{
					"type":       "conversation.item.input_audio_transcription.completed",
					"item_id":    "item_1",
					"transcript": "你好世界",
				})
				_ = conn.WriteJSON(map[string]any{
					"type":    "response.text.delta",
					"item_id": "item_2",
					"delta":   "收到",
				})
				_ = conn.WriteJSON(map[string]any{
					"type":    "response.text.done",
					"item_id": "item_2",
					"text":    "收到",
				})
				_ = conn.WriteJSON(map[string]any{
					"type":     "response.done",
					"response": map[string]any{"id": "resp_1", "status": "completed"},
				})
			}
		}
	}))
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 64)
	adapter := NewQwenAdapter()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	start := time.Now()
	session, err := adapter.Open(ctx, live.Config{
		Provider:     "qwen",
		Model:        "qwen3.8-omni-flash-realtime",
		Region:       "cn-beijing",
		WorkspaceID:  "ws-test",
		BaseURL:      wsURL,
		APIKey:       "test-key",
		Instructions: "Be concise.",
		Tools: []model.ToolDefinition{{
			Name:        "click",
			Description: "Click a point",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		}},
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Fatalf("handshake took too long: %s", time.Since(start))
	}
	defer func() { _ = session.Close(context.Background()) }()

	select {
	case <-serverReady:
	case <-time.After(time.Second):
		t.Fatal("server handshake did not complete")
	}
	if seenAuth != "Bearer test-key" || seenModel != "qwen3.8-omni-flash-realtime" {
		t.Fatalf("server saw auth=%q model=%q", seenAuth, seenModel)
	}

	update := <-clientMsgs
	if update["type"] != "session.update" {
		t.Fatalf("first client message = %#v", update)
	}
	sessionCfg, _ := update["session"].(map[string]any)
	modalities, _ := sessionCfg["modalities"].([]any)
	if len(modalities) != 1 || modalities[0] != "text" {
		t.Fatalf("unexpected modalities: %#v", sessionCfg["modalities"])
	}
	turn, _ := sessionCfg["turn_detection"].(map[string]any)
	if turn["type"] != "semantic_vad" {
		t.Fatalf("unexpected turn_detection: %#v", sessionCfg["turn_detection"])
	}
	if sessionCfg["instructions"] != "Be concise." {
		t.Fatalf("unexpected instructions: %#v", sessionCfg["instructions"])
	}
	transcription, _ := sessionCfg["input_audio_transcription"].(map[string]any)
	if transcription["model"] != qwenInputTranscriptionModel {
		t.Fatalf("unexpected input_audio_transcription: %#v", sessionCfg["input_audio_transcription"])
	}
	tools, _ := sessionCfg["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("expected one tool in session.update, got %#v", sessionCfg["tools"])
	}
	toolEntry, _ := tools[0].(map[string]any)
	if toolEntry["type"] != "function" {
		t.Fatalf("unexpected tool entry: %#v", toolEntry)
	}
	fn, _ := toolEntry["function"].(map[string]any)
	if fn["name"] != "click" || fn["description"] != "Click a point" {
		t.Fatalf("unexpected function tool: %#v", fn)
	}

	pcm := make([]byte, 640)
	for i := range pcm {
		pcm[i] = byte(i)
	}
	if err := session.SendAudio(ctx, live.AudioFrame{PCM: pcm, SampleRate: 16000}); err != nil {
		t.Fatalf("SendAudio: %v", err)
	}
	appendMsg := <-clientMsgs
	if appendMsg["type"] != "input_audio_buffer.append" {
		t.Fatalf("unexpected client message: %#v", appendMsg)
	}
	gotPCM, err := base64.StdEncoding.DecodeString(appendMsg["audio"].(string))
	if err != nil || string(gotPCM) != string(pcm) {
		t.Fatalf("audio not forwarded intact: err=%v len=%d", err, len(gotPCM))
	}

	wantTypes := []string{live.EventInputTranscript, live.EventInputTranscript, live.EventOutputText, live.EventOutputText, live.EventTurnEnd}
	for i, want := range wantTypes {
		select {
		case ev := <-events:
			if ev.Type != want {
				t.Fatalf("event %d type = %q, want %q (%+v)", i, ev.Type, want, ev)
			}
			switch i {
			case 0:
				if ev.Final || ev.Text != "你好" || ev.Role != "user" {
					t.Fatalf("unexpected partial transcript: %+v", ev)
				}
			case 1:
				if !ev.Final || ev.Text != "你好世界" {
					t.Fatalf("unexpected final transcript: %+v", ev)
				}
			case 2:
				if ev.Delta != "收到" {
					t.Fatalf("unexpected text delta: %+v", ev)
				}
			case 3:
				if !ev.Final || ev.Text != "收到" {
					t.Fatalf("unexpected text done: %+v", ev)
				}
			case 4:
				if ev.Reason != "completed" {
					t.Fatalf("unexpected turn end: %+v", ev)
				}
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for event %d (%s)", i, want)
		}
	}

	if err := session.SendText(ctx, "typed input"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	item := <-clientMsgs
	if item["type"] != "conversation.item.create" {
		t.Fatalf("unexpected SendText message: %#v", item)
	}
	if resp := <-clientMsgs; resp["type"] != "response.create" {
		t.Fatalf("unexpected response.create message: %#v", resp)
	}
	if err := session.Interrupt(ctx); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	select {
	case msg := <-clientMsgs:
		t.Fatalf("interrupt before response.created must not send response.cancel: %#v", msg)
	case <-time.After(100 * time.Millisecond):
	}
	frameJPEG := []byte{0xff, 0xd8, 0xff, 0xd9}
	// Every image is preceded by a silent audio frame so VAD commits and
	// text-only sessions never hit Qwen's "append image before append audio".
	if err := session.SendFrame(ctx, live.ImageFrame{JPEG: frameJPEG}); err != nil {
		t.Fatalf("SendFrame: %v", err)
	}
	assertQwenSilenceBeforeImage(t, clientMsgs, frameJPEG)
	if err := session.SendFrame(ctx, live.ImageFrame{JPEG: frameJPEG}); err != nil {
		t.Fatalf("SendFrame second frame: %v", err)
	}
	assertQwenSilenceBeforeImage(t, clientMsgs, frameJPEG)
}

func assertQwenSilenceBeforeImage(t *testing.T, clientMsgs <-chan map[string]any, wantJPEG []byte) {
	t.Helper()
	silenceMsg := <-clientMsgs
	if silenceMsg["type"] != "input_audio_buffer.append" {
		t.Fatalf("expected silence audio before image, got %#v", silenceMsg)
	}
	silence, err := base64.StdEncoding.DecodeString(silenceMsg["audio"].(string))
	if err != nil || len(silence) != qwenSilenceFrameSize {
		t.Fatalf("unexpected silence frame: err=%v len=%d", err, len(silence))
	}
	for _, b := range silence {
		if b != 0 {
			t.Fatalf("expected all-zero silence frame, got %v", silence)
		}
	}
	frameMsg := <-clientMsgs
	if frameMsg["type"] != "input_image_buffer.append" {
		t.Fatalf("unexpected frame message: %#v", frameMsg)
	}
	gotJPEG, err := base64.StdEncoding.DecodeString(frameMsg["image"].(string))
	if err != nil || string(gotJPEG) != string(wantJPEG) {
		t.Fatalf("frame not forwarded intact: err=%v data=%v", err, gotJPEG)
	}
}

func TestQwenToolEventNameMapping(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type": "response.output_item.added",
			"item": map[string]any{
				"id":      "item_1",
				"type":    "function_call",
				"name":    "click",
				"call_id": "call_1",
			},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":      "response.function_call_arguments.done",
			"item_id":   "item_1",
			"call_id":   "call_1",
			"arguments": `{"x":100,"y":200}`,
		})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.done",
			"response": map[string]any{"id": "resp_1", "status": "completed"},
		})
		time.Sleep(200 * time.Millisecond)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 8)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type != live.EventToolCall || ev.CallID != "call_1" || ev.Name != "click" {
			t.Fatalf("unexpected tool call event: %+v", ev)
		}
		if string(ev.Arguments) != `{"x":100,"y":200}` {
			t.Fatalf("unexpected arguments: %s", ev.Arguments)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tool call event")
	}
}

func TestQwenInterruptSuppressesToolContinuation(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	clientMsgs := make(chan string, 16)
	outputReceiptSent := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_tool", "status": "in_progress"},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":        "response.function_call_arguments.done",
			"response_id": "resp_tool",
			"item_id":     "item_tool",
			"call_id":     "call_tool",
			"name":        "click",
			"arguments":   `{"target":{"point":{"x":500,"y":500}}}`,
		})
		_ = conn.WriteJSON(map[string]any{
			"type": "response.done",
			"response": map[string]any{
				"id":     "resp_tool",
				"status": "completed",
				"output": []any{map[string]any{
					"id":        "item_tool",
					"type":      "function_call",
					"status":    "completed",
					"call_id":   "call_tool",
					"name":      "click",
					"arguments": `{"target":{"point":{"x":500,"y":500}}}`,
				}},
			},
		})
		var receiptOnce sync.Once
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			kind, _ := msg["type"].(string)
			clientMsgs <- kind
			if kind == "conversation.item.create" {
				item, _ := msg["item"].(map[string]any)
				if item != nil && item["type"] == "function_call_output" {
					receiptOnce.Do(func() {
						_ = conn.WriteJSON(map[string]any{
							"type": "conversation.item.created",
							"item": map[string]any{
								"id":      "item_output",
								"type":    "function_call_output",
								"status":  "completed",
								"call_id": "call_tool",
							},
						})
						close(outputReceiptSent)
					})
				}
			}
		}
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 16)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type != live.EventToolCall || ev.CallID != "call_tool" {
			t.Fatalf("expected tool call, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tool call")
	}
	if err := session.Interrupt(context.Background()); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	if err := session.SendToolResult(context.Background(), live.ToolResult{
		CallID: "call_tool", Name: "click", OK: true, Output: "clicked",
	}); err != nil {
		t.Fatalf("SendToolResult: %v", err)
	}
	select {
	case <-outputReceiptSent:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for function_call_output receipt")
	}
	time.Sleep(100 * time.Millisecond)
	for {
		select {
		case kind := <-clientMsgs:
			if kind == "response.create" {
				t.Fatal("interrupted tool result must not trigger a continuation response.create")
			}
		default:
			return
		}
	}
}

func TestQwenInterruptDropsStaleEventsAndCalls(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_live", "status": "in_progress"},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":        "response.audio.delta",
			"response_id": "resp_live",
			"item_id":     "item_audio",
			"delta":       "AAAA",
		})
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			if msg["type"] != "response.cancel" {
				continue
			}
			_ = conn.WriteJSON(map[string]any{
				"type":        "response.audio.delta",
				"response_id": "resp_live",
				"item_id":     "item_audio",
				"delta":       "AAAA",
			})
			_ = conn.WriteJSON(map[string]any{
				"type":        "response.function_call_arguments.done",
				"response_id": "resp_live",
				"item_id":     "item_call",
				"call_id":     "call_stale",
				"name":        "click",
				"arguments":   `{"target":{"point":{"x":500,"y":500}}}`,
			})
			_ = conn.WriteJSON(map[string]any{
				"type": "response.done",
				"response": map[string]any{
					"id":     "resp_live",
					"status": "completed",
					"output": []any{map[string]any{
						"id":        "item_call",
						"type":      "function_call",
						"status":    "completed",
						"call_id":   "call_stale",
						"name":      "click",
						"arguments": `{"target":{"point":{"x":500,"y":500}}}`,
					}},
				},
			})
			return
		}
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 16)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL, OutputAudio: true,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type != live.EventOutputAudio {
			t.Fatalf("expected initial output audio, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for initial audio")
	}
	if err := session.Interrupt(context.Background()); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	deadline := time.After(time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type == live.EventOutputAudio {
				t.Fatalf("interrupted response must not emit more audio: %+v", ev)
			}
			if ev.Type == live.EventToolCall {
				t.Fatalf("interrupted response must not dispatch tool calls: %+v", ev)
			}
			if ev.Type == live.EventTurnEnd && ev.Reason == "cancelled" {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for cancelled turn_end")
		}
	}
}

func TestQwenRecoversCompleteArgumentsFromArgumentsDone(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	full := `{"amount":3,"direction":"down","expected_effect":"scroll down","target":{"point":{"x":500,"y":500}}}`
	truncated := `{"amount": 3, "direction": "down", "expected_effect": "scroll down", "target": {"point": {"x": 50`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_1", "status": "in_progress"},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":        "response.function_call_arguments.done",
			"response_id": "resp_1",
			"item_id":     "item_1",
			"call_id":     "call_1",
			"name":        "scroll",
			"arguments":   full,
		})
		_ = conn.WriteJSON(map[string]any{
			"type": "response.done",
			"response": map[string]any{
				"id":     "resp_1",
				"status": "completed",
				"output": []any{map[string]any{
					"id":        "item_1",
					"type":      "function_call",
					"status":    "completed",
					"call_id":   "call_1",
					"name":      "scroll",
					"arguments": truncated,
				}},
			},
		})
		time.Sleep(150 * time.Millisecond)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 8)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type != live.EventToolCall || ev.CallID != "call_1" || ev.Name != "scroll" {
			t.Fatalf("unexpected tool call event: %+v", ev)
		}
		var decoded map[string]any
		if err := json.Unmarshal(ev.Arguments, &decoded); err != nil {
			t.Fatalf("recovered arguments are not an object: %s (%v)", ev.Arguments, err)
		}
		target, _ := decoded["target"].(map[string]any)
		point, _ := target["point"].(map[string]any)
		if point["y"] != float64(500) {
			t.Fatalf("recovered arguments = %s", ev.Arguments)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tool call event")
	}
}

func TestQwenRecoversArgumentsFromDeltasWhenFinalTruncated(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	truncated := `{"amount": 3, "direction": "down", "target": {"point": {"x": 50`
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_2", "status": "in_progress"},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":        "response.function_call_arguments.delta",
			"response_id": "resp_2",
			"item_id":     "item_2",
			"call_id":     "call_2",
			"delta":       `{"amount":3,"direction":"down",`,
		})
		_ = conn.WriteJSON(map[string]any{
			"type":        "response.function_call_arguments.delta",
			"response_id": "resp_2",
			"item_id":     "item_2",
			"call_id":     "call_2",
			"delta":       `"target":{"point":{"x":500,"y":500}}}`,
		})
		_ = conn.WriteJSON(map[string]any{
			"type":        "response.function_call_arguments.done",
			"response_id": "resp_2",
			"item_id":     "item_2",
			"call_id":     "call_2",
			"name":        "scroll",
			"arguments":   truncated,
		})
		_ = conn.WriteJSON(map[string]any{
			"type": "response.done",
			"response": map[string]any{
				"id":     "resp_2",
				"status": "completed",
				"output": []any{map[string]any{
					"id":        "item_2",
					"type":      "function_call",
					"status":    "completed",
					"call_id":   "call_2",
					"name":      "scroll",
					"arguments": truncated,
				}},
			},
		})
		time.Sleep(150 * time.Millisecond)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 8)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type != live.EventToolCall || ev.CallID != "call_2" || ev.Name != "scroll" {
			t.Fatalf("unexpected tool call event: %+v", ev)
		}
		var decoded map[string]any
		if err := json.Unmarshal(ev.Arguments, &decoded); err != nil {
			t.Fatalf("recovered arguments are not an object: %s (%v)", ev.Arguments, err)
		}
		target, _ := decoded["target"].(map[string]any)
		point, _ := target["point"].(map[string]any)
		if point["x"] != float64(500) || point["y"] != float64(500) {
			t.Fatalf("recovered arguments = %s", ev.Arguments)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tool call event")
	}
}

func TestQwenHandshakeErrorEvent(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{
			"type":  "error",
			"error": map[string]any{"code": "invalid_api_key", "message": "bad api key"},
		})
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	_, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "bad", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(live.Event) {}))
	var openErr *live.OpenError
	if !asOpenError(err, &openErr) || openErr.Code != live.ErrorAuth {
		t.Fatalf("Open err = %v, want auth OpenError", err)
	}
}

func TestQwenHTTPUnauthorized(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	_, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "bad", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(live.Event) {}))
	var openErr *live.OpenError
	if !asOpenError(err, &openErr) || openErr.Code != live.ErrorAuth {
		t.Fatalf("Open err = %v, want auth OpenError", err)
	}
}

func TestQwenRuntimeErrorEvent(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type":  "error",
			"error": map[string]any{"code": "rate_limit_exceeded", "message": "too many requests"},
		})
		time.Sleep(200 * time.Millisecond)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 8)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type != live.EventError || ev.Code != live.ErrorQuota || !ev.Retryable {
			t.Fatalf("unexpected error event: %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for error event")
	}
}

func asOpenError(err error, target **live.OpenError) bool {
	if err == nil {
		return false
	}
	openErr, ok := err.(*live.OpenError)
	if !ok {
		return false
	}
	*target = openErr
	return true
}

func TestQwenManualTextCommitsPendingImages(t *testing.T) {
	clientMsgs := make(chan map[string]any, 32)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var update map[string]any
		_ = json.Unmarshal(data, &update)
		clientMsgs <- update
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			clientMsgs <- msg
			if msg["type"] == "input_audio_buffer.commit" {
				_ = conn.WriteJSON(map[string]any{
					"type":             "input_audio_buffer.committed",
					"previous_item_id": nil,
					"item":             map[string]any{"id": "item_img", "type": "message"},
				})
			}
		}
	}))
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	adapter := NewQwenAdapter()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := adapter.Open(ctx, live.Config{
		Provider:    "qwen",
		Model:       "qwen3.8-omni-flash-realtime",
		Region:      "cn-beijing",
		WorkspaceID: "ws-test",
		BaseURL:     wsURL,
		APIKey:      "test-key",
		VADMode:     "manual",
		Video:       live.VideoConfig{Enabled: true, FPS: 1},
	}, live.SinkFunc(func(live.Event) {}))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()

	update := <-clientMsgs
	if update["type"] != "session.update" {
		t.Fatalf("first client message = %#v", update)
	}
	sessionCfg, _ := update["session"].(map[string]any)
	if td, exists := sessionCfg["turn_detection"]; exists && td != nil {
		t.Fatalf("manual session should disable turn_detection, got %#v", td)
	}

	frameJPEG := []byte{0xff, 0xd8, 0xff, 0xd9}
	if err := session.SendFrame(ctx, live.ImageFrame{JPEG: frameJPEG}); err != nil {
		t.Fatalf("SendFrame: %v", err)
	}
	assertQwenSilenceBeforeImage(t, clientMsgs, frameJPEG)

	if err := session.SendText(ctx, "移动到澳大利亚"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	next := func() map[string]any {
		t.Helper()
		select {
		case msg := <-clientMsgs:
			return msg
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for client message")
			return nil
		}
	}
	if msg := next(); msg["type"] != "input_audio_buffer.commit" {
		t.Fatalf("expected image buffer commit, got %#v", msg)
	}
	item := next()
	if item["type"] != "conversation.item.create" {
		t.Fatalf("expected text item after commit, got %#v", item)
	}
	if resp := next(); resp["type"] != "response.create" {
		t.Fatalf("expected response.create after text item, got %#v", resp)
	}
}

func qwenToolTestServer(t *testing.T, handle func(conn *websocket.Conn, msg map[string]any)) (string, func()) {
	t.Helper()
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_1", "status": "in_progress"},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":        "response.function_call_arguments.done",
			"response_id": "resp_1",
			"item_id":     "item_1",
			"call_id":     "call_1",
			"name":        "click",
			"arguments":   `{"x":1,"y":2}`,
		})
		_ = conn.WriteJSON(map[string]any{
			"type": "response.done",
			"response": map[string]any{
				"id":     "resp_1",
				"status": "completed",
				"output": []any{map[string]any{
					"id":        "item_1",
					"type":      "function_call",
					"status":    "completed",
					"call_id":   "call_1",
					"name":      "click",
					"arguments": `{"x":1,"y":2}`,
				}},
			},
		})
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			handle(conn, msg)
		}
	}))
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	return wsURL, server.Close
}

func waitQwenToolCall(t *testing.T, events <-chan live.Event) {
	t.Helper()
	deadline := time.After(time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type == live.EventError {
				t.Fatalf("unexpected error event: %+v", ev)
			}
			if ev.Type == live.EventToolCall {
				if ev.CallID != "call_1" || ev.Name != "click" {
					t.Fatalf("unexpected tool call event: %+v", ev)
				}
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for tool call event")
		}
	}
}

func TestQwenToolResultWaitsForReceiptBeforeContinuation(t *testing.T) {
	clientMsgs := make(chan map[string]any, 16)
	allowAck := make(chan struct{})
	wsURL, stop := qwenToolTestServer(t, func(conn *websocket.Conn, msg map[string]any) {
		clientMsgs <- msg
		if msg["type"] != "conversation.item.create" {
			return
		}
		item, _ := msg["item"].(map[string]any)
		if item["type"] != "function_call_output" {
			return
		}
		<-allowAck
		_ = conn.WriteJSON(map[string]any{
			"type": "conversation.item.created",
			"item": map[string]any{
				"id":      "item_out_1",
				"type":    "function_call_output",
				"status":  "completed",
				"call_id": item["call_id"],
			},
		})
	})
	defer stop()

	events := make(chan live.Event, 16)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()

	waitQwenToolCall(t, events)
	if err := session.SendToolResult(context.Background(), live.ToolResult{
		CallID: "call_1", Name: "click", OK: true, ResultJSON: `{"ok":true}`,
	}); err != nil {
		t.Fatalf("SendToolResult: %v", err)
	}

	select {
	case msg := <-clientMsgs:
		if msg["type"] != "conversation.item.create" {
			t.Fatalf("unexpected first client message: %#v", msg)
		}
		if _, ok := msg["event_id"].(string); !ok {
			t.Fatalf("conversation.item.create missing event_id: %#v", msg)
		}
		item, _ := msg["item"].(map[string]any)
		if item["type"] != "function_call_output" || item["call_id"] != "call_1" {
			t.Fatalf("unexpected function_call_output item: %#v", item)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for function_call_output")
	}

	select {
	case msg := <-clientMsgs:
		t.Fatalf("response.create sent before conversation.item.created receipt: %#v", msg)
	case <-time.After(150 * time.Millisecond):
	}
	close(allowAck)

	select {
	case msg := <-clientMsgs:
		if msg["type"] != "response.create" {
			t.Fatalf("expected response.create after receipt, got %#v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for response.create after receipt")
	}
}

func TestQwenRejectedFunctionCallOutputRecoversWithoutRetryingTool(t *testing.T) {
	clientMsgs := make(chan map[string]any, 16)
	wsURL, stop := qwenToolTestServer(t, func(conn *websocket.Conn, msg map[string]any) {
		clientMsgs <- msg
		if msg["type"] != "conversation.item.create" {
			return
		}
		item, _ := msg["item"].(map[string]any)
		if item["type"] != "function_call_output" {
			return
		}
		eventID, _ := msg["event_id"].(string)
		_ = conn.WriteJSON(map[string]any{
			"type": "error",
			"error": map[string]any{
				"type":     "invalid_request_error",
				"message":  "Unknown function call id: call_1",
				"event_id": eventID,
			},
		})
	})
	defer stop()

	events := make(chan live.Event, 16)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()

	waitQwenToolCall(t, events)
	if err := session.SendToolResult(context.Background(), live.ToolResult{
		CallID: "call_1", Name: "click", OK: true, ResultJSON: `{"ok":true}`,
	}); err != nil {
		t.Fatalf("SendToolResult: %v", err)
	}

	next := func() map[string]any {
		t.Helper()
		select {
		case msg := <-clientMsgs:
			return msg
		case <-time.After(time.Second):
			t.Fatal("timed out waiting for client message")
			return nil
		}
	}
	if msg := next(); msg["type"] != "conversation.item.create" {
		t.Fatalf("expected function_call_output, got %#v", msg)
	}
	recovery := next()
	if recovery["type"] != "conversation.item.create" {
		t.Fatalf("expected recovery conversation item, got %#v", recovery)
	}
	recoveryItem, _ := recovery["item"].(map[string]any)
	if recoveryItem["type"] != "message" || recoveryItem["role"] != "user" {
		t.Fatalf("unexpected recovery item: %#v", recoveryItem)
	}
	content, _ := recoveryItem["content"].([]any)
	if len(content) != 1 {
		t.Fatalf("unexpected recovery content: %#v", recoveryItem["content"])
	}
	part, _ := content[0].(map[string]any)
	text, _ := part["text"].(string)
	for _, want := range []string{"[TOOL_OUTPUT_STATUS]", "call_1", `"ok":true`} {
		if !strings.Contains(text, want) {
			t.Fatalf("recovery text missing %q: %s", want, text)
		}
	}
	if msg := next(); msg["type"] != "response.create" {
		t.Fatalf("expected response.create after recovery item, got %#v", msg)
	}
	select {
	case ev := <-events:
		if ev.Type == live.EventError {
			t.Fatalf("unexpected fatal error event during recovery: %+v", ev)
		}
	case <-time.After(150 * time.Millisecond):
	}
}

func TestQwenCancelledResponseDoesNotDispatchToolCalls(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_cancel", "status": "in_progress"},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":        "response.function_call_arguments.done",
			"response_id": "resp_cancel",
			"item_id":     "item_x",
			"call_id":     "call_x",
			"name":        "click",
			"arguments":   `{}`,
		})
		_ = conn.WriteJSON(map[string]any{
			"type": "response.done",
			"response": map[string]any{
				"id":     "resp_cancel",
				"status": "cancelled",
				"output": []any{map[string]any{
					"id":        "item_x",
					"type":      "function_call",
					"status":    "completed",
					"call_id":   "call_x",
					"name":      "click",
					"arguments": `{}`,
				}},
			},
		})
		time.Sleep(200 * time.Millisecond)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 8)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type != live.EventTurnEnd || ev.Reason != "cancelled" {
			t.Fatalf("expected cancelled turn_end, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for turn_end")
	}
	select {
	case ev := <-events:
		if ev.Type == live.EventToolCall {
			t.Fatalf("cancelled response must not dispatch tool calls: %+v", ev)
		}
	case <-time.After(100 * time.Millisecond):
	}
}

func TestQwenResponseCancelledByNewInputIsNonFatal(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type":  "error",
			"error": map[string]any{"type": "invalid_request_error", "message": "Response request cancelled by new input"},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_new", "status": "in_progress"},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.done",
			"response": map[string]any{"id": "resp_new", "status": "completed"},
		})
		time.Sleep(200 * time.Millisecond)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 8)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type == live.EventError {
			t.Fatalf("superseded response request must not emit an error event: %+v", ev)
		}
		if ev.Type != live.EventTurnEnd || ev.Reason != "completed" {
			t.Fatalf("expected completed turn_end for the new response, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for turn_end")
	}
}

func TestQwenSuppressesModelResponseDuringApproval(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	clientMsgs := make(chan map[string]any, 16)
	triggerSuppressed := make(chan struct{})
	triggerNormal := make(chan struct{})
	suppressedDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var writeMu sync.Mutex
		write := func(v any) {
			writeMu.Lock()
			defer writeMu.Unlock()
			_ = conn.WriteJSON(v)
		}
		write(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		write(map[string]any{"type": "session.updated"})
		<-triggerSuppressed
		write(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_suppressed", "status": "in_progress"},
		})
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			clientMsgs <- msg
			if msg["type"] == "response.cancel" {
				break
			}
		}
		write(map[string]any{
			"type":    "response.output_text.delta",
			"item_id": "item_sup",
			"delta":   "should not surface",
		})
		write(map[string]any{
			"type":        "response.function_call_arguments.done",
			"response_id": "resp_suppressed",
			"item_id":     "item_call",
			"call_id":     "call_suppressed",
			"name":        "click",
			"arguments":   `{}`,
		})
		write(map[string]any{
			"type": "response.done",
			"response": map[string]any{
				"id":     "resp_suppressed",
				"status": "completed",
				"output": []any{map[string]any{
					"id":        "item_call",
					"type":      "function_call",
					"status":    "completed",
					"call_id":   "call_suppressed",
					"name":      "click",
					"arguments": `{}`,
				}},
			},
		})
		close(suppressedDone)
		<-triggerNormal
		write(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_normal", "status": "in_progress"},
		})
		write(map[string]any{
			"type":        "response.function_call_arguments.done",
			"response_id": "resp_normal",
			"item_id":     "item_normal",
			"call_id":     "call_normal",
			"name":        "click",
			"arguments":   `{}`,
		})
		write(map[string]any{
			"type": "response.done",
			"response": map[string]any{
				"id":     "resp_normal",
				"status": "completed",
				"output": []any{map[string]any{
					"id":        "item_normal",
					"type":      "function_call",
					"status":    "completed",
					"call_id":   "call_normal",
					"name":      "click",
					"arguments": `{}`,
				}},
			},
		})
		time.Sleep(150 * time.Millisecond)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 16)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	aware, ok := session.(live.ApprovalModeSession)
	if !ok {
		t.Fatal("qwen session must implement ApprovalModeSession")
	}
	aware.SetApprovalPending(true)
	close(triggerSuppressed)
	select {
	case msg := <-clientMsgs:
		if msg["type"] != "response.cancel" {
			t.Fatalf("expected response.cancel during approval, got %#v", msg)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for response.cancel")
	}
	select {
	case ev := <-events:
		if ev.Type == live.EventToolCall || ev.Type == live.EventOutputText {
			t.Fatalf("suppressed response leaked event: %+v", ev)
		}
	case <-time.After(150 * time.Millisecond):
	}
	<-suppressedDone
	aware.SetApprovalPending(false)
	close(triggerNormal)
	select {
	case ev := <-events:
		if ev.Type != live.EventToolCall || ev.CallID != "call_normal" {
			t.Fatalf("expected normal tool call after approval mode, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for normal tool call")
	}
}

func TestQwenCancelBeforeResponseCreatedIsNonFatal(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		_ = conn.WriteJSON(map[string]any{
			"type": "error",
			"error": map[string]any{
				"type":    "invalid_request_error",
				"message": "Cannot cancel response before response.created",
			},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.created",
			"response": map[string]any{"id": "resp_after_cancel", "status": "in_progress"},
		})
		_ = conn.WriteJSON(map[string]any{
			"type":     "response.done",
			"response": map[string]any{"id": "resp_after_cancel", "status": "completed"},
		})
		time.Sleep(200 * time.Millisecond)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 8)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type == live.EventError {
			t.Fatalf("cancel-before-created must not emit an error event: %+v", ev)
		}
		if ev.Type != live.EventTurnEnd || ev.Reason != "completed" {
			t.Fatalf("expected completed turn_end, got %+v", ev)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for turn_end")
	}
}

func TestQwenInterruptWithoutActiveResponseSkipsCancel(t *testing.T) {
	clientMsgs := make(chan map[string]any, 8)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			clientMsgs <- msg
		}
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 8)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if err := session.Interrupt(context.Background()); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	select {
	case msg := <-clientMsgs:
		t.Fatalf("interrupt without active response must not send a message: %#v", msg)
	case <-time.After(100 * time.Millisecond):
	}
	select {
	case ev := <-events:
		t.Fatalf("interrupt without active response emitted event: %+v", ev)
	default:
	}
}

func TestQwenInterruptDefersCancelUntilResponseCreated(t *testing.T) {
	created := make(chan struct{})
	allowCreated := make(chan struct{})
	cancelSeen := make(chan struct{})
	var closeCreated, closeCancel sync.Once
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteJSON(map[string]any{"type": "session.created"})
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"type": "session.updated"})
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if err := json.Unmarshal(data, &msg); err != nil {
				continue
			}
			switch msg["type"] {
			case "response.create":
				closeCreated.Do(func() { close(created) })
				<-allowCreated
				_ = conn.WriteJSON(map[string]any{
					"type":     "response.created",
					"response": map[string]any{"id": "resp_deferred", "status": "in_progress"},
				})
			case "response.cancel":
				closeCancel.Do(func() { close(cancelSeen) })
				_ = conn.WriteJSON(map[string]any{
					"type":        "response.audio.delta",
					"response_id": "resp_deferred",
					"item_id":     "item_audio",
					"delta":       "AAAA",
				})
				_ = conn.WriteJSON(map[string]any{
					"type":        "response.function_call_arguments.done",
					"response_id": "resp_deferred",
					"item_id":     "item_call",
					"call_id":     "call_stale",
					"name":        "click",
					"arguments":   `{}`,
				})
				_ = conn.WriteJSON(map[string]any{
					"type": "response.done",
					"response": map[string]any{
						"id":     "resp_deferred",
						"status": "completed",
						"output": []any{map[string]any{
							"id":        "item_call",
							"type":      "function_call",
							"status":    "completed",
							"call_id":   "call_stale",
							"name":      "click",
							"arguments": `{}`,
						}},
					},
				})
			}
		}
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/api-ws/v1/realtime"
	events := make(chan live.Event, 16)
	session, err := NewQwenAdapter().Open(context.Background(), live.Config{
		Provider: "qwen", APIKey: "k", WorkspaceID: "ws", BaseURL: wsURL, OutputAudio: true,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if err := session.SendText(context.Background(), "hello"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	select {
	case <-created:
	case <-time.After(time.Second):
		t.Fatal("server did not receive response.create")
	}
	if err := session.Interrupt(context.Background()); err != nil {
		t.Fatalf("Interrupt: %v", err)
	}
	select {
	case <-cancelSeen:
		t.Fatal("response.cancel sent before response.created")
	case <-time.After(100 * time.Millisecond):
	}
	close(allowCreated)
	select {
	case <-cancelSeen:
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for deferred response.cancel")
	}
	deadline := time.After(time.Second)
	for {
		select {
		case ev := <-events:
			if ev.Type == live.EventOutputAudio || ev.Type == live.EventToolCall {
				t.Fatalf("interrupted deferred response leaked event: %+v", ev)
			}
			if ev.Type == live.EventTurnEnd && ev.Reason == "cancelled" {
				return
			}
		case <-deadline:
			t.Fatal("timed out waiting for cancelled turn_end")
		}
	}
}

func TestQwenRepairsTruncatedArgumentsMissingClosers(t *testing.T) {
	validCases := []struct {
		name       string
		content    string
		wantQuery  string
		wantFields int
	}{
		{
			name:       "missing outer brace after string field",
			content:    `{"expected_effect": "The recommended settings dialog will close."`,
			wantFields: 1,
		},
		{
			name:       "missing outer brace after nested target",
			content:    `{"expected_effect": "The map will zoom in and center on Manhattan.", "target": {"query": "Manhattan"}`,
			wantQuery:  "Manhattan",
			wantFields: 2,
		},
		{
			name:       "missing array and outer closers",
			content:    `{"expected_effect": "items", "items": ["a", "b"`,
			wantFields: 2,
		},
	}
	for _, tc := range validCases {
		t.Run(tc.name, func(t *testing.T) {
			raw, err := json.Marshal(tc.content)
			if err != nil {
				t.Fatal(err)
			}
			args, valid, fields := parseQwenArgumentObject(json.RawMessage(raw))
			if !valid {
				t.Fatalf("truncated arguments were not repaired: %s", args)
			}
			if fields != tc.wantFields {
				t.Fatalf("fields = %d, want %d (%s)", fields, tc.wantFields, args)
			}
			var decoded map[string]any
			if err := json.Unmarshal(args, &decoded); err != nil {
				t.Fatalf("repaired arguments invalid: %s (%v)", args, err)
			}
			if tc.wantQuery != "" {
				target, _ := decoded["target"].(map[string]any)
				if target["query"] != tc.wantQuery {
					t.Fatalf("target = %#v, want query %q", target, tc.wantQuery)
				}
			}
		})
	}

	malformed := []string{
		`{"expected_effect": "The browser window will close.", "target": {"query": "Close`,
		`{"amount": 3, "target": {"point": {"x": 50`,
		`{"amount": 3, "target": `,
	}
	for _, content := range malformed {
		raw, err := json.Marshal(content)
		if err != nil {
			t.Fatal(err)
		}
		if args, valid, _ := parseQwenArgumentObject(json.RawMessage(raw)); valid {
			t.Fatalf("truncated mid-value arguments must stay invalid, got %s from %q", args, content)
		}
	}
}

func TestQwenImagePayloadFitsBase64Limit(t *testing.T) {
	img := image.NewRGBA(image.Rect(0, 0, 640, 480))
	for y := 0; y < 480; y++ {
		for x := 0; x < 640; x++ {
			v := uint32(x*374761393 + y*668265263)
			v = (v ^ (v >> 13)) * 1274126177
			img.SetRGBA(x, y, color.RGBA{
				R: uint8(v >> 24),
				G: uint8(v >> 16),
				B: uint8(v >> 8),
				A: 255,
			})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 95}); err != nil {
		t.Fatalf("encode fixture: %v", err)
	}
	if buf.Len() <= 196608 {
		t.Fatalf("fixture too small to exceed the base64 limit: %d bytes", buf.Len())
	}
	encoded, err := qwenImagePayload(buf.Bytes())
	if err != nil {
		t.Fatalf("qwenImagePayload: %v", err)
	}
	if len(encoded) > qwenMaxImageBase64 {
		t.Fatalf("payload = %d base64 bytes, limit %d", len(encoded), qwenMaxImageBase64)
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatalf("decode payload: %v", err)
	}
	fit, err := jpeg.Decode(bytes.NewReader(decoded))
	if err != nil {
		t.Fatalf("fitted payload is not a decodable jpeg: %v", err)
	}
	if fit.Bounds().Dx() <= 0 || fit.Bounds().Dy() <= 0 {
		t.Fatalf("fitted image is empty: %v", fit.Bounds())
	}

	small := []byte{0xff, 0xd8, 0xff, 0xd9}
	smallEncoded, err := qwenImagePayload(small)
	if err != nil {
		t.Fatalf("small payload: %v", err)
	}
	if smallEncoded != base64.StdEncoding.EncodeToString(small) {
		t.Fatal("small frame must be forwarded unchanged")
	}
}
