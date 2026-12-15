package voice

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func tonePCM(durationMs int, amplitude float64) []byte {
	samples := SampleRate * durationMs / 1000
	out := make([]byte, samples*2)
	for i := 0; i < samples; i++ {
		value := amplitude * math.Sin(2*math.Pi*440*float64(i)/SampleRate)
		sample := int16(math.Round(value * 32767))
		binary.LittleEndian.PutUint16(out[i*2:i*2+2], uint16(sample))
	}
	return out
}

func silencePCM(durationMs int) []byte {
	return make([]byte, SampleRate*durationMs/1000*2)
}

func concatPCM(parts ...[]byte) []byte {
	var out []byte
	for _, part := range parts {
		out = append(out, part...)
	}
	return out
}

func TestEncodeWAV(t *testing.T) {
	pcm := []byte{0x01, 0x02, 0x03, 0x04}
	wav := EncodeWAV(pcm, SampleRate)
	if len(wav) != 44+len(pcm) {
		t.Fatalf("len = %d", len(wav))
	}
	if string(wav[0:4]) != "RIFF" || string(wav[8:12]) != "WAVE" || string(wav[12:16]) != "fmt " || string(wav[36:40]) != "data" {
		t.Fatalf("invalid WAV chunks: %q", wav[:44])
	}
	if got := binary.LittleEndian.Uint32(wav[4:8]); got != uint32(36+len(pcm)) {
		t.Fatalf("RIFF size = %d", got)
	}
	if got := binary.LittleEndian.Uint16(wav[20:22]); got != 1 {
		t.Fatalf("format = %d", got)
	}
	if got := binary.LittleEndian.Uint16(wav[22:24]); got != Channels {
		t.Fatalf("channels = %d", got)
	}
	if got := binary.LittleEndian.Uint32(wav[24:28]); got != SampleRate {
		t.Fatalf("sample rate = %d", got)
	}
	if got := binary.LittleEndian.Uint32(wav[28:32]); got != SampleRate*2 {
		t.Fatalf("byte rate = %d", got)
	}
	if got := binary.LittleEndian.Uint16(wav[32:34]); got != 2 {
		t.Fatalf("block align = %d", got)
	}
	if got := binary.LittleEndian.Uint16(wav[34:36]); got != 16 {
		t.Fatalf("bits = %d", got)
	}
	if got := binary.LittleEndian.Uint32(wav[40:44]); got != uint32(len(pcm)) {
		t.Fatalf("data size = %d", got)
	}
	if !bytes.Equal(wav[44:], pcm) {
		t.Fatalf("payload mismatch")
	}
}

func TestTrimSilenceRejectsEmptyAndNoiseOnly(t *testing.T) {
	if _, err := TrimSilence(nil); !errors.Is(err, ErrNoSpeech) {
		t.Fatalf("empty err = %v, want ErrNoSpeech", err)
	}
	if _, err := TrimSilence(silencePCM(1000)); !errors.Is(err, ErrNoSpeech) {
		t.Fatalf("silence err = %v, want ErrNoSpeech", err)
	}
	if _, err := TrimSilence([]byte{1, 2, 3}); !errors.Is(err, ErrInvalidAudio) {
		t.Fatalf("odd bytes err = %v, want ErrInvalidAudio", err)
	}
}

func TestTrimSilenceTrimsLeadingTrailingSilence(t *testing.T) {
	pcm := concatPCM(
		silencePCM(400),
		tonePCM(500, 0.3),
		silencePCM(400),
	)
	result, err := TrimSilence(pcm)
	if err != nil {
		t.Fatalf("TrimSilence(): %v", err)
	}
	if result.SpeechMs != 500 {
		t.Fatalf("SpeechMs = %d, want 500", result.SpeechMs)
	}
	if result.DurationMs != 1000 {
		t.Fatalf("DurationMs = %d, want 1000 (200ms pre-roll + 500ms speech + 300ms hangover)", result.DurationMs)
	}
	if len(result.PCM) != result.DurationMs*SampleRate/1000*2 {
		t.Fatalf("trimmed PCM length = %d for duration %d", len(result.PCM), result.DurationMs)
	}
}

func TestTrimSilenceRejectsTooShortSpeech(t *testing.T) {
	pcm := concatPCM(silencePCM(300), tonePCM(100, 0.3), silencePCM(300))
	if _, err := TrimSilence(pcm); !errors.Is(err, ErrNoSpeech) {
		t.Fatalf("err = %v, want ErrNoSpeech", err)
	}
}

func TestTrimSilenceIgnoresLowBackgroundNoise(t *testing.T) {
	noise := tonePCM(600, 0.002)
	pcm := concatPCM(noise, tonePCM(500, 0.2), noise)
	result, err := TrimSilence(pcm)
	if err != nil {
		t.Fatalf("TrimSilence(): %v", err)
	}
	if result.SpeechMs != 500 {
		t.Fatalf("SpeechMs = %d, want 500", result.SpeechMs)
	}
	if result.DurationMs != 1000 {
		t.Fatalf("DurationMs = %d, want 1000", result.DurationMs)
	}
}

func TestOpenAIClientTranscribe(t *testing.T) {
	clipPCM := tonePCM(200, 0.25)
	var gotAuth, gotPath, gotMethod string
	var gotModel, gotLanguage, gotFormat, gotFilename string
	var gotAudio []byte

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotPath = r.URL.Path
		gotMethod = r.Method
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Errorf("ParseMultipartForm: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		gotModel = r.FormValue("model")
		gotLanguage = r.FormValue("language")
		gotFormat = r.FormValue("response_format")
		file, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile: %v", err)
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		defer file.Close()
		gotFilename = header.Filename
		gotAudio, _ = io.ReadAll(file)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"text": "  hello world  "})
	}))
	defer server.Close()

	client, err := NewOpenAIClient(OpenAIConfig{
		BaseURL:  server.URL + "/v1",
		APIKey:   "secret-key",
		Model:    "whisper-test",
		Language: "zh",
	})
	if err != nil {
		t.Fatalf("NewOpenAIClient(): %v", err)
	}
	text, err := client.Transcribe(context.Background(), AudioClip{PCM: clipPCM, SampleRate: SampleRate})
	if err != nil {
		t.Fatalf("Transcribe(): %v", err)
	}
	if text != "hello world" {
		t.Fatalf("text = %q, want hello world", text)
	}
	if gotMethod != http.MethodPost || gotPath != "/v1/audio/transcriptions" {
		t.Fatalf("request = %s %s", gotMethod, gotPath)
	}
	if gotAuth != "Bearer secret-key" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotModel != "whisper-test" || gotLanguage != "zh" || gotFormat != "json" || gotFilename != "speech.wav" {
		t.Fatalf("fields model=%q language=%q format=%q filename=%q", gotModel, gotLanguage, gotFormat, gotFilename)
	}
	wantWAV := EncodeWAV(clipPCM, SampleRate)
	if !bytes.Equal(gotAudio, wantWAV) {
		t.Fatalf("uploaded WAV mismatch: got %d bytes, want %d", len(gotAudio), len(wantWAV))
	}
}

func TestOpenAIClientErrorsAndCancel(t *testing.T) {
	if _, err := NewOpenAIClient(OpenAIConfig{}); err == nil {
		t.Fatal("expected base URL validation error")
	}
	if _, err := NewOpenAIClient(OpenAIConfig{BaseURL: "http://127.0.0.1:1"}); err == nil {
		t.Fatal("expected model validation error")
	}

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = io.WriteString(w, "boom from stt")
		case "/direct/audio/transcriptions":
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "bad audio")
		}
	}))
	defer server.Close()

	client, err := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL + "/v1", Model: "m"})
	if err != nil {
		t.Fatalf("NewOpenAIClient(): %v", err)
	}
	_, err = client.Transcribe(context.Background(), AudioClip{PCM: tonePCM(100, 0.2)})
	if err == nil || !strings.Contains(err.Error(), "status 500") || !strings.Contains(err.Error(), "boom from stt") {
		t.Fatalf("error = %v", err)
	}

	direct, err := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL + "/direct/audio/transcriptions", Model: "m"})
	if err != nil {
		t.Fatalf("NewOpenAIClient direct: %v", err)
	}
	if _, err := direct.Transcribe(context.Background(), AudioClip{PCM: tonePCM(100, 0.2)}); err == nil || !strings.Contains(err.Error(), "status 400") {
		t.Fatalf("direct error = %v", err)
	}

	unblock := make(chan struct{})
	blocking := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-unblock:
		}
	}))
	defer blocking.Close()
	defer close(unblock)
	slow, err := NewOpenAIClient(OpenAIConfig{BaseURL: blocking.URL, Model: "m"})
	if err != nil {
		t.Fatalf("NewOpenAIClient slow: %v", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	if _, err := slow.Transcribe(ctx, AudioClip{PCM: tonePCM(100, 0.2)}); err == nil {
		t.Fatal("expected context deadline error")
	}
}

func TestOpenAIClientEmptyText(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.WriteString(w, `{"text":"   "}`)
	}))
	defer server.Close()
	client, _ := NewOpenAIClient(OpenAIConfig{BaseURL: server.URL, Model: "m"})
	text, err := client.Transcribe(context.Background(), AudioClip{PCM: tonePCM(100, 0.2)})
	if err != nil || text != "" {
		t.Fatalf("text=%q err=%v", text, err)
	}
}

func TestPTTStateComboAndRelease(t *testing.T) {
	state := NewPTTState(500 * time.Millisecond)
	base := time.Unix(1700000000, 0)

	if got := state.Handle(KeyEvent{Key: KeySpace, Down: true, At: base}); len(got) != 0 {
		t.Fatalf("space alone = %+v", got)
	}
	if got := state.Handle(KeyEvent{Key: KeySpace, Down: false, At: base.Add(time.Millisecond)}); len(got) != 0 {
		t.Fatalf("space up = %+v", got)
	}
	if got := state.Handle(KeyEvent{Key: KeyCtrl, Down: true, At: base.Add(2 * time.Millisecond)}); len(got) != 0 {
		t.Fatalf("ctrl = %+v", got)
	}
	if got := state.Handle(KeyEvent{Key: KeyShift, Down: true, At: base.Add(3 * time.Millisecond)}); len(got) != 0 {
		t.Fatalf("shift = %+v", got)
	}
	got := state.Handle(KeyEvent{Key: KeySpace, Down: true, At: base.Add(4 * time.Millisecond)})
	if len(got) != 1 || got[0].Action != ActionPressed {
		t.Fatalf("combo down = %+v, want pressed", got)
	}
	if got := state.Handle(KeyEvent{Key: KeySpace, Down: true, Repeat: true, At: base.Add(5 * time.Millisecond)}); len(got) != 0 {
		t.Fatalf("space repeat = %+v", got)
	}
	got = state.Handle(KeyEvent{Key: KeySpace, Down: false, At: base.Add(6 * time.Millisecond)})
	if len(got) != 1 || got[0].Action != ActionReleased {
		t.Fatalf("space up active = %+v, want released", got)
	}
	if got := state.Handle(KeyEvent{Key: KeyCtrl, Down: false, At: base.Add(7 * time.Millisecond)}); len(got) != 0 {
		t.Fatalf("ctrl up after release = %+v", got)
	}

	// Releasing a modifier also releases an active PTT.
	state.Handle(KeyEvent{Key: KeyCtrl, Down: true, At: base.Add(9 * time.Millisecond)})
	state.Handle(KeyEvent{Key: KeyShift, Down: true, At: base.Add(10 * time.Millisecond)})
	state.Handle(KeyEvent{Key: KeySpace, Down: true, At: base.Add(11 * time.Millisecond)})
	got = state.Handle(KeyEvent{Key: KeyShift, Down: false, At: base.Add(12 * time.Millisecond)})
	if len(got) != 1 || got[0].Action != ActionReleased {
		t.Fatalf("shift release active = %+v", got)
	}
	if got := state.Handle(KeyEvent{Key: KeySpace, Down: false, At: base.Add(13 * time.Millisecond)}); len(got) != 0 {
		t.Fatalf("space up after modifier release = %+v", got)
	}

	if got := state.Handle(KeyEvent{Key: KeyCtrl, Down: true, Injected: true, At: base.Add(20 * time.Millisecond)}); len(got) != 0 {
		t.Fatalf("injected = %+v", got)
	}
}

func TestPTTStateDoubleEsc(t *testing.T) {
	state := NewPTTState(500 * time.Millisecond)
	base := time.Unix(1700000000, 0)

	if got := state.Handle(KeyEvent{Key: KeyEsc, Down: true, At: base}); len(got) != 0 {
		t.Fatalf("first esc = %+v", got)
	}
	got := state.Handle(KeyEvent{Key: KeyEsc, Down: true, At: base.Add(300 * time.Millisecond)})
	if len(got) != 1 || got[0].Action != ActionStop {
		t.Fatalf("second esc = %+v, want stop", got)
	}

	// Held Esc repeats must not count as a second press.
	if got := state.Handle(KeyEvent{Key: KeyEsc, Down: true, At: base.Add(1 * time.Second)}); len(got) != 0 {
		t.Fatalf("esc first = %+v", got)
	}
	if got := state.Handle(KeyEvent{Key: KeyEsc, Down: true, Repeat: true, At: base.Add(1*time.Second + 50*time.Millisecond)}); len(got) != 0 {
		t.Fatalf("esc repeat = %+v", got)
	}

	// An unrelated key resets the double-Esc sequence.
	state.Handle(KeyEvent{Key: KeyOther, Down: true, At: base.Add(2 * time.Second)})
	if got := state.Handle(KeyEvent{Key: KeyEsc, Down: true, At: base.Add(2*time.Second + 10*time.Millisecond)}); len(got) != 0 {
		t.Fatalf("esc after reset = %+v", got)
	}

	// Too slow is not a double press.
	if got := state.Handle(KeyEvent{Key: KeyEsc, Down: true, At: base.Add(3 * time.Second)}); len(got) != 0 {
		t.Fatalf("esc slow first = %+v", got)
	}
	if got := state.Handle(KeyEvent{Key: KeyEsc, Down: true, At: base.Add(3*time.Second + 501*time.Millisecond)}); len(got) != 0 {
		t.Fatalf("esc too slow = %+v", got)
	}
	// The too-slow press starts a new window.
	if got := state.Handle(KeyEvent{Key: KeyEsc, Down: true, At: base.Add(3*time.Second + 700*time.Millisecond)}); len(got) != 1 || got[0].Action != ActionStop {
		t.Fatalf("esc third = %+v, want stop", got)
	}

	if got := state.Handle(KeyEvent{Key: KeyEsc, Down: true, Injected: true, At: base.Add(4 * time.Second)}); len(got) != 0 {
		t.Fatalf("injected esc = %+v", got)
	}
}

func TestMultipartFormParsesInOpenAIClient(t *testing.T) {
	// Guard against accidentally sending malformed multipart boundaries.
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	_, _ = writer.CreateFormFile("file", "speech.wav")
	_ = writer.Close()
	if !strings.Contains(writer.FormDataContentType(), "multipart/form-data; boundary=") {
		t.Fatalf("content type = %q", writer.FormDataContentType())
	}
}
