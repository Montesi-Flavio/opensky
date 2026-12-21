package sidecarclient

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync"
	"time"
)

type ProcessOptions struct {
	Binary string
	Args   []string
	// Env defaults to os.Environ() when nil.
	Env    []string
	Stderr io.Writer
}

// Process owns one sidecar child process and its NDJSON client.
type Process struct {
	cmd     *exec.Cmd
	client  *Client
	stdin   io.WriteCloser
	done    chan struct{}
	waitErr error
	closeMu sync.Mutex
	closed  bool
}

func StartProcess(ctx context.Context, opts ProcessOptions) (*Process, error) {
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	binary := strings.TrimSpace(opts.Binary)
	if binary == "" {
		return nil, errors.New("sidecar binary path is required")
	}
	cmd := exec.Command(binary, opts.Args...)
	if opts.Env != nil {
		cmd.Env = append([]string(nil), opts.Env...)
	} else {
		cmd.Env = os.Environ()
	}
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, fmt.Errorf("sidecar stdin pipe: %w", err)
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("sidecar stdout pipe: %w", err)
	}
	if opts.Stderr != nil {
		cmd.Stderr = opts.Stderr
	} else {
		cmd.Stderr = io.Discard
	}
	configureCommand(cmd)
	if err := cmd.Start(); err != nil {
		_ = stdin.Close()
		return nil, fmt.Errorf("start sidecar process: %w", err)
	}
	p := &Process{
		cmd:    cmd,
		client: NewClient(stdout, stdin),
		stdin:  stdin,
		done:   make(chan struct{}),
	}
	go func() {
		p.waitErr = cmd.Wait()
		close(p.done)
	}()
	return p, nil
}

func (p *Process) Client() *Client {
	if p == nil {
		return nil
	}
	return p.client
}

// PID returns the child process id, or 0 when not running.
func (p *Process) PID() int {
	if p == nil || p.cmd == nil || p.cmd.Process == nil {
		return 0
	}
	return p.cmd.Process.Pid
}

// Done closes when the sidecar process exits.
func (p *Process) Done() <-chan struct{} {
	if p == nil {
		closed := make(chan struct{})
		close(closed)
		return closed
	}
	return p.done
}

// WaitErr returns the process exit error once Done is closed.
func (p *Process) WaitErr() error {
	if p == nil {
		return nil
	}
	<-p.done
	return p.waitErr
}

// Shutdown closes sidecar stdin, waits for exit, and kills it after timeout.
func (p *Process) Shutdown(timeout time.Duration) error {
	if p == nil {
		return nil
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	p.closeMu.Lock()
	if p.closed {
		p.closeMu.Unlock()
		return nil
	}
	p.closed = true
	p.closeMu.Unlock()

	_ = p.stdin.Close()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case <-p.done:
		if p.waitErr != nil {
			return fmt.Errorf("sidecar exited: %w", p.waitErr)
		}
		return nil
	case <-timer.C:
		_ = p.cmd.Process.Kill()
		<-p.done
		if p.waitErr != nil {
			return fmt.Errorf("sidecar did not exit within %s and was killed: %w", timeout, p.waitErr)
		}
		return fmt.Errorf("sidecar did not exit within %s and was killed", timeout)
	}
}
