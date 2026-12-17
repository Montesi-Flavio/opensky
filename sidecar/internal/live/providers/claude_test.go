package providers

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

// claudeFake serves scripted Messages API streams, one per request.
type claudeFake struct {
	t       *testing.T
	mu      sync.Mutex
	bodies  []map[string]any
	headers []http.Header
	replies []func(w http.ResponseWriter)
}

func (f *claudeFake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	raw, _ := io.ReadAll(r.Body)
	var body map[string]any
	if err := json.Unmarshal(raw, &body); err != nil {
		f.t.Errorf("request body is not JSON: %v", err)
	}
	f.mu.Lock()
	idx := len(f.bodies)
	f.bodies = append(f.bodies, body)
	f.headers = append(f.headers, r.Header.Clone())
	var reply func(http.ResponseWriter)
	if idx < len(f.replies) {
		reply = f.replies[idx]
	}
	f.mu.Unlock()
	if reply == nil {
		http.Error(w, `{"type":"error","error":{"type":"invalid_request_error","message":"unexpected request"}}`, http.StatusBadRequest)
		return
	}
	reply(w)
}

func (f *claudeFake) body(i int) map[string]any {
	f.mu.Lock()
	defer f.mu.Unlock()
	if i >= len(f.bodies) {
		f.t.Fatalf("request %d was not sent (got %d)", i, len(f.bodies))
	}
	return f.bodies[i]
}

func sse(events ...string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, data := range events {
			var head struct {
				Type string `json:"type"`
			}
			_ = json.Unmarshal([]byte(data), &head)
			fmt.Fprintf(w, "event: %s\ndata: %s\n\n", head.Type, data)
		}
	}
}

func textReply(id, text, stop string) func(http.ResponseWriter) {
	half := len(text) / 2
	return sse(
		`{"type":"message_start","message":{"id":"`+id+`","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":12,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+quote(text[:half])+`}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":`+quote(text[half:])+`}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"message_delta","delta":{"stop_reason":"`+stop+`","stop_sequence":null},"usage":{"output_tokens":7}}`,
		`{"type":"message_stop"}`,
	)
}

func toolReply(id, callID, name, input string) func(http.ResponseWriter) {
	return sse(
		`{"type":"message_start","message":{"id":"`+id+`","type":"message","role":"assistant","model":"claude-opus-5-5","content":[],"stop_reason":null,"stop_sequence":null,"usage":{"input_tokens":20,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"Clicking it."}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"`+callID+`","name":"`+name+`","input":{}}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":`+quote(input)+`}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use","stop_sequence":null},"usage":{"output_tokens":30}}`,
		`{"type":"message_stop"}`,
	)
}

func quote(s string) string {
	out, _ := json.Marshal(s)
	return string(out)
}

type eventLog struct {
	mu     sync.Mutex
	events []live.Event
	ch     chan live.Event
}

func newEventLog() *eventLog { return &eventLog{ch: make(chan live.Event, 256)} }

func (l *eventLog) Emit(ev live.Event) {
	l.mu.Lock()
	l.events = append(l.events, ev)
	l.mu.Unlock()
	l.ch <- ev
}

func (l *eventLog) waitFor(t *testing.T, match func(live.Event) bool) live.Event {
	t.Helper()
	timeout := time.After(5 * time.Second)
	for {
		select {
		case ev := <-l.ch:
			if match(ev) {
				return ev
			}
		case <-timeout:
			l.mu.Lock()
			defer l.mu.Unlock()
			t.Fatalf("timed out waiting for event; got %+v", l.events)
		}
	}
}

func openClaude(t *testing.T, fake *claudeFake, stt speechToText) (live.Session, *eventLog) {
	t.Helper()
	server := httptest.NewServer(fake)
	t.Cleanup(server.Close)
	adapter := &ClaudeAdapter{newSTT: func() speechToText { return stt }}
	if stt == nil {
		adapter.newSTT = nil
	}
	log := newEventLog()
	sess, err := adapter.Open(context.Background(), live.Config{
		Provider: "claude",
		APIKey:   "test-key",
		BaseURL:  server.URL,
		Tools: []model.ToolDefinition{{
			Name:        "click",
			Description: "Click a point",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{"x": map[string]any{"type": "integer"}},
				"required":             []any{"x"},
				"additionalProperties": false,
			},
		}},
	}, log)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = sess.Close(context.Background()) })
	return sess, log
}

func TestClaudeTextTurnStreamsReplyWithScreenshot(t *testing.T) {
	fake := &claudeFake{t: t, replies: []func(http.ResponseWriter){textReply("msg_1", "Hello there", "end_turn")}}
	sess, log := openClaude(t, fake, nil)

	if err := sess.SendFrame(context.Background(), live.ImageFrame{JPEG: []byte{0xff, 0xd8, 0xff}, Hash: "h1"}); err != nil {
		t.Fatal(err)
	}
	if err := sess.SendText(context.Background(), "what is on screen?"); err != nil {
		t.Fatal(err)
	}
	delta := log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventOutputText && ev.Delta != "" })
	if delta.Delta != "Hello" {
		t.Fatalf("first delta = %q", delta.Delta)
	}
	final := log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventOutputText && ev.Final })
	if final.Text != "Hello there" {
		t.Fatalf("final text = %q", final.Text)
	}
	log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventTurnEnd && ev.Reason == "completed" })

	body := fake.body(0)
	if body["model"] != claudeDefaultModel {
		t.Fatalf("model = %v", body["model"])
	}
	if body["fallbacks"] != "default" {
		t.Fatalf("fallbacks = %v", body["fallbacks"])
	}
	if !strings.Contains(fake.headers[0].Get("anthropic-beta"), "server-side-fallback-2026-07-01") {
		t.Fatalf("beta header = %q", fake.headers[0].Get("anthropic-beta"))
	}
	tools := body["tools"].([]any)
	tool := tools[0].(map[string]any)
	schema := tool["input_schema"].(map[string]any)
	if tool["eager_input_streaming"] != true || schema["additionalProperties"] != false {
		t.Fatalf("tool = %v", tool)
	}
	content := lastUserContent(t, body)
	if len(content) != 2 || content[0]["type"] != "text" || content[1]["type"] != "image" {
		t.Fatalf("user content = %v", content)
	}
}

func TestClaudeToolCallRoundTrip(t *testing.T) {
	fake := &claudeFake{t: t, replies: []func(http.ResponseWriter){
		toolReply("msg_1", "toolu_1", "click", `{"x":5}`),
		textReply("msg_2", "Done.", "end_turn"),
	}}
	sess, log := openClaude(t, fake, nil)

	_ = sess.SendFrame(context.Background(), live.ImageFrame{JPEG: []byte{1}, Hash: "before"})
	_ = sess.SendText(context.Background(), "click the button")
	call := log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventToolCall })
	if call.CallID != "toolu_1" || call.Name != "click" || string(call.Arguments) != `{"x":5}` {
		t.Fatalf("tool call = %+v", call)
	}
	// The bridge captures a new frame after an action, then sends the result.
	_ = sess.SendFrame(context.Background(), live.ImageFrame{JPEG: []byte{2}, Hash: "after"})
	if err := sess.SendToolResult(context.Background(), live.ToolResult{CallID: "toolu_1", OK: true, Output: "clicked"}); err != nil {
		t.Fatal(err)
	}
	log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventTurnEnd })

	body := fake.body(1)
	messages := body["messages"].([]any)
	if len(messages) != 3 {
		t.Fatalf("second request has %d messages", len(messages))
	}
	assistant := messages[1].(map[string]any)["content"].([]any)
	if assistant[1].(map[string]any)["type"] != "tool_use" {
		t.Fatalf("assistant turn = %v", assistant)
	}
	content := lastUserContent(t, body)
	if content[0]["type"] != "tool_result" || content[0]["tool_use_id"] != "toolu_1" || content[1]["type"] != "image" {
		t.Fatalf("tool result turn = %v", content)
	}
}

func TestClaudeInvalidToolInputIsAnsweredWithoutRunning(t *testing.T) {
	fake := &claudeFake{t: t, replies: []func(http.ResponseWriter){
		toolReply("msg_1", "toolu_1", "click", `[1,2]`),
		textReply("msg_2", "Retrying.", "end_turn"),
	}}
	sess, log := openClaude(t, fake, nil)
	_ = sess.SendText(context.Background(), "click")
	log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventTurnEnd })
	for _, ev := range log.events {
		if ev.Type == live.EventToolCall {
			t.Fatalf("an invalid tool call reached the bridge: %+v", ev)
		}
	}
	content := lastUserContent(t, fake.body(1))
	if content[0]["is_error"] != true {
		t.Fatalf("tool result = %v", content[0])
	}
}

func TestClaudeAuthErrorIsFatal(t *testing.T) {
	fake := &claudeFake{t: t, replies: []func(http.ResponseWriter){func(w http.ResponseWriter) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`))
	}}}
	sess, log := openClaude(t, fake, nil)
	_ = sess.SendText(context.Background(), "hi")
	ev := log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventError })
	if ev.Code != live.ErrorAuth || ev.Retryable {
		t.Fatalf("error = %+v", ev)
	}
}

type fakeSTT struct{ calls chan int }

func (f *fakeSTT) Transcribe(_ context.Context, pcm []byte) (string, error) {
	f.calls <- len(pcm)
	return "open the settings", nil
}

func TestClaudeVoiceUtteranceBecomesAUserTurn(t *testing.T) {
	fake := &claudeFake{t: t, replies: []func(http.ResponseWriter){textReply("msg_1", "Opening.", "end_turn")}}
	stt := &fakeSTT{calls: make(chan int, 1)}
	sess, log := openClaude(t, fake, stt)

	for _, frame := range speechFrames(500, 600, 1000) {
		if err := sess.SendAudio(context.Background(), live.AudioFrame{PCM: frame, SampleRate: sttSampleRate}); err != nil {
			t.Fatal(err)
		}
	}
	select {
	case <-stt.calls:
	case <-time.After(5 * time.Second):
		t.Fatal("no utterance was transcribed")
	}
	transcript := log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventInputTranscript })
	if transcript.Text != "open the settings" || !transcript.Final {
		t.Fatalf("transcript = %+v", transcript)
	}
	log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventTurnEnd })
	content := lastUserContent(t, fake.body(0))
	if content[0]["text"] != "open the settings" {
		t.Fatalf("user content = %v", content)
	}
}

func TestClaudeVoiceWithoutWhisperWarnsOnce(t *testing.T) {
	sess, log := openClaude(t, &claudeFake{t: t}, nil)
	frame := make([]byte, 640)
	for i := 0; i < 3; i++ {
		_ = sess.SendAudio(context.Background(), live.AudioFrame{PCM: frame, SampleRate: sttSampleRate})
	}
	ev := log.waitFor(t, func(ev live.Event) bool { return ev.Type == live.EventError })
	if ev.Code != live.ErrorMedia || !ev.Retryable || !strings.Contains(ev.Message, envWhisperBin) {
		t.Fatalf("warning = %+v", ev)
	}
	time.Sleep(50 * time.Millisecond)
	if n := len(log.ch); n != 0 {
		t.Fatalf("%d more events after the first warning", n)
	}
}

func TestSegmenterCutsOneUtterance(t *testing.T) {
	var g segmenter
	var got [][]byte
	for _, frame := range speechFrames(500, 600, 1000) {
		if out := g.feed(frame); out != nil {
			got = append(got, out)
		}
	}
	if len(got) != 1 {
		t.Fatalf("got %d utterances", len(got))
	}
	ms := len(got[0]) / sttBytesPerMs
	if ms < 600 || ms > 600+sttPreRollMs+sttEndSilenceMs+40 {
		t.Fatalf("utterance is %d ms", ms)
	}
	// A short click is not speech.
	var h segmenter
	for _, frame := range speechFrames(500, 100, 1000) {
		if out := h.feed(frame); out != nil {
			t.Fatal("a 100 ms noise was taken as speech")
		}
	}
}

// speechFrames returns 20 ms frames: quiet, a 440 Hz tone, then quiet.
func speechFrames(quietMs, toneMs, tailMs int) [][]byte {
	var frames [][]byte
	sample := 0
	add := func(ms int, amp float64) {
		for i := 0; i < ms/20; i++ {
			frame := make([]byte, 20*sttBytesPerMs)
			for j := 0; j < len(frame)/2; j++ {
				v := amp * math.Sin(2*math.Pi*440*float64(sample)/sttSampleRate)
				if amp == 0 {
					v = float64((sample*7919)%61 - 30) // faint noise
				}
				binary.LittleEndian.PutUint16(frame[2*j:], uint16(int16(v)))
				sample++
			}
			frames = append(frames, frame)
		}
	}
	add(quietMs, 0)
	add(toneMs, 8000)
	add(tailMs, 0)
	return frames
}

func lastUserContent(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	messages := body["messages"].([]any)
	last := messages[len(messages)-1].(map[string]any)
	if last["role"] != "user" {
		t.Fatalf("last message role = %v", last["role"])
	}
	raw := last["content"].([]any)
	out := make([]map[string]any, len(raw))
	for i, block := range raw {
		out[i] = block.(map[string]any)
	}
	return out
}
