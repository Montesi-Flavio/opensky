package speech

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestDeepSeekTranscriberSendsMultipartWAVOnly(t *testing.T) {
	var gotPath, gotAuth, gotContentType, gotFilename string
	var gotFile []byte
	var gotFormValues map[string][]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotContentType = r.Header.Get("Content-Type")
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Errorf("ParseMultipartForm: %v", err)
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		gotFormValues = r.MultipartForm.Value
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile: %v", err)
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		defer file.Close()
		gotFilename = header.Filename
		gotFile, _ = io.ReadAll(file)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"request_id":"req_1","text":"open settings","duration_ms":3200}`))
	}))
	defer srv.Close()

	tr, err := NewDeepSeekTranscriber(DeepSeekTranscriberConfig{
		BaseURL:    srv.URL + "/v1",
		APIKey:     "test-key",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewDeepSeekTranscriber: %v", err)
	}
	pcm := []byte{0, 0, 1, 0, 2, 0, 3, 0}
	got, err := tr.Transcribe(context.Background(), AudioClip{PCM: pcm, SampleRate: 16000, Channels: 1, Format: "pcm16"})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if got.Text != "open settings" || got.DurationSeconds != 3.2 || got.Language != "" {
		t.Fatalf("unexpected transcript: %+v", got)
	}
	if gotPath != "/v1/tools/asr" || gotAuth != "Bearer test-key" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	if !strings.HasPrefix(gotContentType, "multipart/form-data;") {
		t.Fatalf("content-type = %q", gotContentType)
	}
	if gotFilename != "audio.wav" {
		t.Fatalf("filename = %q", gotFilename)
	}
	if len(gotFormValues) != 0 {
		t.Fatalf("DeepSeek ASR accepts file field only, got extra fields: %+v", gotFormValues)
	}
	if len(gotFile) != 44+len(pcm) || string(gotFile[:4]) != "RIFF" || string(gotFile[8:12]) != "WAVE" {
		t.Fatalf("file is not expected WAV: %q", gotFile[:min(len(gotFile), 16)])
	}
	if _, _, err := inspectWAVPCM16(gotFile); err != nil {
		t.Fatalf("inspect WAV: %v", err)
	}
}

func TestDeepSeekTranscriberOffersPassThroughFormats(t *testing.T) {
	var gotFilename, gotMIME, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile: %v", err)
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		gotFilename = header.Filename
		gotMIME = header.Header.Get("Content-Type")
		gotPath = r.URL.Path
		_, _ = w.Write([]byte(`{"request_id":"r","text":"hi","duration_ms":1000}`))
	}))
	defer srv.Close()
	tr, err := NewDeepSeekTranscriber(DeepSeekTranscriberConfig{
		BaseURL:    srv.URL + "/v1/tools/asr",
		APIKey:     "test-key",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewDeepSeekTranscriber: %v", err)
	}
	ogg := []byte("OggS-opus")
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: ogg, Format: "ogg"}); err != nil {
		t.Fatalf("Transcribe ogg: %v", err)
	}
	if gotFilename != "audio.ogg" || gotMIME != "audio/ogg" || gotPath != "/v1/tools/asr" {
		t.Fatalf("filename=%q mime=%q path=%q", gotFilename, gotMIME, gotPath)
	}
}

func TestDeepSeekTranscriberValidatesAudioAndLimits(t *testing.T) {
	tr, err := NewDeepSeekTranscriber(DeepSeekTranscriberConfig{APIKey: "test-key"})
	if err != nil {
		t.Fatalf("NewDeepSeekTranscriber: %v", err)
	}
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: []byte{1, 2}, Format: "mp3"}); err == nil || !strings.Contains(err.Error(), "unsupported audio format") {
		t.Fatalf("expected unsupported format error, got %v", err)
	}
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: []byte{0, 0}, SampleRate: 11025, Format: "pcm16"}); err == nil || !strings.Contains(err.Error(), "unsupported WAV sample rate") {
		t.Fatalf("expected sample rate error, got %v", err)
	}
	// 121 seconds at 8 kHz mono 16-bit: under 8 MiB, over 120 s.
	long := make([]byte, 121*8000*2)
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: long, SampleRate: 8000, Channels: 1, Format: "pcm16"}); err == nil || !strings.Contains(err.Error(), "too long") {
		t.Fatalf("expected duration error, got %v", err)
	}
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: make([]byte, maxDeepSeekASRBytes+2), SampleRate: 16000, Channels: 1, Format: "pcm16"}); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("expected size error, got %v", err)
	}
	if _, err := tr.Transcribe(context.Background(), AudioClip{PCM: []byte("not a wav"), Format: "wav"}); err == nil || !strings.Contains(err.Error(), "WAVE") && !strings.Contains(err.Error(), "WAV") {
		t.Fatalf("expected WAV validation error, got %v", err)
	}
}

func TestDeepSeekTranscriberErrors(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   []string
	}{
		{http.StatusBadRequest, `{"error":{"message":"bad audio"}}`, []string{"400", "16-bit PCM WAV"}},
		{http.StatusRequestTimeout, `{"error":{"message":"upload timeout"}}`, []string{"408", "upload"}},
		{http.StatusRequestEntityTooLarge, `{"error":{"message":"too big"}}`, []string{"413", "8 MiB"}},
		{http.StatusTooManyRequests, `{"error":{"message":"busy"}}`, []string{"429", "too many"}},
		{http.StatusServiceUnavailable, `{"error":{"message":"busy"}}`, []string{"503", "retry later"}},
		{http.StatusGatewayTimeout, `{"error":{"message":"timeout"}}`, []string{"504", "retry later"}},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, tc.body, tc.status)
		}))
		tr, err := NewDeepSeekTranscriber(DeepSeekTranscriberConfig{BaseURL: srv.URL, APIKey: "test-key", HTTPClient: srv.Client()})
		if err != nil {
			srv.Close()
			t.Fatalf("NewDeepSeekTranscriber: %v", err)
		}
		_, err = tr.Transcribe(context.Background(), AudioClip{PCM: []byte{0, 0}, SampleRate: 16000, Format: "pcm16"})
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
	noKey, err := NewDeepSeekTranscriber(DeepSeekTranscriberConfig{})
	if err != nil {
		t.Fatalf("NewDeepSeekTranscriber no key: %v", err)
	}
	_, err = noKey.Transcribe(context.Background(), AudioClip{PCM: []byte{0, 0}})
	if err == nil || !strings.Contains(err.Error(), "API key") || !strings.Contains(err.Error(), "ICODE_DIVE_DEEPSEEK_API_KEY") {
		t.Fatalf("expected API key error, got %v", err)
	}
}

func TestDeepSeekSynthesizerRequestAndRawPCM(t *testing.T) {
	pcm := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06}
	var gotPath, gotAuth, gotAccept, gotMethod string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		gotMethod = r.Method
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "audio/pcm")
		_, _ = w.Write(pcm)
	}))
	defer srv.Close()
	synth, err := NewDeepSeekSynthesizer(DeepSeekSynthesizerConfig{
		BaseURL:    srv.URL + "/v1",
		APIKey:     "test-key",
		VoiceID:    "tide",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewDeepSeekSynthesizer: %v", err)
	}
	got, err := synth.Synthesize(context.Background(), "Hello from DeepSeek.")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if gotPath != "/v1/tools/tts" || gotAuth != "Bearer test-key" || gotMethod != http.MethodPost {
		t.Fatalf("path=%q auth=%q method=%q", gotPath, gotAuth, gotMethod)
	}
	if gotAccept != "audio/pcm" {
		t.Fatalf("accept = %q", gotAccept)
	}
	if gotBody["text"] != "Hello from DeepSeek." || gotBody["voice_id"] != "tide" || gotBody["format"] != "pcm" || gotBody["filter_markdown"] != true {
		t.Fatalf("unexpected body: %#v", gotBody)
	}
	if string(got.PCM) != string(pcm) || got.SampleRate != 24000 || got.Channels != 1 {
		t.Fatalf("unexpected audio: %+v", got)
	}
}

func TestDeepSeekSynthesizerDefaultsAndLimits(t *testing.T) {
	var gotPath string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode: %v", err)
		}
		_, _ = w.Write([]byte{0, 0})
	}))
	defer srv.Close()
	synth, err := NewDeepSeekSynthesizer(DeepSeekSynthesizerConfig{BaseURL: srv.URL, APIKey: "test-key", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("NewDeepSeekSynthesizer: %v", err)
	}
	if _, err := synth.Synthesize(context.Background(), "hi"); err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if gotPath != "/v1/tools/tts" || gotBody["voice_id"] != "stella" {
		t.Fatalf("path=%q body=%#v", gotPath, gotBody)
	}

	if _, err := synth.Synthesize(context.Background(), strings.Repeat("你", 5001)); err == nil || !strings.Contains(err.Error(), "billed characters") {
		t.Fatalf("expected billed character limit error, got %v", err)
	}
	if got := deepSeekTTSCountedChars("你好ab"); got != 6 {
		t.Fatalf("counted chars = %d, want 6", got)
	}
	if _, err := synth.Synthesize(context.Background(), "   "); err == nil || !strings.Contains(err.Error(), "empty text") {
		t.Fatalf("expected empty text error, got %v", err)
	}

	noKey, err := NewDeepSeekSynthesizer(DeepSeekSynthesizerConfig{})
	if err != nil {
		t.Fatalf("NewDeepSeekSynthesizer no key: %v", err)
	}
	_, err = noKey.Synthesize(context.Background(), "hi")
	if err == nil || !strings.Contains(err.Error(), "API key") || !strings.Contains(err.Error(), "ICODE_DIVE_DEEPSEEK_API_KEY") {
		t.Fatalf("expected API key error, got %v", err)
	}
}

func TestDeepSeekSynthesizerErrorsAndTruncatedAudio(t *testing.T) {
	cases := []struct {
		status int
		body   string
		want   []string
	}{
		{http.StatusBadRequest, `{"error":{"message":"content review"}}`, []string{"400", "content review"}},
		{http.StatusTooManyRequests, `{"error":{"message":"busy"}}`, []string{"429", "too many"}},
		{http.StatusServiceUnavailable, `{"error":{"message":"busy"}}`, []string{"503", "retry later"}},
		{http.StatusGatewayTimeout, `{"error":{"message":"timeout"}}`, []string{"504", "retry later"}},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Error(w, tc.body, tc.status)
		}))
		synth, err := NewDeepSeekSynthesizer(DeepSeekSynthesizerConfig{BaseURL: srv.URL, APIKey: "test-key", HTTPClient: srv.Client()})
		if err != nil {
			srv.Close()
			t.Fatalf("NewDeepSeekSynthesizer: %v", err)
		}
		_, err = synth.Synthesize(context.Background(), "hi")
		srv.Close()
		if err == nil {
			t.Fatalf("status %d: expected error", tc.status)
		}
		for _, part := range tc.want {
			if !strings.Contains(err.Error(), part) {
				t.Fatalf("status %d error = %q, want %q", tc.status, err, part)
			}
		}
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "audio/pcm")
		_, _ = w.Write([]byte{1, 2, 3})
	}))
	defer srv.Close()
	synth, err := NewDeepSeekSynthesizer(DeepSeekSynthesizerConfig{BaseURL: srv.URL, APIKey: "test-key", HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("NewDeepSeekSynthesizer: %v", err)
	}
	if _, err := synth.Synthesize(context.Background(), "hi"); err == nil || !strings.Contains(err.Error(), "odd PCM16") {
		t.Fatalf("expected odd PCM error, got %v", err)
	}
}
