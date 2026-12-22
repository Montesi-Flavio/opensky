package agenthost

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

const (
	defaultStartTimeout = 8 * time.Second
	defaultDialTimeout  = 2 * time.Second
)

// Options configures a Supervisor. EntryPath and NodeRuntime are normally
// injected by the desktop shell so packaged and development layouts can point
// at the same independent Agent Host bundle.
type Options struct {
	Dir               string
	EntryPath         string
	NodeRuntime       string
	ElectronRunAsNode bool
	BaseEnv           []string
	StartTimeout      time.Duration
	DialTimeout       time.Duration
	EventHandler      func(Event)
}

// Supervisor lazily starts or reconnects to the detached Agent Host process.
type Supervisor struct {
	options Options

	mu     sync.Mutex
	client *Client

	handlerMu sync.RWMutex
	handler   func(Event)
}

func NewSupervisor(options Options) (*Supervisor, error) {
	if strings.TrimSpace(options.Dir) == "" {
		return nil, errors.New("agent host directory is required")
	}
	if options.StartTimeout <= 0 {
		options.StartTimeout = defaultStartTimeout
	}
	if options.DialTimeout <= 0 {
		options.DialTimeout = defaultDialTimeout
	}
	options.Dir = filepath.Clean(options.Dir)
	return &Supervisor{options: options, handler: options.EventHandler}, nil
}

func (s *Supervisor) SetEventHandler(handler func(Event)) {
	s.handlerMu.Lock()
	s.handler = handler
	s.handlerMu.Unlock()
}

func (s *Supervisor) handleEvent(event Event) {
	s.handlerMu.RLock()
	handler := s.handler
	s.handlerMu.RUnlock()
	if handler != nil {
		handler(event)
	}
}

func (s *Supervisor) Ensure(ctx context.Context) (*Client, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil && !s.client.Closed() {
		return s.client, nil
	}
	s.client = nil

	if client, err := s.tryConnect(ctx); err == nil {
		s.client = client
		return client, nil
	}

	if err := s.spawnHost(); err != nil {
		return nil, err
	}
	deadline := time.Now().Add(s.options.StartTimeout)
	var lastErr error
	for {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if time.Now().After(deadline) {
			detail := s.launchLogTail()
			if detail != "" {
				return nil, fmt.Errorf("agent host did not become ready: %w: %s", lastErr, detail)
			}
			return nil, fmt.Errorf("agent host did not become ready: %w", lastErr)
		}
		client, err := s.tryConnect(ctx)
		if err == nil {
			s.client = client
			return client, nil
		}
		lastErr = err
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(75 * time.Millisecond):
		}
	}
}

func (s *Supervisor) tryConnect(ctx context.Context) (*Client, error) {
	meta, token, err := s.readConnectionInfo()
	if err != nil {
		return nil, err
	}
	dialCtx, cancel := context.WithTimeout(ctx, s.options.DialTimeout)
	defer cancel()
	return Dial(dialCtx, meta.Socket, token, s.handleEvent)
}

func (s *Supervisor) readConnectionInfo() (HostMeta, string, error) {
	meta, err := ReadMeta(s.options.Dir)
	if err != nil {
		return HostMeta{}, "", err
	}
	if strings.TrimSpace(meta.Socket) == "" {
		return HostMeta{}, "", errors.New("agent host meta.json has no socket")
	}
	tokenPath := meta.TokenFile
	if strings.TrimSpace(tokenPath) == "" {
		tokenPath = filepath.Join(s.options.Dir, "token")
	}
	raw, err := os.ReadFile(tokenPath)
	if err != nil {
		return HostMeta{}, "", fmt.Errorf("read agent host token: %w", err)
	}
	token := strings.TrimSpace(string(raw))
	if token == "" {
		return HostMeta{}, "", errors.New("agent host token is empty")
	}
	return meta, token, nil
}

func ReadMeta(dir string) (HostMeta, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "meta.json"))
	if err != nil {
		return HostMeta{}, err
	}
	var meta HostMeta
	if err := json.Unmarshal(raw, &meta); err != nil {
		return HostMeta{}, fmt.Errorf("decode agent host meta.json: %w", err)
	}
	if meta.Pid <= 0 {
		return HostMeta{}, errors.New("agent host meta.json has invalid pid")
	}
	return meta, nil
}

func (s *Supervisor) spawnHost() error {
	if err := os.MkdirAll(s.options.Dir, 0o700); err != nil {
		return fmt.Errorf("prepare agent host directory: %w", err)
	}
	if err := os.Chmod(s.options.Dir, 0o700); err != nil {
		// Best effort; host verifies POSIX modes and refuses unsafe directories.
	}
	runtimePath, err := s.resolveNodeRuntime()
	if err != nil {
		return err
	}
	entryPath, err := s.resolveEntryPath()
	if err != nil {
		return err
	}
	logFile, err := os.OpenFile(
		filepath.Join(s.options.Dir, "host-launch.log"),
		os.O_CREATE|os.O_WRONLY|os.O_APPEND,
		0o600,
	)
	if err != nil {
		return fmt.Errorf("open agent host launch log: %w", err)
	}
	cmd := exec.Command(runtimePath, entryPath)
	env := append([]string(nil), s.options.BaseEnv...)
	if len(env) == 0 {
		env = os.Environ()
	}
	env = append(env, "ICODE_DIVE_AGENT_HOST_DIR="+s.options.Dir)
	if s.electronRunAsNode(runtimePath) {
		env = append(env, "ELECTRON_RUN_AS_NODE=1")
	}
	cmd.Env = env
	cmd.Stdout = logFile
	cmd.Stderr = logFile
	cmd.Stdin = nil
	detachProcess(cmd)
	if err := cmd.Start(); err != nil {
		_ = logFile.Close()
		return fmt.Errorf("start agent host: %w", err)
	}
	_ = logFile.Close()
	if cmd.Process != nil {
		_ = cmd.Process.Release()
	}
	return nil
}

func (s *Supervisor) electronRunAsNode(runtimePath string) bool {
	if s.options.ElectronRunAsNode {
		return true
	}
	raw := strings.ToLower(strings.TrimSpace(os.Getenv("ICODE_DIVE_AGENT_HOST_NODE_ELECTRON")))
	if raw == "1" || raw == "true" || raw == "yes" {
		return true
	}
	base := strings.ToLower(filepath.Base(runtimePath))
	return strings.Contains(base, "electron")
}

func (s *Supervisor) resolveNodeRuntime() (string, error) {
	candidates := []string{
		strings.TrimSpace(s.options.NodeRuntime),
		strings.TrimSpace(os.Getenv("ICODE_DIVE_AGENT_HOST_NODE")),
	}
	for _, candidate := range candidates {
		if candidate == "" {
			continue
		}
		if strings.ContainsRune(candidate, os.PathSeparator) || filepath.IsAbs(candidate) {
			if isFile(candidate) {
				return candidate, nil
			}
			continue
		}
		if resolved, err := exec.LookPath(candidate); err == nil {
			return resolved, nil
		}
	}
	if resolved, err := exec.LookPath("node"); err == nil {
		return resolved, nil
	}
	return "", errors.New("Agent Host requires a Node runtime (set ICODE_DIVE_AGENT_HOST_NODE)")
}

func (s *Supervisor) resolveEntryPath() (string, error) {
	explicit := []string{
		strings.TrimSpace(s.options.EntryPath),
		strings.TrimSpace(os.Getenv("ICODE_DIVE_AGENT_HOST_ENTRY")),
	}
	for _, candidate := range explicit {
		if candidate == "" {
			continue
		}
		if isFile(candidate) {
			absolute, err := filepath.Abs(candidate)
			if err == nil {
				return absolute, nil
			}
			return candidate, nil
		}
		return "", fmt.Errorf("Agent Host entry not found at %s", candidate)
	}
	var roots []string
	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		roots = append(roots, exeDir, filepath.Dir(exeDir))
	}
	if cwd, err := os.Getwd(); err == nil {
		roots = append(roots, cwd)
	}
	for _, root := range roots {
		candidates := []string{
			filepath.Join(root, "agent-host", "dist", "index.js"),
			filepath.Join(root, "..", "agent-host", "dist", "index.js"),
			filepath.Join(root, "..", "Resources", "agent-host", "dist", "index.js"),
		}
		for _, candidate := range candidates {
			if isFile(candidate) {
				absolute, err := filepath.Abs(candidate)
				if err == nil {
					return absolute, nil
				}
				return candidate, nil
			}
		}
	}
	return "", errors.New("Agent Host entry not found (set ICODE_DIVE_AGENT_HOST_ENTRY)")
}

func (s *Supervisor) launchLogTail() string {
	raw, err := os.ReadFile(filepath.Join(s.options.Dir, "host-launch.log"))
	if err != nil {
		return ""
	}
	text := strings.TrimSpace(string(raw))
	if len(text) > 1000 {
		text = text[len(text)-1000:]
	}
	return text
}

func isFile(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func (s *Supervisor) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.client != nil {
		err := s.client.Close()
		s.client = nil
		return err
	}
	return nil
}

// Client returns the current connection if one exists. It is used by tests.
func (s *Supervisor) Client() *Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.client
}
