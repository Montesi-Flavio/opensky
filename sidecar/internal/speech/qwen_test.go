package speech

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"unicode/utf8"
)

func TestQwenTranscriberSendsDashScopeInputAudioRequest(t *testing.T) {
	var gotPath, gotAuth, gotSSE string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotSSE = r.Header.Get("X-DashScope-SSE")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode request: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"output":{"text":" open settings "}}`))
	}))
	defer srv.Close()

	tr, err := NewQwenTranscriber(QwenTranscriberConfig{
		BaseURL:    srv.URL,
		APIKey:     "test-key",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewQwenTranscriber: %v", err)
	}
	pcm := make([]byte, 3200) // 0.1 s at 16 kHz mono
	got, err := tr.Transcribe(context.Background(), AudioClip{PCM: pcm, SampleRate: 16000, Channels: 1, Format: "pcm16"})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if got.Text != "open settings" {
		t.Fatalf("text = %q", got.Text)
	}
	if got.DurationSeconds < 0.099 || got.DurationSeconds > 0.101 {
		t.Fatalf("duration = %v", got.DurationSeconds)
	}
	if gotPath != "/api/v1/services/aigc/multimodal-generation/generation" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer test-key" || gotSSE != "disable" {
		t.Fatalf("auth=%q sse=%q", gotAuth, gotSSE)
	}
	if gotBody["model"] != DefaultQwenASRModel {
		t.Fatalf("model = %#v", gotBody["model"])
	}
	params, _ := gotBody["parameters"].(map[string]any)
	if params["format"] != "wav" || params["sample_rate"] != "16000" {
		t.Fatalf("parameters = %#v", params)
	}
	input, _ := gotBody["input"].(map[string]any)
	messages, _ := input["messages"].([]any)
	if len(messages) != 1 {
		t.Fatalf("messages = %#v", messages)
	}
	message, _ := messages[0].(map[string]any)
	content, _ := message["content"].([]any)
	if message["role"] != "user" || len(content) != 1 {
		t.Fatalf("message = %#v", message)
	}
	part, _ := content[0].(map[string]any)
	audio, _ := part["input_audio"].(map[string]any)
	dataURL, _ := audio["data"].(string)
	if part["type"] != "input_audio" || !strings.HasPrefix(dataURL, "data:audio/wav;base64,") {
		t.Fatalf("content part = %#v", part)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(dataURL, "data:audio/wav;base64,"))
	if err != nil {
		t.Fatalf("decode data URL: %v", err)
	}
	info, _, err := inspectWAVPCM16(raw)
	if err != nil {
		t.Fatalf("inspect WAV: %v", err)
	}
	if info.sampleRate != 16000 || info.channels != 1 || info.dataBytes != len(pcm) {
		t.Fatalf("WAV info = %+v", info)
	}
}

func TestQwenTranscriberAcceptsWAVAndFallsBackToTopLevelText(t *testing.T) {
	var gotSampleRate string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode: %v", err)
		}
		params, _ := body["parameters"].(map[string]any)
		gotSampleRate, _ = params["sample_rate"].(string)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"text":"hello from wav"}`))
	}))
	defer srv.Close()
	tr, err := NewQwenTranscriber(QwenTranscriberConfig{BaseURL: srv.URL, APIKey: "k", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("NewQwenTranscriber: %v", err)
	}
	wav, err := EncodeWAVPCM16(make([]byte, 4800), 24000, 1)
	if err != nil {
		t.Fatalf("EncodeWAVPCM16: %v", err)
	}
	got, err := tr.Transcribe(context.Background(), AudioClip{PCM: wav, Format: "wav"})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if got.Text != "hello from wav" || gotSampleRate != "24000" {
		t.Fatalf("transcript=%+v sampleRate=%q", got, gotSampleRate)
	}
}

func TestQwenTranscriberValidatesAudioAndErrors(t *testing.T) {
	tr, err := NewQwenTranscriber(QwenTranscriberConfig{BaseURL: "http://127.0.0.1", APIKey: "test-key"})
	if err != nil {
		t.Fatalf("NewQwenTranscriber: %v", err)
	}
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: []byte{0, 0}, Format: "mp3"}); err == nil || !strings.Contains(err.Error(), "unsupported audio format") {
		t.Fatalf("expected format error, got %v", err)
	}
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: []byte("not a wav"), Format: "wav"}); err == nil {
		t.Fatalf("expected WAV validation error, got %v", err)
	}
	long := make([]byte, 301*8000*2)
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: long, SampleRate: 8000, Channels: 1, Format: "pcm16"}); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("expected duration error, got %v", err)
	}
	tooBig := make([]byte, maxQwenASRBytes+2)
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: tooBig, SampleRate: 16000, Channels: 1, Format: "pcm16"}); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected size error, got %v", err)
	}

	cases := []struct {
		status int
		body   string
		want   []string
	}{
		{http.StatusBadRequest, `{"message":"bad audio"}`, []string{"400", "audio format"}},
		{http.StatusUnauthorized, `{"message":"bad key"}`, []string{"401", "workspace ID and region"}},
		{http.StatusTooManyRequests, `{"message":"busy"}`, []string{"429", "rate limit"}},
		{http.StatusServiceUnavailable, `{"message":"busy"}`, []string{"503", "retry later"}},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, tc.body, tc.status)
		}))
		client, err := NewQwenTranscriber(QwenTranscriberConfig{BaseURL: srv.URL, APIKey: "test-key", HTTPClient: srv.Client()})
		if err != nil {
			srv.Close()
			t.Fatalf("NewQwenTranscriber: %v", err)
		}
		_, err = client.Transcribe(context.Background(), AudioClip{PCM: []byte{0, 0}, SampleRate: 16000, Format: "pcm16"})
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

	noKey, err := NewQwenTranscriber(QwenTranscriberConfig{BaseURL: "http://127.0.0.1"})
	if err != nil {
		t.Fatalf("NewQwenTranscriber no key: %v", err)
	}
	_, err = noKey.Transcribe(context.Background(), AudioClip{PCM: []byte{0, 0}})
	if err == nil || !strings.Contains(err.Error(), "API key") || !strings.Contains(err.Error(), "ICODE_DIVE_QWEN_API_KEY") {
		t.Fatalf("expected API key error, got %v", err)
	}
}

func qwenSSEEvent(payload map[string]any) string {
	data, _ := json.Marshal(payload)
	return "event: result\ndata: " + string(data) + "\n\n"
}

func qwenSSEAudioEvent(pcm []byte) string {
	return qwenSSEEvent(map[string]any{
		"output": map[string]any{
			"type":  "sentence-synthesis",
			"audio": map[string]any{"data": base64.StdEncoding.EncodeToString(pcm)},
		},
	})
}

func TestQwenSynthesizerSSERequestAndPCM(t *testing.T) {
	pcmA := []byte{0x01, 0x02, 0x03, 0x04}
	pcmB := []byte{0x05, 0x06}
	var gotPath, gotAuth, gotSSE, gotAccept string
	var gotBody map[string]any
	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotSSE = r.Header.Get("X-DashScope-SSE")
		gotAccept = r.Header.Get("Accept")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, qwenSSEEvent(map[string]any{"output": map[string]any{"type": "sentence-begin"}}))
		_, _ = fmt.Fprint(w, "data: [DONE]\n\n")
		_, _ = fmt.Fprint(w, qwenSSEAudioEvent(pcmA))
		_, _ = fmt.Fprint(w, qwenSSEAudioEvent(pcmB))
		_, _ = fmt.Fprint(w, qwenSSEEvent(map[string]any{"output": map[string]any{"type": "sentence-end"}}))
	}))
	defer srv.Close()

	synth, err := NewQwenSynthesizer(QwenSynthesizerConfig{
		BaseURL:    srv.URL,
		APIKey:     "test-key",
		VoiceID:    "longanhuan_v3.1",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewQwenSynthesizer: %v", err)
	}
	got, err := synth.Synthesize(context.Background(), "Hello from Qwen.")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if requests != 1 {
		t.Fatalf("requests = %d", requests)
	}
	if gotPath != "/api/v1/services/audio/tts/SpeechSynthesizer" {
		t.Fatalf("path = %q", gotPath)
	}
	if gotAuth != "Bearer test-key" || gotSSE != "enable" || gotAccept != "text/event-stream" {
		t.Fatalf("auth=%q sse=%q accept=%q", gotAuth, gotSSE, gotAccept)
	}
	if gotBody["model"] != DefaultQwenTTSModel {
		t.Fatalf("model = %#v", gotBody["model"])
	}
	input, _ := gotBody["input"].(map[string]any)
	if input["text"] != "Hello from Qwen." || input["voice"] != "longanhuan_v3.1" || input["format"] != "pcm" || input["sample_rate"] != float64(24000) {
		t.Fatalf("input = %#v", input)
	}
	if string(got.PCM) != string(append(pcmA, pcmB...)) || got.SampleRate != 24000 || got.Channels != 1 {
		t.Fatalf("audio = %+v", got)
	}
}

func TestQwenSynthesizerSplitsLongText(t *testing.T) {
	var texts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Input struct {
				Text string `json:"text"`
			} `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("decode: %v", err)
		}
		texts = append(texts, body.Input.Text)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, qwenSSEAudioEvent([]byte{0x01, 0x02}))
	}))
	defer srv.Close()
	synth, err := NewQwenSynthesizer(QwenSynthesizerConfig{BaseURL: srv.URL, APIKey: "k", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("NewQwenSynthesizer: %v", err)
	}
	long := strings.Repeat("a", 2500)
	got, err := synth.Synthesize(context.Background(), long)
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if len(texts) != 2 || len(texts[0]) != 2000 || len(texts[1]) != 500 {
		t.Fatalf("chunks = %d lengths=%v", len(texts), func() []int {
			out := make([]int, len(texts))
			for i := range texts {
				out[i] = len(texts[i])
			}
			return out
		}())
	}
	if len(got.PCM) != 4 {
		t.Fatalf("PCM length = %d", len(got.PCM))
	}
}

func TestSplitQwenTTSTextPrefersSentenceBoundary(t *testing.T) {
	text := "你好。世界。测试。"
	chunks := splitQwenTTSText(text, 8)
	if len(chunks) < 2 {
		t.Fatalf("expected multiple chunks, got %#v", chunks)
	}
	for _, chunk := range chunks {
		if qwenTTSCountedChars(chunk) > 8 {
			t.Fatalf("chunk %q exceeds limit", chunk)
		}
		if !utf8.ValidString(chunk) {
			t.Fatalf("chunk is not valid UTF-8")
		}
	}
	if strings.Join(chunks, "") != text {
		t.Fatalf("joined chunks = %q", strings.Join(chunks, ""))
	}
	// A sentence terminator must win over a later space.
	chunks = splitQwenTTSText("First sentence. Second sentence continues", 25)
	if len(chunks) != 2 || chunks[0] != "First sentence." {
		t.Fatalf("sentence boundary not preferred: %#v", chunks)
	}
}

func qwenTTSCountedChars(text string) int {
	total := 0
	for _, r := range text {
		if r >= 0x4e00 && r <= 0x9fff {
			total += 2
		} else {
			total++
		}
	}
	return total
}

func TestQwenSynthesizerErrors(t *testing.T) {
	noKey, err := NewQwenSynthesizer(QwenSynthesizerConfig{BaseURL: "http://127.0.0.1"})
	if err != nil {
		t.Fatalf("NewQwenSynthesizer: %v", err)
	}
	if _, err := noKey.Synthesize(context.Background(), "hi"); err == nil || !strings.Contains(err.Error(), "API key") || !strings.Contains(err.Error(), "ICODE_DIVE_QWEN_API_KEY") {
		t.Fatalf("expected API key error, got %v", err)
	}
	empty, err := NewQwenSynthesizer(QwenSynthesizerConfig{BaseURL: "http://127.0.0.1", APIKey: "k"})
	if err != nil {
		t.Fatalf("NewQwenSynthesizer: %v", err)
	}
	if _, err := empty.Synthesize(context.Background(), "   "); err == nil || !strings.Contains(err.Error(), "empty text") {
		t.Fatalf("expected empty text error, got %v", err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, qwenSSEEvent(map[string]any{"code": "InvalidParameter", "message": "bad voice"}))
	}))
	defer srv.Close()
	synth, err := NewQwenSynthesizer(QwenSynthesizerConfig{BaseURL: srv.URL, APIKey: "k", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("NewQwenSynthesizer: %v", err)
	}
	if _, err := synth.Synthesize(context.Background(), "hi"); err == nil || !strings.Contains(err.Error(), "InvalidParameter") {
		t.Fatalf("expected SSE code error, got %v", err)
	}

	odd := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, qwenSSEAudioEvent([]byte{0x01, 0x02, 0x03}))
	}))
	defer odd.Close()
	synthOdd, err := NewQwenSynthesizer(QwenSynthesizerConfig{BaseURL: odd.URL, APIKey: "k", HTTPClient: odd.Client()})
	if err != nil {
		t.Fatalf("NewQwenSynthesizer: %v", err)
	}
	if _, err := synthOdd.Synthesize(context.Background(), "hi"); err == nil || !strings.Contains(err.Error(), "odd PCM16") {
		t.Fatalf("expected odd PCM error, got %v", err)
	}

	nonSSE := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"code":"InvalidParameter","message":"bad voice"}`))
	}))
	defer nonSSE.Close()
	synthNonSSE, err := NewQwenSynthesizer(QwenSynthesizerConfig{BaseURL: nonSSE.URL, APIKey: "k", HTTPClient: nonSSE.Client()})
	if err != nil {
		t.Fatalf("NewQwenSynthesizer: %v", err)
	}
	if _, err := synthNonSSE.Synthesize(context.Background(), "hi"); err == nil || !strings.Contains(err.Error(), "expected SSE") {
		t.Fatalf("expected SSE content-type error, got %v", err)
	}

	cases := []struct {
		status int
		want   string
	}{
		{http.StatusBadRequest, "HTTP 400"},
		{http.StatusUnauthorized, "workspace ID and region"},
		{http.StatusTooManyRequests, "rate limit"},
		{http.StatusServiceUnavailable, "retry later"},
	}
	for _, tc := range cases {
		httpErr := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, `{"message":"err"}`, tc.status)
		}))
		client, err := NewQwenSynthesizer(QwenSynthesizerConfig{BaseURL: httpErr.URL, APIKey: "k", HTTPClient: httpErr.Client()})
		if err != nil {
			httpErr.Close()
			t.Fatalf("NewQwenSynthesizer: %v", err)
		}
		_, err = client.Synthesize(context.Background(), "hi")
		httpErr.Close()
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("status %d error = %v, want %q", tc.status, err, tc.want)
		}
	}
}
