package main

import (
	"encoding/base64"
	"encoding/json"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
)

func decodeLiveEvent(t *testing.T, msg wireMessage) live.Event {
	t.Helper()
	if msg.JSONRPC != rpc.JSONRPCVersion || msg.Method != "live.event" || len(msg.ID) != 0 {
		t.Fatalf("unexpected live notification: %+v", msg)
	}
	var ev live.Event
	if err := json.Unmarshal(msg.Params, &ev); err != nil {
		t.Fatalf("unmarshal live event: %v", err)
	}
	return ev
}

func TestSidecarLiveProvidersListAndStartStop(t *testing.T) {
	h := newHarness(t, model.NewMockModel(), desktop.NewMockBridge())

	h.send(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "live.providers.list"})
	msg := h.nextMessage()
	if string(msg.ID) != "1" || msg.Error != nil {
		t.Fatalf("unexpected providers response: %+v", msg)
	}
	var list struct {
		Providers []live.ProviderInfo `json:"providers"`
	}
	if err := json.Unmarshal(msg.Result, &list); err != nil {
		t.Fatalf("unmarshal providers: %v", err)
	}
	if len(list.Providers) != 1 || list.Providers[0].ID != "mock" {
		t.Fatalf("unexpected providers: %+v", list.Providers)
	}
	if list.Providers[0].Capabilities.VideoMode != live.VideoModeFrames {
		t.Fatalf("unexpected capabilities: %+v", list.Providers[0].Capabilities)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "live.start",
		"params": map[string]any{
			"provider": "mock",
			"video":    map[string]any{"enabled": true, "fps": 1},
		},
	})
	var start live.StartResult
	gotConnecting, gotReady, gotListening := false, false, false
	gotStartResp := false
	deadline := time.Now().Add(2 * time.Second)
	for !gotStartResp || !gotListening {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for live.start; resp=%v listening=%v", gotStartResp, gotListening)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "2" || msg.Error != nil {
				t.Fatalf("unexpected live.start response: %+v", msg)
			}
			if err := json.Unmarshal(msg.Result, &start); err != nil {
				t.Fatalf("unmarshal start: %v", err)
			}
			gotStartResp = true
			continue
		}
		ev := decodeLiveEvent(t, msg)
		if ev.SessionID != "live_1" {
			t.Fatalf("event session = %q", ev.SessionID)
		}
		if ev.Type == live.EventState {
			switch ev.State {
			case live.StateConnecting:
				gotConnecting = true
			case live.StateReady:
				gotReady = true
			case live.StateListening:
				gotListening = true
			}
		}
	}
	if start.SessionID != "live_1" || start.State != live.StateConnecting || start.Model != "mock-live" {
		t.Fatalf("unexpected start result: %+v", start)
	}
	if !gotConnecting || !gotReady {
		t.Fatalf("missing initial states: connecting=%v ready=%v", gotConnecting, gotReady)
	}

	// Text input produces normalized transcript + text + turn end events.
	h.send(map[string]any{
		"jsonrpc": "2.0",
		"method":  "live.text",
		"params":  map[string]any{"sessionId": "live_1", "text": "hello from test"},
	})
	gotTranscript, gotText, gotTurn := false, false, false
	deadline = time.Now().Add(2 * time.Second)
	for !gotTurn {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for turn; transcript=%v text=%v", gotTranscript, gotText)
		}
		ev := decodeLiveEvent(t, h.nextMessage())
		switch ev.Type {
		case live.EventInputTranscript:
			if ev.Final && ev.Text == "hello from test" && ev.Role == "user" {
				gotTranscript = true
			}
		case live.EventOutputText:
			if ev.Delta == "reply to: hello from test" {
				gotText = true
			}
		case live.EventTurnEnd:
			gotTurn = true
		}
	}
	if !gotTranscript || !gotText {
		t.Fatalf("missing text events: transcript=%v text=%v", gotTranscript, gotText)
	}

	// Audio frames through the RPC notification path.
	pcm := base64.StdEncoding.EncodeToString(make([]byte, 640))
	for i := 1; i <= 10; i++ {
		h.send(map[string]any{
			"jsonrpc": "2.0",
			"method":  "live.audio",
			"params": map[string]any{
				"sessionId":   "live_1",
				"seq":         i,
				"pcm":         pcm,
				"sampleRate":  16000,
				"timestampMs": int64(i) * 20,
			},
		})
	}
	gotPartial := false
	deadline = time.Now().Add(2 * time.Second)
	for !gotPartial {
		if time.Now().After(deadline) {
			t.Fatal("timed out waiting for audio partial event")
		}
		ev := decodeLiveEvent(t, h.nextMessage())
		if ev.Type == live.EventInputTranscript && !ev.Final && ev.Text == "mock live" {
			gotPartial = true
		}
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "live.stop",
		"params":  map[string]any{"sessionId": "live_1"},
	})
	gotStopResp, gotClosed := false, false
	deadline = time.Now().Add(2 * time.Second)
	for !gotStopResp || !gotClosed {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for live.stop; resp=%v closed=%v", gotStopResp, gotClosed)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "3" || msg.Error != nil {
				t.Fatalf("unexpected live.stop response: %+v", msg)
			}
			res := resultMap(t, msg)
			if res["ok"] != true {
				t.Fatalf("unexpected live.stop result: %#v", res)
			}
			gotStopResp = true
			continue
		}
		ev := decodeLiveEvent(t, msg)
		if ev.Type == live.EventClosed {
			gotClosed = true
		}
	}
}

func TestSidecarLiveRPCMethodsAndErrors(t *testing.T) {
	h := newHarness(t, model.NewMockModel(), desktop.NewMockBridge())

	// Unknown provider -> invalid params.
	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "live.start",
		"params":  map[string]any{"provider": "nope"},
	})
	msg := h.nextMessage()
	if string(msg.ID) != "1" || msg.Error == nil || msg.Error.Code != rpc.CodeInvalidParams {
		t.Fatalf("unexpected unknown-provider response: %+v", msg)
	}

	// Start a session, then a second start returns live_busy.
	h.send(map[string]any{"jsonrpc": "2.0", "id": 2, "method": "live.start", "params": map[string]any{"provider": "mock"}})
	msg = h.nextMessage()
	for len(msg.ID) == 0 || string(msg.ID) != "2" {
		if len(msg.ID) > 0 {
			t.Fatalf("unexpected response while waiting for start: %+v", msg)
		}
		msg = h.nextMessage()
	}
	if msg.Error != nil {
		t.Fatalf("unexpected start response: %+v", msg)
	}
	h.send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "live.start", "params": map[string]any{"provider": "mock"}})
	msg = h.nextMessage()
	for len(msg.ID) == 0 {
		msg = h.nextMessage()
	}
	if string(msg.ID) != "3" || msg.Error == nil || msg.Error.Code != rpc.CodeLiveBusy {
		t.Fatalf("unexpected busy response: %+v", msg)
	}

	// Wrong session -> live_not_found.
	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "live.audio",
		"params":  map[string]any{"sessionId": "missing", "seq": 1, "pcm": base64.StdEncoding.EncodeToString([]byte{0, 0})},
	})
	msg = h.nextMessage()
	for len(msg.ID) == 0 {
		msg = h.nextMessage()
	}
	if string(msg.ID) != "4" || msg.Error == nil || msg.Error.Code != rpc.CodeLiveNotFound {
		t.Fatalf("unexpected wrong-session response: %+v", msg)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "live.audio",
		"params":  map[string]any{"sessionId": "live_1", "seq": 1, "pcm": "not-base64!"},
	})
	msg = h.nextMessage()
	for len(msg.ID) == 0 {
		msg = h.nextMessage()
	}
	if string(msg.ID) != "5" || msg.Error == nil || msg.Error.Code != rpc.CodeInvalidParams {
		t.Fatalf("unexpected bad-base64 response: %+v", msg)
	}

	h.send(map[string]any{"jsonrpc": "2.0", "id": 6, "method": "live.interrupt", "params": map[string]any{"sessionId": "live_1"}})
	msg = h.nextMessage()
	for len(msg.ID) == 0 {
		msg = h.nextMessage()
	}
	if string(msg.ID) != "6" || msg.Error != nil {
		t.Fatalf("unexpected interrupt response: %+v", msg)
	}

	h.send(map[string]any{"jsonrpc": "2.0", "id": 7, "method": "live.stop", "params": map[string]any{"sessionId": "live_1"}})
	gotStop := false
	for !gotStop {
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "7" || msg.Error != nil {
				t.Fatalf("unexpected stop response: %+v", msg)
			}
			gotStop = true
		}
	}
}
