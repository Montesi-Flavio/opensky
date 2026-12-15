package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestMain doubles as a fake whisper-server binary: the supervisor re-executes
// the test binary with GO_FAKE_WHISPER=1 and whisper-server CLI arguments.
func TestMain(m *testing.M) {
	if os.Getenv("GO_FAKE_WHISPER") == "1" {
		os.Exit(runFakeWhisperServer())
	}
	os.Exit(m.Run())
}

func runFakeWhisperServer() int {
	if argsOut := os.Getenv("GO_FAKE_WHISPER_ARGS"); argsOut != "" {
		_ = os.WriteFile(argsOut, []byte(strings.Join(os.Args[1:], "\n")), 0o644)
	}
	switch os.Getenv("GO_FAKE_WHISPER_MODE") {
	case "exit":
		fmt.Fprintln(os.Stderr, "fake whisper boom")
		return 3
	case "hang":
		for {
			time.Sleep(time.Hour)
		}
	}

	port := ""
	for i := 1; i+1 < len(os.Args); i++ {
		if os.Args[i] == "--port" {
			port = os.Args[i+1]
		}
	}
	if port == "" {
		fmt.Fprintln(os.Stderr, "fake whisper: missing --port")
		return 2
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"status":"ok"}`)
	})
	mux.HandleFunc("/inference", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		if err := r.ParseMultipartForm(32 << 20); err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "bad multipart form")
			return
		}
		file, header, err := r.FormFile("file")
		if err != nil {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = io.WriteString(w, "missing file")
			return
		}
		defer file.Close()
		data, err := io.ReadAll(file)
		if err != nil {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		if out := os.Getenv("GO_FAKE_WHISPER_OUT"); out != "" {
			_ = os.WriteFile(out, data, 0o644)
		}
		if meta := os.Getenv("GO_FAKE_WHISPER_META"); meta != "" {
			payload, _ := json.Marshal(map[string]any{
				"filename":       header.Filename,
				"responseFormat": r.FormValue("response_format"),
				"temperature":    r.FormValue("temperature"),
				"temperatureInc": r.FormValue("temperature_inc"),
				"size":           len(data),
			})
			_ = os.WriteFile(meta, payload, 0o644)
		}
		text := os.Getenv("GO_FAKE_WHISPER_TEXT")
		if text == "" {
			text = "fake whisper transcript"
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"text": " " + text + "\n"})
	})

	server := &http.Server{Addr: "127.0.0.1:" + port, Handler: mux}
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func testExecutable(t *testing.T) string {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable(): %v", err)
	}
	return exe
}

func writeTestFile(t *testing.T, name string, content []byte) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, content, 0o644); err != nil {
		t.Fatalf("write %s: %v", name, err)
	}
	return path
}

func whisperTestConfig(t *testing.T) WhisperConfig {
	t.Helper()
	model := writeTestFile(t, "model.bin", []byte("fake-model"))
	return WhisperConfig{
		BinaryPath:     testExecutable(t),
		ModelPath:      model,
		Threads:        2,
		Language:       "en",
		StartupTimeout: 5 * time.Second,
	}
}

func TestNewWhisperTranscriberValidation(t *testing.T) {
	model := writeTestFile(t, "model.bin", []byte("model"))
	exe := testExecutable(t)

	if _, err := NewWhisperTranscriber(WhisperConfig{}); err == nil {
		t.Fatal("expected missing binary error")
	}
	if _, err := NewWhisperTranscriber(WhisperConfig{BinaryPath: exe}); err == nil {
		t.Fatal("expected missing model error")
	}
	if _, err := NewWhisperTranscriber(WhisperConfig{BinaryPath: filepath.Join(t.TempDir(), "missing.exe"), ModelPath: model}); err == nil {
		t.Fatal("expected nonexistent binary error")
	}
	if _, err := NewWhisperTranscriber(WhisperConfig{BinaryPath: exe, ModelPath: filepath.Join(t.TempDir(), "missing.bin")}); err == nil {
		t.Fatal("expected nonexistent model error")
	}
	if _, err := NewWhisperTranscriber(WhisperConfig{BinaryPath: exe, ModelPath: model, Threads: -1}); err == nil {
		t.Fatal("expected negative threads error")
	}
}

func TestWhisperTranscriberSuccessAndClose(t *testing.T) {
	t.Setenv("GO_FAKE_WHISPER", "1")
	outFile := filepath.Join(t.TempDir(), "captured.wav")
	argsFile := filepath.Join(t.TempDir(), "args.txt")
	metaFile := filepath.Join(t.TempDir(), "meta.json")
	t.Setenv("GO_FAKE_WHISPER_OUT", outFile)
	t.Setenv("GO_FAKE_WHISPER_ARGS", argsFile)
	t.Setenv("GO_FAKE_WHISPER_META", metaFile)
	t.Setenv("GO_FAKE_WHISPER_TEXT", "hello from fake whisper")

	cfg := whisperTestConfig(t)
	transcriber, err := NewWhisperTranscriber(cfg)
	if err != nil {
		t.Fatalf("NewWhisperTranscriber(): %v", err)
	}
	defer func() {
		if err := transcriber.Close(); err != nil {
			t.Errorf("Close(): %v", err)
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	clipPCM := tonePCM(200, 0.25)
	text, err := transcriber.Transcribe(ctx, AudioClip{PCM: clipPCM, SampleRate: SampleRate})
	if err != nil {
		t.Fatalf("Transcribe(): %v", err)
	}
	if text != "hello from fake whisper" {
		t.Fatalf("text = %q", text)
	}

	gotWAV, err := os.ReadFile(outFile)
	if err != nil {
		t.Fatalf("read captured wav: %v", err)
	}
	wantWAV := EncodeWAV(clipPCM, SampleRate)
	if !bytes.Equal(gotWAV, wantWAV) {
		t.Fatalf("uploaded WAV mismatch: got %d bytes, want %d", len(gotWAV), len(wantWAV))
	}

	metaBytes, err := os.ReadFile(metaFile)
	if err != nil {
		t.Fatalf("read meta: %v", err)
	}
	var meta map[string]any
	if err := json.Unmarshal(metaBytes, &meta); err != nil {
		t.Fatalf("decode meta: %v", err)
	}
	if meta["filename"] != "speech.wav" || meta["responseFormat"] != "json" ||
		meta["temperature"] != "0.0" || meta["temperatureInc"] != "0.2" {
		t.Fatalf("unexpected multipart metadata: %#v", meta)
	}

	argsBytes, err := os.ReadFile(argsFile)
	if err != nil {
		t.Fatalf("read args: %v", err)
	}
	args := string(argsBytes)
	for _, want := range []string{"-m", cfg.ModelPath, "--host", "127.0.0.1", "--port", "-t", "2", "-l", "en"} {
		if !strings.Contains(args, want) {
			t.Fatalf("args missing %q: %s", want, args)
		}
	}

	// Calling Close twice must be safe.
	if err := transcriber.Close(); err != nil {
		t.Fatalf("second Close(): %v", err)
	}
}

func TestWhisperTranscriberStartupFailure(t *testing.T) {
	t.Setenv("GO_FAKE_WHISPER", "1")
	t.Setenv("GO_FAKE_WHISPER_MODE", "exit")
	cfg := whisperTestConfig(t)
	transcriber, err := NewWhisperTranscriber(cfg)
	if err != nil {
		t.Fatalf("NewWhisperTranscriber(): %v", err)
	}
	defer transcriber.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err = transcriber.Transcribe(ctx, AudioClip{PCM: tonePCM(100, 0.2)})
	if err == nil || !strings.Contains(err.Error(), "fake whisper boom") {
		t.Fatalf("Transcribe error = %v, want stderr detail", err)
	}
}

func TestWhisperTranscriberStartupTimeout(t *testing.T) {
	t.Setenv("GO_FAKE_WHISPER", "1")
	t.Setenv("GO_FAKE_WHISPER_MODE", "hang")
	cfg := whisperTestConfig(t)
	cfg.StartupTimeout = 150 * time.Millisecond
	transcriber, err := NewWhisperTranscriber(cfg)
	if err != nil {
		t.Fatalf("NewWhisperTranscriber(): %v", err)
	}
	defer transcriber.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	_, err = transcriber.Transcribe(ctx, AudioClip{PCM: tonePCM(100, 0.2)})
	if err == nil || !strings.Contains(err.Error(), "timed out") {
		t.Fatalf("Transcribe error = %v, want startup timeout", err)
	}
}

func TestWhisperTranscriberCallerCancelWhileStarting(t *testing.T) {
	t.Setenv("GO_FAKE_WHISPER", "1")
	t.Setenv("GO_FAKE_WHISPER_MODE", "hang")
	cfg := whisperTestConfig(t)
	cfg.StartupTimeout = 5 * time.Second
	transcriber, err := NewWhisperTranscriber(cfg)
	if err != nil {
		t.Fatalf("NewWhisperTranscriber(): %v", err)
	}
	defer transcriber.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 80*time.Millisecond)
	defer cancel()
	_, err = transcriber.Transcribe(ctx, AudioClip{PCM: tonePCM(100, 0.2)})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Transcribe error = %v, want context deadline", err)
	}

	closeDone := make(chan struct{})
	go func() {
		_ = transcriber.Close()
		close(closeDone)
	}()
	select {
	case <-closeDone:
	case <-time.After(3 * time.Second):
		t.Fatal("Close() timed out while process was hanging")
	}
}
