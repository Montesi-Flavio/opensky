package speech

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMiniMaxSynthesizerRequestAndHexDecode(t *testing.T) {
	audioBytes := []byte{0x01, 0x02, 0x03, 0x04, 0x05, 0x06}
	var gotPath, gotAuth string
	var gotBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		if err := json.NewDecoder(r.Body).Decode(&gotBody); err != nil {
			t.Errorf("decode: %v", err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"data":{"audio":"` + hex.EncodeToString(audioBytes) + `","status":2},
			"extra_info":{"audio_sample_rate":24000,"audio_format":"pcm","audio_channel":1},
			"base_resp":{"status_code":0,"status_msg":"success"},
			"trace_id":"tr_tts"
		}`))
	}))
	defer srv.Close()
	synth, err := NewMiniMaxSynthesizer(MiniMaxSynthesizerConfig{
		BaseURL:    srv.URL + "/v1",
		APIKey:     "test-key",
		VoiceID:    "English_Graceful_Lady",
		SampleRate: 24000,
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewMiniMaxSynthesizer: %v", err)
	}
	got, err := synth.Synthesize(context.Background(), "hello world")
	if err != nil {
		t.Fatalf("Synthesize: %v", err)
	}
	if gotPath != "/v1/t2a_v2" || gotAuth != "Bearer test-key" {
		t.Fatalf("path=%q auth=%q", gotPath, gotAuth)
	}
	if gotBody["model"] != "speech-2.8-turbo" || gotBody["text"] != "hello world" || gotBody["stream"] != false {
		t.Fatalf("unexpected body: %#v", gotBody)
	}
	voice, _ := gotBody["voice_setting"].(map[string]any)
	if voice["voice_id"] != "English_Graceful_Lady" {
		t.Fatalf("voice_setting = %#v", voice)
	}
	audioSetting, _ := gotBody["audio_setting"].(map[string]any)
	if audioSetting["format"] != "pcm" || audioSetting["sample_rate"] != float64(24000) || audioSetting["channel"] != float64(1) {
		t.Fatalf("audio_setting = %#v", audioSetting)
	}
	if string(got.PCM) != string(audioBytes) || got.SampleRate != 24000 || got.Channels != 1 {
		t.Fatalf("unexpected audio: %+v", got)
	}
}

func TestMiniMaxSynthesizerBaseRespAndErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"base_resp":{"status_code":1004,"status_msg":"auth failed"}}`))
	}))
	defer srv.Close()
	synth, err := NewMiniMaxSynthesizer(MiniMaxSynthesizerConfig{
		BaseURL:    srv.URL,
		APIKey:     "test-key",
		HTTPClient: srv.Client(),
	})
	if err != nil {
		t.Fatalf("NewMiniMaxSynthesizer: %v", err)
	}
	_, err = synth.Synthesize(context.Background(), "hi")
	if err == nil || !strings.Contains(err.Error(), "1004") || !strings.Contains(err.Error(), "authentication") {
		t.Fatalf("unexpected error: %v", err)
	}

	noKey, err := NewMiniMaxSynthesizer(MiniMaxSynthesizerConfig{})
	if err != nil {
		t.Fatalf("NewMiniMaxSynthesizer no key: %v", err)
	}
	_, err = noKey.Synthesize(context.Background(), "hi")
	if err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("expected API key error, got %v", err)
	}
}
