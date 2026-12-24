package speech

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMiniMaxTranscriberSendsMultipartWAV(t *testing.T) {
	var gotPath, gotAuth, gotLanguage, gotModel, gotResponseFormat, gotFilename string
	var gotFile []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		gotLanguage = r.Header.Get("language")
		if err := r.ParseMultipartForm(4 << 20); err != nil {
			t.Errorf("ParseMultipartForm: %v", err)
			http.Error(w, "bad form", http.StatusBadRequest)
			return
		}
		gotModel = r.FormValue("model")
		gotResponseFormat = r.FormValue("response_format")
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
		_, _ = w.Write([]byte(`{"text":"click issues","duration":1.25,"trace_id":"tr_1"}`))
	}))
	defer srv.Close()

	tr, err := NewMiniMaxTranscriber(MiniMaxTranscriberConfig{
		BaseURL:    srv.URL + "/v1",
		APIKey:     "test-key",
		Language:   "en",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewMiniMaxTranscriber: %v", err)
	}
	pcm := []byte{0, 0, 1, 0, 2, 0, 3, 0} // 16-bit mono samples
	got, err := tr.Transcribe(context.Background(), AudioClip{PCM: pcm, SampleRate: 16000, Channels: 1, Format: "pcm16"})
	if err != nil {
		t.Fatalf("Transcribe: %v", err)
	}
	if got.Text != "click issues" || got.DurationSeconds != 1.25 {
		t.Fatalf("unexpected transcript: %+v", got)
	}
	if gotPath != "/v1/speech_to_text" || gotAuth != "Bearer test-key" || gotLanguage != "en" {
		t.Fatalf("path=%q auth=%q language=%q", gotPath, gotAuth, gotLanguage)
	}
	if gotModel != "asr-1.0" || gotResponseFormat != "json" || gotFilename != "audio.wav" {
		t.Fatalf("model=%q format=%q filename=%q", gotModel, gotResponseFormat, gotFilename)
	}
	if len(gotFile) < 44 || string(gotFile[:4]) != "RIFF" || string(gotFile[8:12]) != "WAVE" {
		t.Fatalf("file is not a WAV: %q", gotFile[:min(len(gotFile), 16)])
	}
	if len(gotFile) != 44+len(pcm) {
		t.Fatalf("WAV size = %d, want %d", len(gotFile), 44+len(pcm))
	}
}

func TestMiniMaxTranscriberPassThroughWAVAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f, header, err := r.FormFile("file")
		if err != nil {
			t.Errorf("FormFile: %v", err)
			http.Error(w, "no file", http.StatusBadRequest)
			return
		}
		defer f.Close()
		if header.Filename != "audio.wav" {
			t.Errorf("filename = %q", header.Filename)
		}
		w.WriteHeader(http.StatusPaymentRequired)
		_, _ = w.Write([]byte(`{"error":{"type":"insufficient_balance_error","message":"insufficient balance (1008)"}}`))
	}))
	defer srv.Close()
	tr, err := NewMiniMaxTranscriber(MiniMaxTranscriberConfig{
		BaseURL:    srv.URL,
		APIKey:     "test-key",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewMiniMaxTranscriber: %v", err)
	}
	_, err = tr.Transcribe(context.Background(), AudioClip{PCM: []byte("RIFFfakewav"), Format: "wav"})
	if err == nil || !strings.Contains(err.Error(), "402") || !strings.Contains(err.Error(), "insufficient balance") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestMiniMaxTranscriberRequiresKey(t *testing.T) {
	tr, err := NewMiniMaxTranscriber(MiniMaxTranscriberConfig{})
	if err != nil {
		t.Fatalf("NewMiniMaxTranscriber: %v", err)
	}
	_, err = tr.Transcribe(context.Background(), AudioClip{PCM: []byte{0, 0}})
	if err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("expected API key error, got %v", err)
	}
}
