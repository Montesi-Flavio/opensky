package voice

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultWhisperThreads        = 0
	defaultWhisperStartupTimeout = 30 * time.Second
	whisperHealthInterval        = 100 * time.Millisecond
	whisperHealthTimeout         = 500 * time.Millisecond
	whisperStopGrace             = 2 * time.Second
	whisperTailBytes             = 4096
	maxWhisperResponseBytes      = 1 << 20
)

// WhisperConfig configures a managed local whisper.cpp server process.
type WhisperConfig struct {
	BinaryPath     string
	ModelPath      string
	Threads        int
	Language       string
	StartupTimeout time.Duration
}

// WhisperTranscriber owns one whisper-server child process and transcodes
// utterances through its /inference endpoint.
type WhisperTranscriber struct {
	cfg      WhisperConfig
	port     int
	endpoint string
	health   string

	ctx    context.Context
	cancel context.CancelFunc
	client *http.Client
	tail   *tailBuffer

	mu       sync.Mutex
	cmd      *exec.Cmd
	ready    bool
	failed   error
	readyCh  chan struct{}
	readyOne sync.Once

	closeOnce sync.Once
	done      chan struct{}
}

// NewWhisperTranscriber validates the local files, picks an ephemeral loopback
// port, and starts whisper-server in the background. It does not wait for the
// model to finish loading; Transcribe waits for readines.
func NewWhisperTranscriber(cfg WhisperConfig) (*WhisperTranscriber, error) {
	cfg.BinaryPath = strings.TrimSpace(cfg.BinaryPath)
	cfg.ModelPath = strings.TrimSpace(cfg.ModelPath)
	if cfg.BinaryPath == "" {
		return nil, errors.New("voice: whisper binary path is required")
	}
	if cfg.ModelPath == "" {
		return nil, errors.New("voice: whisper model path is required")
	}
	if err := requireRegularFile("whisper binary", cfg.BinaryPath); err != nil {
		return nil, err
	}
	if err := requireRegularFile("whisper model", cfg.ModelPath); err != nil {
		return nil, err
	}
	if cfg.Threads < 0 {
		return nil, errors.New("voice: whisper threads must not be negative")
	}
	if cfg.Threads == 0 {
		cfg.Threads = runtime.NumCPU()
		if cfg.Threads < 1 {
			cfg.Threads = 1
		}
		if cfg.Threads > 16 {
			cfg.Threads = 16
		}
	}
	cfg.Language = strings.TrimSpace(cfg.Language)
	if cfg.Language == "" {
		cfg.Language = "auto"
	}
	if cfg.StartupTimeout <= 0 {
		cfg.StartupTimeout = defaultWhisperStartupTimeout
	}

	port, err := pickLoopbackPort()
	if err != nil {
		return nil, fmt.Errorf("voice: pick whisper port: %w", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	w := &WhisperTranscriber{
		cfg:      cfg,
		port:     port,
		endpoint: fmt.Sprintf("http://127.0.0.1:%d/inference", port),
		health:   fmt.Sprintf("http://127.0.0.1:%d/health", port),
		ctx:      ctx,
		cancel:   cancel,
		client:   &http.Client{},
		tail:     newTailBuffer(whisperTailBytes),
		readyCh:  make(chan struct{}),
		done:     make(chan struct{}),
	}
	go w.run()
	return w, nil
}

func requireRegularFile(name, path string) error {
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("voice: %s %q: %w", name, path, err)
	}
	if info.IsDir() {
		return fmt.Errorf("voice: %s %q is a directory", name, path)
	}
	return nil
}

func pickLoopbackPort() (int, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	defer listener.Close()
	addr, ok := listener.Addr().(*net.TCPAddr)
	if !ok {
		return 0, errors.New("unexpected listener address")
	}
	return addr.Port, nil
}

func (w *WhisperTranscriber) run() {
	defer close(w.done)

	args := []string{
		"-m", w.cfg.ModelPath,
		"--host", "127.0.0.1",
		"--port", strconv.Itoa(w.port),
		"-t", strconv.Itoa(w.cfg.Threads),
		"-l", w.cfg.Language,
	}
	cmd := exec.Command(w.cfg.BinaryPath, args...)
	cmd.Dir = filepath.Dir(w.cfg.BinaryPath)
	configureProcessCommand(cmd)
	cmd.Stdout = w.tail
	cmd.Stderr = w.tail
	if err := cmd.Start(); err != nil {
		w.markFailed(fmt.Errorf("voice: start whisper-server: %w", err))
		return
	}
	w.mu.Lock()
	w.cmd = cmd
	w.mu.Unlock()

	exitCh := make(chan error, 1)
	go func() {
		exitCh <- cmd.Wait()
	}()

	startupTimer := time.NewTimer(w.cfg.StartupTimeout)
	defer startupTimer.Stop()
	ticker := time.NewTicker(whisperHealthInterval)
	defer ticker.Stop()

	ready := false
	for !ready {
		select {
		case <-w.ctx.Done():
			w.stopCommand(cmd, exitCh)
			w.markFailed(w.ctx.Err())
			return
		case err := <-exitCh:
			w.markFailed(whisperExitError(err, w.tail.String()))
			return
		case <-startupTimer.C:
			w.stopCommand(cmd, exitCh)
			w.markFailed(fmt.Errorf(
				"voice: whisper-server startup timed out after %s: %s",
				w.cfg.StartupTimeout, w.tail.String(),
			))
			return
		case <-ticker.C:
			if w.probeHealth() {
				ready = true
				w.markReady()
			}
		}
	}

	select {
	case <-w.ctx.Done():
		w.stopCommand(cmd, exitCh)
	case err := <-exitCh:
		w.markFailed(whisperExitError(err, w.tail.String()))
	}
}

func whisperExitError(err error, tail string) error {
	detail := strings.TrimSpace(tail)
	if detail == "" {
		if err == nil {
			return errors.New("voice: whisper-server stopped unexpectedly")
		}
		return fmt.Errorf("voice: whisper-server exited: %w", err)
	}
	if err == nil {
		return fmt.Errorf("voice: whisper-server stopped unexpectedly: %s", detail)
	}
	return fmt.Errorf("voice: whisper-server exited: %v: %s", err, detail)
}

func (w *WhisperTranscriber) stopCommand(cmd *exec.Cmd, exitCh <-chan error) {
	if cmd == nil || cmd.Process == nil {
		return
	}
	_ = signalProcess(cmd.Process)
	select {
	case <-exitCh:
	case <-time.After(whisperStopGrace):
		_ = cmd.Process.Kill()
		<-exitCh
	}
}

func (w *WhisperTranscriber) probeHealth() bool {
	ctx, cancel := context.WithTimeout(w.ctx, whisperHealthTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, w.health, nil)
	if err != nil {
		return false
	}
	resp, err := w.client.Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1024))
	return resp.StatusCode >= 200 && resp.StatusCode < 300
}

func (w *WhisperTranscriber) markReady() {
	w.mu.Lock()
	if w.failed == nil {
		w.ready = true
	}
	w.mu.Unlock()
	w.readyOne.Do(func() { close(w.readyCh) })
}

func (w *WhisperTranscriber) markFailed(err error) {
	w.mu.Lock()
	if w.failed == nil {
		w.failed = err
	}
	w.ready = false
	w.mu.Unlock()
	w.readyOne.Do(func() { close(w.readyCh) })
}

func (w *WhisperTranscriber) waitReady(ctx context.Context) error {
	select {
	case <-w.readyCh:
	case <-ctx.Done():
		return ctx.Err()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.failed != nil {
		return w.failed
	}
	if !w.ready {
		return errors.New("voice: whisper-server is not ready")
	}
	return nil
}

// Transcribe sends a trimmed utterance to whisper-server's /inference endpoint.
func (w *WhisperTranscriber) Transcribe(ctx context.Context, clip AudioClip) (string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(clip.PCM) == 0 {
		return "", nil
	}
	if err := w.waitReady(ctx); err != nil {
		return "", err
	}
	sampleRate := clip.SampleRate
	if sampleRate <= 0 {
		sampleRate = SampleRate
	}
	wav := EncodeWAV(clip.PCM, sampleRate)

	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "speech.wav")
	if err != nil {
		return "", fmt.Errorf("voice: build whisper request: %w", err)
	}
	if _, err := part.Write(wav); err != nil {
		return "", fmt.Errorf("voice: build whisper request: %w", err)
	}
	if err := writer.WriteField("response_format", "json"); err != nil {
		return "", fmt.Errorf("voice: build whisper request: %w", err)
	}
	if err := writer.WriteField("temperature", "0.0"); err != nil {
		return "", fmt.Errorf("voice: build whisper request: %w", err)
	}
	if err := writer.WriteField("temperature_inc", "0.2"); err != nil {
		return "", fmt.Errorf("voice: build whisper request: %w", err)
	}
	if err := writer.Close(); err != nil {
		return "", fmt.Errorf("voice: build whisper request: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.endpoint, &body)
	if err != nil {
		return "", fmt.Errorf("voice: create whisper request: %w", err)
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Accept", "application/json")

	resp, err := w.client.Do(req)
	if err != nil {
		w.mu.Lock()
		failed := w.failed
		w.mu.Unlock()
		if failed != nil {
			return "", fmt.Errorf("voice: whisper request failed: %w (%v)", err, failed)
		}
		return "", fmt.Errorf("voice: whisper request failed: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		detail := strings.TrimSpace(readLimitedString(io.LimitReader(resp.Body, maxSTTErrorBytes)))
		detail = truncate(detail, 512)
		if detail != "" {
			return "", fmt.Errorf("voice: whisper request failed with status %d: %s", resp.StatusCode, detail)
		}
		return "", fmt.Errorf("voice: whisper request failed with status %d", resp.StatusCode)
	}

	data, err := io.ReadAll(io.LimitReader(resp.Body, maxWhisperResponseBytes))
	if err != nil {
		return "", fmt.Errorf("voice: read whisper response: %w", err)
	}
	var parsed struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(data, &parsed); err != nil {
		return "", fmt.Errorf("voice: decode whisper response: %w", err)
	}
	return strings.TrimSpace(parsed.Text), nil
}

// Close stops the whisper-server process and waits for the supervisor to exit.
func (w *WhisperTranscriber) Close() error {
	w.closeOnce.Do(func() {
		w.cancel()
	})
	<-w.done
	return nil
}

// tailBuffer is a concurrency-safe writer that keeps only the trailing bytes
// of a child process's combined stdout/stderr for error reporting.
type tailBuffer struct {
	mu   sync.Mutex
	data []byte
	max  int
}

func newTailBuffer(max int) *tailBuffer {
	if max <= 0 {
		max = 4096
	}
	return &tailBuffer{max: max}
}

func (b *tailBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.data = append(b.data, p...)
	if len(b.data) > b.max {
		b.data = append([]byte(nil), b.data[len(b.data)-b.max:]...)
	}
	return len(p), nil
}

func (b *tailBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return strings.TrimSpace(string(b.data))
}
