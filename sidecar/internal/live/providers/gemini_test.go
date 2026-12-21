package providers

import (
	"context"
	"encoding/base64"
	"encoding/json"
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

func TestGeminiEndpoint(t *testing.T) {
	cases := []struct {
		name    string
		cfg     live.Config
		want    string
		wantErr bool
	}{
		{
			name: "default",
			cfg:  live.Config{APIKey: "k"},
			want: geminiEndpointBase + "?key=k",
		},
		{
			name: "base url override",
			cfg:  live.Config{APIKey: "k", BaseURL: "ws://127.0.0.1:1234/live"},
			want: "ws://127.0.0.1:1234/live?key=k",
		},
		{name: "missing key", cfg: live.Config{}, wantErr: true},
		{name: "bad base", cfg: live.Config{APIKey: "k", BaseURL: "http://example.com"}, wantErr: true},
		{name: "bad model", cfg: live.Config{APIKey: "k", Model: "bad model"}, wantErr: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, _, err := geminiEndpoint(tc.cfg)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("expected error, got %q", got)
				}
				return
			}
			if err != nil {
				t.Fatalf("geminiEndpoint: %v", err)
			}
			if got != tc.want {
				t.Fatalf("endpoint = %q, want %q", got, tc.want)
			}
		})
	}
}

func TestGeminiHandshakeAudioFrameAndEvents(t *testing.T) {
	clientMsgs := make(chan map[string]any, 32)
	var seenKey string
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenKey = r.URL.Query().Get("key")
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			t.Errorf("upgrade: %v", err)
			return
		}
		defer conn.Close()
		_, data, err := conn.ReadMessage()
		if err != nil {
			t.Errorf("read setup: %v", err)
			return
		}
		var setup map[string]any
		if err := json.Unmarshal(data, &setup); err != nil {
			t.Errorf("unmarshal setup: %v", err)
			return
		}
		clientMsgs <- setup
		_ = conn.WriteJSON(map[string]any{"setupComplete": map[string]any{}})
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
			if _, ok := msg["realtimeInput"]; ok {
				_ = conn.WriteJSON(map[string]any{
					"serverContent": map[string]any{
						"inputTranscription":  map[string]any{"text": "你好"},
						"outputTranscription": map[string]any{"text": "收到"},
					},
				})
				_ = conn.WriteJSON(map[string]any{
					"serverContent": map[string]any{"turnComplete": true},
				})
			}
			if _, ok := msg["toolResponse"]; ok {
				return
			}
		}
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/live"
	events := make(chan live.Event, 32)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	session, err := NewGeminiAdapter().Open(ctx, live.Config{
		Provider:     "gemini",
		Model:        "gemini-4-live",
		BaseURL:      wsURL,
		APIKey:       "test-key",
		Instructions: "Be brief.",
		Tools: []model.ToolDefinition{{
			Name:        "click",
			Description: "Click a point",
			InputSchema: map[string]any{"type": "object", "properties": map[string]any{}},
		}},
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	if seenKey != "test-key" {
		t.Fatalf("seen key = %q", seenKey)
	}
	setup := <-clientMsgs
	setupCfg, _ := setup["setup"].(map[string]any)
	if setupCfg["model"] != "models/gemini-4-live" {
		t.Fatalf("unexpected setup: %#v", setup)
	}
	gen, _ := setupCfg["generationConfig"].(map[string]any)
	modalities, _ := gen["responseModalities"].([]any)
	if len(modalities) != 1 || modalities[0] != "AUDIO" {
		t.Fatalf("unexpected responseModalities: %#v", modalities)
	}
	if _, ok := setupCfg["outputAudioTranscription"]; !ok {
		t.Fatalf("missing outputAudioTranscription: %#v", setupCfg)
	}
	compression, _ := setupCfg["contextWindowCompression"].(map[string]any)
	if _, ok := compression["slidingWindow"].(map[string]any); !ok {
		t.Fatalf("missing contextWindowCompression.slidingWindow: %#v", setupCfg)
	}
	tools, _ := setupCfg["tools"].([]any)
	if len(tools) != 1 {
		t.Fatalf("missing tools in setup: %#v", setupCfg)
	}
	toolEntry, _ := tools[0].(map[string]any)
	declarations, _ := toolEntry["functionDeclarations"].([]any)
	if len(declarations) != 1 {
		t.Fatalf("unexpected functionDeclarations: %#v", toolEntry)
	}
	decl, _ := declarations[0].(map[string]any)
	if decl["name"] != "click" {
		t.Fatalf("unexpected declaration: %#v", decl)
	}

	pcm := make([]byte, 640)
	if err := session.SendAudio(ctx, live.AudioFrame{PCM: pcm, SampleRate: 16000}); err != nil {
		t.Fatalf("SendAudio: %v", err)
	}
	audioMsg := <-clientMsgs
	rt, _ := audioMsg["realtimeInput"].(map[string]any)
	audio, _ := rt["audio"].(map[string]any)
	if audio["mimeType"] != "audio/pcm;rate=16000" {
		t.Fatalf("unexpected audio message: %#v", audioMsg)
	}
	if decoded, err := base64.StdEncoding.DecodeString(audio["data"].(string)); err != nil || len(decoded) != len(pcm) {
		t.Fatalf("audio decode failed: err=%v len=%d", err, len(decoded))
	}

	// Events produced by the first realtimeInput.
	wantTypes := []string{
		live.EventInputTranscript,
		live.EventOutputText,
		live.EventInputTranscript,
		live.EventOutputText,
		live.EventTurnEnd,
	}
	for i, want := range wantTypes {
		select {
		case ev := <-events:
			if ev.Type != want {
				t.Fatalf("event %d type = %q, want %q (%+v)", i, ev.Type, want, ev)
			}
		case <-time.After(time.Second):
			t.Fatalf("timed out waiting for event %d (%s)", i, want)
		}
	}

	frameJPEG := []byte{0xff, 0xd8, 0xff, 0xd9}
	if err := session.SendFrame(ctx, live.ImageFrame{JPEG: frameJPEG}); err != nil {
		t.Fatalf("SendFrame: %v", err)
	}
	frameMsg := <-clientMsgs
	frameRT, _ := frameMsg["realtimeInput"].(map[string]any)
	video, _ := frameRT["video"].(map[string]any)
	if video["mimeType"] != "image/jpeg" {
		t.Fatalf("unexpected frame message: %#v", frameMsg)
	}
	if decoded, err := base64.StdEncoding.DecodeString(video["data"].(string)); err != nil || string(decoded) != string(frameJPEG) {
		t.Fatalf("frame decode failed: err=%v", err)
	}

	// Drain the second response events triggered by the frame message.
	for i := 0; i < len(wantTypes); i++ {
		select {
		case <-events:
		case <-time.After(time.Second):
			t.Fatal("timed out draining frame events")
		}
	}

	// Server pushes a tool call; client must reply with matching id and name.
	if err := session.SendText(ctx, "hello"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	textMsg := <-clientMsgs
	rtText, _ := textMsg["realtimeInput"].(map[string]any)
	if rtText["text"] != "hello" {
		t.Fatalf("unexpected text message: %#v", textMsg)
	}
}

func TestGeminiToolCallAndResponse(t *testing.T) {
	clientMsgs := make(chan map[string]any, 16)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, _, _ = conn.ReadMessage() // setup
		_ = conn.WriteJSON(map[string]any{"setupComplete": map[string]any{}})
		_ = conn.WriteJSON(map[string]any{
			"toolCall": map[string]any{
				"functionCalls": []map[string]any{{
					"id":   "call_1",
					"name": "click",
					"args": map[string]any{"x": 10, "y": 20},
				}},
			},
		})
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if json.Unmarshal(data, &msg) == nil {
				clientMsgs <- msg
				if _, ok := msg["toolResponse"]; ok {
					return
				}
			}
		}
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/live"
	events := make(chan live.Event, 8)
	session, err := NewGeminiAdapter().Open(context.Background(), live.Config{
		Provider: "gemini", APIKey: "k", BaseURL: wsURL,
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
		if string(ev.Arguments) != `{"x":10,"y":20}` {
			t.Fatalf("unexpected args: %s", ev.Arguments)
		}
	case <-time.After(time.Second):
		t.Fatal("timed out waiting for tool call")
	}
	if err := session.SendToolResult(context.Background(), live.ToolResult{
		CallID: "call_1",
		Name:   "click",
		OK:     true,
		Output: "clicked",
	}); err != nil {
		t.Fatalf("SendToolResult: %v", err)
	}
	reply := <-clientMsgs
	toolResp, _ := reply["toolResponse"].(map[string]any)
	responses, _ := toolResp["functionResponses"].([]any)
	if len(responses) != 1 {
		t.Fatalf("unexpected toolResponse: %#v", reply)
	}
	entry, _ := responses[0].(map[string]any)
	if entry["name"] != "click" || entry["id"] != "call_1" {
		t.Fatalf("unexpected function response: %#v", entry)
	}
}

func TestGeminiRuntimeError(t *testing.T) {
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, _, _ = conn.ReadMessage()
		_ = conn.WriteJSON(map[string]any{"setupComplete": map[string]any{}})
		_ = conn.WriteJSON(map[string]any{
			"error": map[string]any{"code": 429, "status": "RESOURCE_EXHAUSTED", "message": "quota exceeded"},
		})
		time.Sleep(200 * time.Millisecond)
	}))
	defer server.Close()
	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/live"
	events := make(chan live.Event, 4)
	session, err := NewGeminiAdapter().Open(context.Background(), live.Config{
		Provider: "gemini", APIKey: "k", BaseURL: wsURL,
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
		t.Fatal("timed out waiting for error")
	}
}

// geminiResumeServer runs script for each WebSocket connection in turn and
// reports every client message, tagged with the connection's index.
type geminiResumeMsg struct {
	conn int
	msg  map[string]any
}

func newGeminiResumeServer(t *testing.T, scripts ...func(conn *websocket.Conn)) (string, <-chan geminiResumeMsg) {
	t.Helper()
	msgs := make(chan geminiResumeMsg, 64)
	upgrader := websocket.Upgrader{CheckOrigin: func(*http.Request) bool { return true }}
	var mu sync.Mutex
	next := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		index := next
		next++
		mu.Unlock()
		if index >= len(scripts) {
			http.Error(w, "no more connections", http.StatusServiceUnavailable)
			return
		}
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		var setup map[string]any
		_ = json.Unmarshal(data, &setup)
		msgs <- geminiResumeMsg{conn: index, msg: setup}
		_ = conn.WriteJSON(map[string]any{"setupComplete": map[string]any{}})
		scripts[index](conn)
		for {
			_, data, err := conn.ReadMessage()
			if err != nil {
				return
			}
			var msg map[string]any
			if json.Unmarshal(data, &msg) == nil {
				msgs <- geminiResumeMsg{conn: index, msg: msg}
			}
		}
	}))
	t.Cleanup(server.Close)
	return "ws" + strings.TrimPrefix(server.URL, "http") + "/live", msgs
}

func nextGeminiResumeMsg(t *testing.T, msgs <-chan geminiResumeMsg) geminiResumeMsg {
	t.Helper()
	select {
	case m := <-msgs:
		return m
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for a client message")
		return geminiResumeMsg{}
	}
}

func geminiSetupResumption(t *testing.T, m geminiResumeMsg) map[string]any {
	t.Helper()
	setup, _ := m.msg["setup"].(map[string]any)
	resumption, ok := setup["sessionResumption"].(map[string]any)
	if !ok {
		t.Fatalf("connection %d: setup without sessionResumption: %#v", m.conn, m.msg)
	}
	return resumption
}

func TestGeminiResumesAfterGoAway(t *testing.T) {
	wsURL, msgs := newGeminiResumeServer(t,
		func(conn *websocket.Conn) {
			_ = conn.WriteJSON(map[string]any{
				"sessionResumptionUpdate": map[string]any{"newHandle": "handle-1", "resumable": true},
			})
			_ = conn.WriteJSON(map[string]any{"goAway": map[string]any{"timeLeft": "30s"}})
		},
		func(*websocket.Conn) {},
	)
	session, err := NewGeminiAdapter().Open(context.Background(), live.Config{
		Provider: "gemini", APIKey: "k", BaseURL: wsURL,
	}, live.SinkFunc(func(live.Event) {}))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()

	first := nextGeminiResumeMsg(t, msgs)
	if resumption := geminiSetupResumption(t, first); first.conn != 0 || resumption["handle"] != nil {
		t.Fatalf("first setup should start a new session: %#v", first.msg)
	}
	second := nextGeminiResumeMsg(t, msgs)
	if resumption := geminiSetupResumption(t, second); second.conn != 1 || resumption["handle"] != "handle-1" {
		t.Fatalf("second setup should resume handle-1: conn=%d %#v", second.conn, second.msg)
	}
	if err := session.SendText(context.Background(), "after resume"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	text := nextGeminiResumeMsg(t, msgs)
	rt, _ := text.msg["realtimeInput"].(map[string]any)
	if text.conn != 1 || rt["text"] != "after resume" {
		t.Fatalf("text should go to the new connection: conn=%d %#v", text.conn, text.msg)
	}
}

func TestGeminiResumesAfterDropAndCancelsLostCalls(t *testing.T) {
	wsURL, msgs := newGeminiResumeServer(t,
		func(conn *websocket.Conn) {
			_ = conn.WriteJSON(map[string]any{
				"sessionResumptionUpdate": map[string]any{"newHandle": "handle-1", "resumable": true},
			})
			_ = conn.WriteJSON(map[string]any{
				"toolCall": map[string]any{
					"functionCalls": []map[string]any{{"id": "call_9", "name": "click"}},
				},
			})
			_ = conn.WriteJSON(map[string]any{
				"sessionResumptionUpdate": map[string]any{"newHandle": "", "resumable": false},
			})
			_ = conn.Close() // unannounced drop
		},
		func(*websocket.Conn) {},
	)
	events := make(chan live.Event, 16)
	session, err := NewGeminiAdapter().Open(context.Background(), live.Config{
		Provider: "gemini", APIKey: "k", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()

	_ = nextGeminiResumeMsg(t, msgs) // first setup
	second := nextGeminiResumeMsg(t, msgs)
	if resumption := geminiSetupResumption(t, second); second.conn != 1 || resumption["handle"] != "handle-1" {
		t.Fatalf("second setup should resume the last resumable handle: conn=%d %#v", second.conn, second.msg)
	}

	wantTypes := []string{live.EventToolCall, live.EventToolCancelled, live.EventTurnEnd}
	for i, want := range wantTypes {
		select {
		case ev := <-events:
			if ev.Type != want {
				t.Fatalf("event %d = %+v, want %s", i, ev, want)
			}
			if ev.Type == live.EventToolCancelled && (len(ev.CallIDs) != 1 || ev.CallIDs[0] != "call_9") {
				t.Fatalf("unexpected cancelled calls: %+v", ev)
			}
			if ev.Type == live.EventTurnEnd && ev.Reason != "interrupted" {
				t.Fatalf("unexpected turn end: %+v", ev)
			}
		case <-time.After(3 * time.Second):
			t.Fatalf("timed out waiting for event %d (%s)", i, want)
		}
	}

	// The lost call's late result is dropped; the next message is the text.
	if err := session.SendToolResult(context.Background(), live.ToolResult{CallID: "call_9", Name: "click", OK: true}); err != nil {
		t.Fatalf("SendToolResult: %v", err)
	}
	if err := session.SendText(context.Background(), "still here"); err != nil {
		t.Fatalf("SendText: %v", err)
	}
	text := nextGeminiResumeMsg(t, msgs)
	rt, _ := text.msg["realtimeInput"].(map[string]any)
	if text.conn != 1 || rt["text"] != "still here" {
		t.Fatalf("expected only the text on the new connection: conn=%d %#v", text.conn, text.msg)
	}
}

func TestGeminiDropWithoutHandleEndsSession(t *testing.T) {
	wsURL, _ := newGeminiResumeServer(t, func(conn *websocket.Conn) { _ = conn.Close() })
	events := make(chan live.Event, 4)
	session, err := NewGeminiAdapter().Open(context.Background(), live.Config{
		Provider: "gemini", APIKey: "k", BaseURL: wsURL,
	}, live.SinkFunc(func(ev live.Event) { events <- ev }))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer func() { _ = session.Close(context.Background()) }()
	select {
	case ev := <-events:
		if ev.Type != live.EventError || ev.Code != live.ErrorNetwork {
			t.Fatalf("unexpected event: %+v", ev)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timed out waiting for the connection error")
	}
}

func TestParseGeminiTimeLeft(t *testing.T) {
	cases := map[string]time.Duration{
		"10s":  10 * time.Second,
		"1.5s": 1500 * time.Millisecond,
		"2m":   2 * time.Minute,
		"":     geminiDefaultGoAway,
		"soon": geminiDefaultGoAway,
	}
	for in, want := range cases {
		if got := parseGeminiTimeLeft(in); got != want {
			t.Errorf("parseGeminiTimeLeft(%q) = %s, want %s", in, got, want)
		}
	}
}
