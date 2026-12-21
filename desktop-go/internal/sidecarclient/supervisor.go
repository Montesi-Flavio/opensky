package sidecarclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

// Status is the host-facing sidecar lifecycle state.
type Status struct {
	Alive   bool   `json:"alive"`
	PID     int    `json:"pid,omitempty"`
	Message string `json:"message,omitempty"`
}

// PingResult mirrors the sidecar ping response.
type PingResult struct {
	Pong            bool   `json:"pong"`
	Version         string `json:"version"`
	ProtocolVersion int    `json:"protocolVersion,omitempty"`
}

// ConfigView mirrors the non-secret sidecar config.get response.
type ConfigView struct {
	Version string `json:"version"`
	Bridge  string `json:"bridge,omitempty"`
	Policy  string `json:"policy"`
}

// LaunchConfig is the command line and environment for one sidecar start.
type LaunchConfig struct {
	Args []string
	Env  []string
}

type SupervisorOptions struct {
	Binary          string
	LogPath         string
	LogWriter       io.Writer
	Launch          func() (LaunchConfig, error)
	CallTimeout     time.Duration
	ShutdownTimeout time.Duration
	PingTimeout     time.Duration
	OnStatus        func(Status)
	OnConfigChanged func(*ConfigView)
	OnLiveEvent     func(json.RawMessage)
	OnNotification  func(method string, params json.RawMessage)
}

type runningSidecar struct {
	proc    *Process
	logFile *os.File
	logOnce sync.Once
}

func (r *runningSidecar) closeLog() {
	if r == nil {
		return
	}
	r.logOnce.Do(func() {
		if r.logFile != nil {
			_ = r.logFile.Close()
		}
	})
}

// Supervisor owns the sidecar process lifecycle, config refresh, live-event
// forwarding and status callbacks for the Go desktop host.
type Supervisor struct {
	opts SupervisorOptions

	mu      sync.Mutex
	running *runningSidecar
	status  Status
	config  *ConfigView
}

func NewSupervisor(opts SupervisorOptions) *Supervisor {
	if opts.CallTimeout <= 0 {
		opts.CallTimeout = 5 * time.Second
	}
	if opts.ShutdownTimeout <= 0 {
		opts.ShutdownTimeout = 2 * time.Second
	}
	if opts.PingTimeout <= 0 {
		opts.PingTimeout = 4 * time.Second
	}
	return &Supervisor{
		opts:   opts,
		status: Status{Alive: false, Message: "starting sidecar…"},
	}
}

func (s *Supervisor) Start() error {
	s.mu.Lock()
	if s.running != nil {
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()

	var launch LaunchConfig
	if s.opts.Launch != nil {
		cfg, err := s.opts.Launch()
		if err != nil {
			s.publishStatus(Status{Alive: false, Message: "failed to start sidecar: " + err.Error()})
			return err
		}
		launch = cfg
	}

	var logFile *os.File
	stderr := s.opts.LogWriter
	if path := strings.TrimSpace(s.opts.LogPath); path != "" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			err = fmt.Errorf("create sidecar log directory: %w", err)
			s.publishStatus(Status{Alive: false, Message: "failed to start sidecar: " + err.Error()})
			return err
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
		if err != nil {
			err = fmt.Errorf("open sidecar log: %w", err)
			s.publishStatus(Status{Alive: false, Message: "failed to start sidecar: " + err.Error()})
			return err
		}
		logFile = f
		if stderr != nil {
			stderr = io.MultiWriter(f, stderr)
		} else {
			stderr = f
		}
	}
	if stderr == nil {
		stderr = io.Discard
	}

	proc, err := StartProcess(context.Background(), ProcessOptions{
		Binary: s.opts.Binary,
		Args:   launch.Args,
		Env:    launch.Env,
		Stderr: stderr,
	})
	if err != nil {
		if logFile != nil {
			_ = logFile.Close()
		}
		s.publishStatus(Status{Alive: false, Message: "failed to start sidecar: " + err.Error()})
		return err
	}

	running := &runningSidecar{proc: proc, logFile: logFile}
	s.mu.Lock()
	if s.running != nil {
		// Another Start won the race.
		s.mu.Unlock()
		_ = proc.Shutdown(s.opts.ShutdownTimeout)
		running.closeLog()
		return nil
	}
	s.running = running
	status := Status{Alive: true, PID: proc.PID()}
	s.status = status
	s.mu.Unlock()

	s.emitStatus(status)
	go s.watch(running)
	go s.dispatchNotifications(running)
	return nil
}

func (s *Supervisor) watch(running *runningSidecar) {
	<-running.proc.Done()
	waitErr := running.proc.WaitErr()

	s.mu.Lock()
	current := s.running == running
	if current {
		s.running = nil
		s.config = nil
	}
	s.mu.Unlock()
	running.closeLog()
	if !current {
		return
	}

	message := "sidecar exited"
	if waitErr != nil {
		message = "sidecar exited: " + waitErr.Error()
	}
	s.publishStatus(Status{Alive: false, Message: message})
	s.emitConfigChanged(nil)
}

func (s *Supervisor) dispatchNotifications(running *runningSidecar) {
	client := running.proc.Client()
	if client == nil {
		return
	}
	for {
		select {
		case <-running.proc.Done():
			return
		case <-client.Done():
			return
		case note := <-client.Notifications():
			if s.opts.OnNotification != nil {
				s.opts.OnNotification(note.Method, append(json.RawMessage(nil), note.Params...))
			}
			if note.Method == "live.event" && s.opts.OnLiveEvent != nil {
				s.opts.OnLiveEvent(append(json.RawMessage(nil), note.Params...))
			}
		}
	}
}

func (s *Supervisor) Shutdown() error {
	s.mu.Lock()
	running := s.running
	s.running = nil
	s.config = nil
	s.mu.Unlock()

	if running == nil {
		return nil
	}
	err := running.proc.Shutdown(s.opts.ShutdownTimeout)
	running.closeLog()
	s.publishStatus(Status{Alive: false, Message: "sidecar stopped"})
	return err
}

// Restart stops the current sidecar, starts a fresh one, waits for ping and
// refreshes config.get.
func (s *Supervisor) Restart(ctx context.Context, onRestarting func(Status)) error {
	restarting := Status{Alive: false, Message: "restarting sidecar…"}

	s.mu.Lock()
	running := s.running
	s.running = nil
	s.config = nil
	s.status = restarting
	s.mu.Unlock()

	s.emitConfigChanged(nil)
	if running != nil {
		_ = running.proc.Shutdown(s.opts.ShutdownTimeout)
		running.closeLog()
	}
	s.emitStatus(restarting)
	if onRestarting != nil {
		onRestarting(restarting)
	}

	if err := s.Start(); err != nil {
		return err
	}
	if err := s.WaitForPing(ctx, s.opts.PingTimeout); err != nil {
		return err
	}
	return s.RefreshConfig(ctx)
}

// WaitForPing waits until the sidecar answers ping or timeout/context expires.
func (s *Supervisor) WaitForPing(ctx context.Context, timeout time.Duration) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = s.opts.PingTimeout
	}
	deadline := time.Now().Add(timeout)
	var lastErr error
	for {
		if s.client() == nil {
			return errors.New("sidecar is not running")
		}
		remaining := time.Until(deadline)
		if remaining <= 0 {
			if lastErr != nil {
				return fmt.Errorf("sidecar did not become ready: %w", lastErr)
			}
			return errors.New("sidecar did not become ready")
		}
		callTimeout := s.opts.CallTimeout
		if remaining < callTimeout {
			callTimeout = remaining
		}
		callCtx, cancel := context.WithTimeout(ctx, callTimeout)
		var ping PingResult
		err := s.Request(callCtx, "ping", nil, &ping)
		cancel()
		if err == nil {
			return nil
		}
		lastErr = err
		wait := 100 * time.Millisecond
		if remaining < wait {
			wait = remaining
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}

func (s *Supervisor) RefreshConfig(ctx context.Context) error {
	var config ConfigView
	if err := s.Request(ctx, "config.get", nil, &config); err != nil {
		return err
	}
	s.mu.Lock()
	s.config = &config
	s.mu.Unlock()
	s.emitConfigChanged(&config)
	return nil
}

func (s *Supervisor) QueryActiveWindow(ctx context.Context) (json.RawMessage, error) {
	var raw json.RawMessage
	if err := s.Request(ctx, "window.active", nil, &raw); err != nil {
		return nil, err
	}
	return raw, nil
}

func (s *Supervisor) Request(ctx context.Context, method string, params, out any) error {
	client := s.client()
	if client == nil {
		return errors.New("sidecar is not running")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	callCtx, cancel := context.WithTimeout(ctx, s.opts.CallTimeout)
	defer cancel()
	return client.Call(callCtx, method, params, out)
}

func (s *Supervisor) Notify(method string, params any) error {
	client := s.client()
	if client == nil {
		return errors.New("sidecar is not running")
	}
	return client.Notify(method, params)
}

func (s *Supervisor) Status() Status {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

func (s *Supervisor) Configuration() *ConfigView {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.config == nil {
		return nil
	}
	copied := *s.config
	return &copied
}

func (s *Supervisor) client() *Client {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.running == nil {
		return nil
	}
	return s.running.proc.Client()
}

func (s *Supervisor) publishStatus(status Status) {
	s.mu.Lock()
	s.status = status
	s.mu.Unlock()
	s.emitStatus(status)
}

func (s *Supervisor) emitStatus(status Status) {
	if s.opts.OnStatus != nil {
		s.opts.OnStatus(status)
	}
}

func (s *Supervisor) emitConfigChanged(config *ConfigView) {
	if s.opts.OnConfigChanged == nil {
		return
	}
	if config == nil {
		s.opts.OnConfigChanged(nil)
		return
	}
	copied := *config
	s.opts.OnConfigChanged(&copied)
}
