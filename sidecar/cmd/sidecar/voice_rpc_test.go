package main

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/config"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/voice"
)

func decodeVoiceEvent(t *testing.T, msg wireMessage) voice.Event {
	t.Helper()
	if msg.JSONRPC != rpc.JSONRPCVersion || msg.Method != "voice.event" || len(msg.ID) != 0 {
		t.Fatalf("unexpected voice notification: %+v", msg)
	}
	var ev voice.Event
	if err := json.Unmarshal(msg.Params, &ev); err != nil {
		t.Fatalf("unmarshal voice event: %v", err)
	}
	return ev
}

func TestSidecarVoiceFlow(t *testing.T) {
	h := newHarness(t, model.NewMockModel(), desktop.NewMockBridge())

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "voice.start",
		"params":  map[string]any{"sampleRate": 16000, "channels": 1, "format": "pcm16"},
	})
	var startResult struct {
		SessionID string `json:"sessionId"`
		State     string `json:"state"`
	}
	gotStartResp := false
	var initEvents []voice.Event
	deadline := time.Now().Add(2 * time.Second)
	for !gotStartResp || len(initEvents) == 0 {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for voice.start; resp=%v events=%+v", gotStartResp, initEvents)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "1" || msg.Error != nil {
				t.Fatalf("unexpected voice.start response: %+v", msg)
			}
			if err := json.Unmarshal(msg.Result, &startResult); err != nil {
				t.Fatalf("unmarshal voice.start result: %v", err)
			}
			gotStartResp = true
			continue
		}
		initEvents = append(initEvents, decodeVoiceEvent(t, msg))
	}
	if startResult.SessionID != "voice_1" || startResult.State != voice.StateListening {
		t.Fatalf("voice.start result = %+v", startResult)
	}
	if initEvents[0].Type != voice.EventState || initEvents[0].State != voice.StateListening || initEvents[0].SessionID != "voice_1" {
		t.Fatalf("initial voice event = %+v", initEvents[0])
	}

	tone := make([]byte, voice.SampleRate*2/2)
	for i := 0; i < len(tone); i += 2 {
		tone[i] = 0x00
		tone[i+1] = 0x40 // 16384
	}
	h.send(map[string]any{
		"jsonrpc": "2.0",
		"method":  "voice.pcm",
		"params": map[string]any{
			"sessionId": startResult.SessionID,
			"seq":       0,
			"pcm":       base64.StdEncoding.EncodeToString(tone),
		},
	})

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "voice.stop",
		"params":  map[string]any{"sessionId": startResult.SessionID},
	})

	gotStopResp := false
	var transcript *voice.Event
	gotIdle := false
	deadline = time.Now().Add(2 * time.Second)
	for !gotStopResp || transcript == nil || !gotIdle {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for voice.stop flow; resp=%v transcript=%+v idle=%v", gotStopResp, transcript, gotIdle)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "2" || msg.Error != nil {
				t.Fatalf("unexpected voice.stop response: %+v", msg)
			}
			res := resultMap(t, msg)
			if res["ok"] != true || res["sessionId"] != "voice_1" {
				t.Fatalf("unexpected voice.stop result: %#v", res)
			}
			gotStopResp = true
			continue
		}
		ev := decodeVoiceEvent(t, msg)
		switch ev.Type {
		case voice.EventTranscript:
			copied := ev
			transcript = &copied
		case voice.EventState:
			if ev.State == voice.StateIdle {
				gotIdle = true
			}
		}
	}
	if transcript.Text != "mock voice task" || !transcript.Final || transcript.SessionID != "voice_1" || transcript.DurationMs <= 0 {
		t.Fatalf("unexpected transcript event: %+v", *transcript)
	}

	// config.get exposes the STT provider/model but not secrets.
	h.send(map[string]any{"jsonrpc": "2.0", "id": 3, "method": "config.get"})
	msg := h.nextMessage()
	if string(msg.ID) != "3" || msg.Error != nil {
		t.Fatalf("unexpected config.get response: %+v", msg)
	}
	cfg := resultMap(t, msg)
	if cfg["sttProvider"] != config.Mode || cfg["sttModel"] != "mock-stt" {
		t.Fatalf("unexpected stt config: %#v", cfg)
	}
}

func TestSidecarVoiceRPCMethodsAndErrors(t *testing.T) {
	h := newHarness(t, model.NewMockModel(), desktop.NewMockBridge())

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "voice.start",
		"params":  map[string]any{"sampleRate": 48000, "channels": 1, "format": "pcm16"},
	})
	resp := h.nextMessage()
	if string(resp.ID) != "1" || resp.Error == nil || resp.Error.Code != rpc.CodeInvalidParams {
		t.Fatalf("unexpected format error response: %+v", resp)
	}
	if code := errorDataCode(t, resp.Error); code != "invalid_params" {
		t.Fatalf("format error data code = %q", code)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      2,
		"method":  "voice.pcm",
		"params":  map[string]any{"sessionId": "voice_missing", "seq": 0, "pcm": "AAAAAA=="},
	})
	resp = h.nextMessage()
	if string(resp.ID) != "2" || resp.Error == nil || resp.Error.Code != rpc.CodeVoiceNotFound {
		t.Fatalf("unexpected missing session response: %+v", resp)
	}
	if code := errorDataCode(t, resp.Error); code != "voice_not_found" {
		t.Fatalf("missing session data code = %q", code)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      3,
		"method":  "voice.pcm",
		"params":  map[string]any{"sessionId": "voice_missing", "seq": 0, "pcm": "not base64!"},
	})
	resp = h.nextMessage()
	if string(resp.ID) != "3" || resp.Error == nil || resp.Error.Code != rpc.CodeInvalidParams {
		t.Fatalf("unexpected invalid base64 response: %+v", resp)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      4,
		"method":  "voice.stop",
		"params":  map[string]any{"sessionId": "voice_missing"},
	})
	resp = h.nextMessage()
	if string(resp.ID) != "4" || resp.Error == nil || resp.Error.Code != rpc.CodeVoiceNotFound {
		t.Fatalf("unexpected stop missing response: %+v", resp)
	}

	// Start a session and verify the busy error maps correctly.
	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      5,
		"method":  "voice.start",
		"params":  map[string]any{"sampleRate": 16000, "channels": 1, "format": "pcm16"},
	})
	gotStart := false
	for !gotStart {
		msg := h.nextMessage()
		if len(msg.ID) == 0 {
			continue
		}
		if string(msg.ID) != "5" || msg.Error != nil {
			t.Fatalf("unexpected voice.start response: %+v", msg)
		}
		gotStart = true
	}
	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      6,
		"method":  "voice.start",
		"params":  map[string]any{"sampleRate": 16000, "channels": 1, "format": "pcm16"},
	})
	var busyResp wireMessage
	for {
		msg := h.nextMessage()
		if string(msg.ID) == "6" {
			busyResp = msg
			break
		}
	}
	if busyResp.Error == nil || busyResp.Error.Code != rpc.CodeVoiceBusy {
		t.Fatalf("unexpected busy response: %+v", busyResp)
	}
	if code := errorDataCode(t, busyResp.Error); code != "voice_busy" {
		t.Fatalf("busy data code = %q", code)
	}

	h.send(map[string]any{
		"jsonrpc": "2.0",
		"id":      7,
		"method":  "voice.cancel",
		"params":  map[string]any{"sessionId": "voice_1"},
	})
	gotCancel := false
	gotIdle := false
	deadline := time.Now().Add(2 * time.Second)
	for !gotCancel || !gotIdle {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for cancel; resp=%v idle=%v", gotCancel, gotIdle)
		}
		msg := h.nextMessage()
		if len(msg.ID) > 0 {
			if string(msg.ID) != "7" || msg.Error != nil {
				t.Fatalf("unexpected cancel response: %+v", msg)
			}
			gotCancel = true
			continue
		}
		ev := decodeVoiceEvent(t, msg)
		if ev.Type == voice.EventState && ev.State == voice.StateIdle {
			gotIdle = true
		}
	}
}

func TestResolveSTTConfig(t *testing.T) {
	cfg := config.Default()

	resolved, transcriber, err := resolveSTTConfig(sttOptions{Provider: "mock"}, cfg)
	if err != nil {
		t.Fatalf("mock resolve: %v", err)
	}
	if transcriber == nil || resolved.STTProvider != config.Mode || resolved.STTModel != "mock-stt" {
		t.Fatalf("mock resolved = %+v transcriber=%T", resolved, transcriber)
	}

	if _, _, err := resolveSTTConfig(sttOptions{Provider: "openai-compatible"}, cfg); err == nil {
		t.Fatal("expected missing base URL error")
	}
	if _, _, err := resolveSTTConfig(sttOptions{Provider: "openai-compatible", BaseURL: "http://127.0.0.1:9/v1"}, cfg); err == nil {
		t.Fatal("expected missing model error")
	}
	resolved, transcriber, err = resolveSTTConfig(sttOptions{
		Provider: "openai-compatible",
		BaseURL:  "http://127.0.0.1:9/v1",
		Model:    "whisper-local",
		APIKey:   "super-secret",
	}, cfg)
	if err != nil {
		t.Fatalf("openai-compatible resolve: %v", err)
	}
	if transcriber == nil || resolved.STTProvider != config.ModeOpenAICompatible ||
		resolved.STTModel != "whisper-local" || resolved.STTBaseURL != "http://127.0.0.1:9/v1" {
		t.Fatalf("resolved = %+v transcriber=%T", resolved, transcriber)
	}

	if _, _, err := resolveSTTConfig(sttOptions{Provider: config.STTModeLocalWhisper}, cfg); err == nil ||
		!strings.Contains(err.Error(), "--whisper-bin") {
		t.Fatalf("local-whisper missing binary error = %v", err)
	}
	if _, _, err := resolveSTTConfig(sttOptions{
		Provider:   config.STTModeLocalWhisper,
		WhisperBin: "whisper-server.exe",
	}, cfg); err == nil || !strings.Contains(err.Error(), "--whisper-model") {
		t.Fatalf("local-whisper missing model error = %v", err)
	}
	if _, _, err := resolveSTTConfig(sttOptions{Provider: "bogus"}, cfg); err == nil {
		t.Fatal("expected unknown provider error")
	}

	var stdout, stderr bytes.Buffer
	code := run([]string{"--stt-provider", "openai-compatible", "--bridge", "mock"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "stt config error") {
		t.Fatalf("run() code=%d stderr=%q", code, stderr.String())
	}

	stdout.Reset()
	stderr.Reset()
	code = run([]string{"--stt-provider", config.STTModeLocalWhisper, "--bridge", "mock"}, strings.NewReader(""), &stdout, &stderr)
	if code != 2 || !strings.Contains(stderr.String(), "--whisper-bin") {
		t.Fatalf("run() local-whisper code=%d stderr=%q", code, stderr.String())
	}
}

func TestSidecarPTTFlagOnNonWindowsIsNonFatal(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("non-Windows warning behavior")
	}
	// On non-Windows platforms the PTT hook is unavailable; startup should
	// still succeed and serve RPC.
	input := strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}` + "\n")
	var stdout, stderr bytes.Buffer
	code := run([]string{"--ptt", "--bridge", "mock"}, input, &stdout, &stderr)
	if code != 0 {
		t.Fatalf("run() code=%d stderr=%q", code, stderr.String())
	}
	if !strings.Contains(stderr.String(), "ptt disabled") {
		t.Fatalf("expected ptt disabled warning, stderr=%q", stderr.String())
	}
	msgs := parseWireLines(t, stdout.String())
	if len(msgs) != 1 || string(msgs[0].ID) != "1" || msgs[0].Error != nil {
		t.Fatalf("unexpected stdout: %s", stdout.String())
	}
}
