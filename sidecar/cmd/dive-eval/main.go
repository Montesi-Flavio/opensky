package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/agent"
	"github.com/icodehq/icode-dive/sidecar/internal/eval"
)

type wireMessage struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

type managedCmd struct {
	cmd      *exec.Cmd
	waitOnce sync.Once
	waitDone chan struct{}
	waitErr  error
}

func newManagedCmd(cmd *exec.Cmd) *managedCmd {
	return &managedCmd{cmd: cmd, waitDone: make(chan struct{})}
}

func (m *managedCmd) wait() error {
	m.waitOnce.Do(func() {
		m.waitErr = m.cmd.Wait()
		close(m.waitDone)
	})
	<-m.waitDone
	return m.waitErr
}

func (m *managedCmd) waitTimeout(timeout time.Duration) error {
	done := make(chan struct{})
	go func() {
		_ = m.wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-time.After(timeout):
		_ = m.stop()
		return fmt.Errorf("process did not exit within %s", timeout)
	}
}

func (m *managedCmd) stop() error {
	if m == nil || m.cmd == nil {
		return nil
	}
	if m.cmd.Process != nil {
		_ = m.cmd.Process.Kill()
	}
	return m.wait()
}

func main() {
	sidecarPath := flag.String("sidecar", "", "path to sidecar executable")
	fixturePath := flag.String("fixture", "", "path to fixture-app executable")
	tasksDir := flag.String("tasks", "", "directory of task JSON files")
	stateDir := flag.String("state-dir", "", "directory for per-task artifacts (default temporary)")
	reportPath := flag.String("report", "", "report JSON output path (default stdout)")
	policyMode := flag.String("policy", "auto", "policy mode passed to sidecar: review, auto, dry-run")
	approveMode := flag.String("approve", "auto", "approval handling: auto or deny")
	taskTimeout := flag.Duration("task-timeout", 2*time.Minute, "timeout per task")
	provider := flag.String("provider", "openai-compatible", "model provider passed to sidecar")
	baseURL := flag.String("base-url", "", "OpenAI-compatible base URL passed to sidecar")
	modelName := flag.String("model", "", "model name passed to sidecar")
	apiKeyEnv := flag.String("api-key-env", "ICODE_DIVE_API_KEY", "environment variable containing the model API key")
	flag.Parse()

	if *sidecarPath == "" || *fixturePath == "" || *tasksDir == "" {
		fmt.Fprintln(os.Stderr, "--sidecar, --fixture and --tasks are required")
		os.Exit(2)
	}
	if *approveMode != "auto" && *approveMode != "deny" {
		fmt.Fprintln(os.Stderr, "--approve must be auto or deny")
		os.Exit(2)
	}
	if *provider == "openai-compatible" && (strings.TrimSpace(*baseURL) == "" || strings.TrimSpace(*modelName) == "") {
		fmt.Fprintln(os.Stderr, "openai-compatible provider requires --base-url and --model")
		os.Exit(2)
	}
	tasks, err := eval.LoadTasks(*tasksDir)
	if err != nil {
		fmt.Fprintf(os.Stderr, "load tasks: %v\n", err)
		os.Exit(1)
	}

	report := eval.Report{Total: len(tasks)}
	started := time.Now()
	for _, task := range tasks {
		result := runTask(task, runConfig{
			sidecar:     *sidecarPath,
			fixture:     *fixturePath,
			stateDir:    *stateDir,
			policy:      *policyMode,
			approve:     *approveMode,
			taskTimeout: *taskTimeout,
			provider:    *provider,
			baseURL:     *baseURL,
			model:       *modelName,
			apiKeyEnv:   *apiKeyEnv,
		})
		if result.Passed {
			report.Passed++
		}
		report.Tasks = append(report.Tasks, result)
		status := "FAIL"
		if result.Passed {
			status = "PASS"
		}
		fmt.Printf("[%s] %s finish=%s iterations=%d approvals=%d duration=%dms %s\n",
			status, result.ID, result.FinishReason, result.Iterations, result.Approvals, result.DurationMs, result.Error)
	}
	report.DurationMs = time.Since(started).Milliseconds()

	data, err := json.MarshalIndent(report, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "encode report: %v\n", err)
		os.Exit(1)
	}
	if *reportPath != "" {
		if err := os.WriteFile(*reportPath, data, 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "write report: %v\n", err)
			os.Exit(1)
		}
	} else {
		fmt.Println(string(data))
	}
}

type runConfig struct {
	sidecar     string
	fixture     string
	stateDir    string
	policy      string
	approve     string
	taskTimeout time.Duration
	provider    string
	baseURL     string
	model       string
	apiKeyEnv   string
}

func runTask(task eval.Task, cfg runConfig) (result eval.TaskResult) {
	started := time.Now()
	result = eval.TaskResult{ID: task.ID}
	defer func() { result.DurationMs = time.Since(started).Milliseconds() }()

	artifactsDir := ""
	if strings.TrimSpace(cfg.stateDir) != "" {
		artifactsDir = filepath.Join(cfg.stateDir, task.ID)
		if err := os.MkdirAll(artifactsDir, 0o755); err != nil {
			result.Error = fmt.Sprintf("create artifacts dir: %v", err)
			return result
		}
	} else {
		dir, err := os.MkdirTemp("", "icode-dive-eval-"+task.ID+"-")
		if err != nil {
			result.Error = fmt.Sprintf("create temp dir: %v", err)
			return result
		}
		artifactsDir = dir
	}
	result.ArtifactsDir = artifactsDir
	statePath := filepath.Join(artifactsDir, "fixture-state.json")
	dataDir := filepath.Join(artifactsDir, "sidecar-data")

	// A state file left by an earlier run would satisfy the wait below before the
	// new fixture has written anything.
	if err := os.Remove(statePath); err != nil && !errors.Is(err, os.ErrNotExist) {
		result.Error = fmt.Sprintf("remove old fixture state: %v", err)
		return result
	}
	fixtureCmd := exec.Command(cfg.fixture, "--state", statePath)
	if err := fixtureCmd.Start(); err != nil {
		result.Error = fmt.Sprintf("start fixture: %v", err)
		return result
	}
	fixture := newManagedCmd(fixtureCmd)
	defer fixture.stop()
	if err := waitForStateFile(statePath, 6*time.Second); err != nil {
		result.Error = fmt.Sprintf("fixture did not initialize: %v", err)
		return result
	}
	time.Sleep(400 * time.Millisecond)

	sidecarArgs := []string{
		"--provider", cfg.provider,
		"--policy", cfg.policy,
		"--data-dir", dataDir,
		"--bridge", "auto",
		"--max-duration", cfg.taskTimeout.String(),
	}
	if strings.TrimSpace(cfg.baseURL) != "" {
		sidecarArgs = append(sidecarArgs, "--base-url", cfg.baseURL)
	}
	if strings.TrimSpace(cfg.model) != "" {
		sidecarArgs = append(sidecarArgs, "--model", cfg.model)
	}
	if task.MaxIterations > 0 {
		sidecarArgs = append(sidecarArgs, "--max-steps", strconv.Itoa(task.MaxIterations))
	}
	sidecarCmd := exec.Command(cfg.sidecar, sidecarArgs...)
	env := os.Environ()
	if apiKey := os.Getenv(cfg.apiKeyEnv); apiKey != "" {
		env = append(env, "ICODE_DIVE_API_KEY="+apiKey)
	}
	sidecarCmd.Env = env
	stdin, err := sidecarCmd.StdinPipe()
	if err != nil {
		result.Error = fmt.Sprintf("sidecar stdin: %v", err)
		return result
	}
	stdout, err := sidecarCmd.StdoutPipe()
	if err != nil {
		result.Error = fmt.Sprintf("sidecar stdout: %v", err)
		return result
	}
	var stderr lockedBuffer
	sidecarCmd.Stderr = &stderr
	if err := sidecarCmd.Start(); err != nil {
		result.Error = fmt.Sprintf("start sidecar: %v", err)
		return result
	}
	sidecar := newManagedCmd(sidecarCmd)
	defer sidecar.stop()

	lines := make(chan string, 256)
	scanner := bufio.NewScanner(stdout)
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)
	go func() {
		for scanner.Scan() {
			lines <- scanner.Text()
		}
		close(lines)
	}()

	writer := bufio.NewWriter(stdin)
	if err := writeJSONLine(writer, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "task.submit",
		"params":  map[string]any{"text": task.Instruction},
	}); err != nil {
		result.Error = fmt.Sprintf("submit task: %v", err)
		return result
	}

	nextRequestID := 2
	deadline := time.Now().Add(cfg.taskTimeout + 15*time.Second)
	finishReason := ""
	gotRunEnd := false
	for !gotRunEnd {
		remaining := time.Until(deadline)
		if remaining <= 0 {
			result.Error = "task timed out in eval harness"
			break
		}
		select {
		case line, ok := <-lines:
			if !ok {
				result.Error = "sidecar output closed before run_end"
				if stderrText := strings.TrimSpace(stderr.String()); stderrText != "" {
					result.Error += ": " + stderrText
				}
				gotRunEnd = true
				break
			}
			var msg wireMessage
			if err := json.Unmarshal([]byte(line), &msg); err != nil {
				result.Error = fmt.Sprintf("decode sidecar line: %v", err)
				continue
			}
			if len(msg.ID) > 0 {
				if msg.Error != nil && string(msg.ID) == "1" {
					result.Error = fmt.Sprintf("task.submit error: %s", msg.Error.Message)
					gotRunEnd = true
				}
				continue
			}
			if msg.Method != "event" {
				continue
			}
			var event agent.Event
			if err := json.Unmarshal(msg.Params, &event); err != nil {
				continue
			}
			switch event.Type {
			case agent.EventApprovalRequest:
				result.Approvals++
				allow := cfg.approve == "auto"
				if err := writeJSONLine(writer, map[string]any{
					"jsonrpc": "2.0",
					"id":      nextRequestID,
					"method":  "confirm.response",
					"params":  map[string]any{"requestId": event.RequestID, "allow": allow},
				}); err != nil {
					result.Error = fmt.Sprintf("send confirm.response: %v", err)
					gotRunEnd = true
				}
				nextRequestID++
			case agent.EventRunEnd:
				finishReason = string(event.FinishReason)
				result.Iterations = event.Iterations
				gotRunEnd = true
			}
		case <-time.After(remaining):
			result.Error = "task timed out in eval harness"
			gotRunEnd = true
		}
	}

	result.FinishReason = finishReason
	_ = stdin.Close()
	if err := sidecar.waitTimeout(3 * time.Second); err != nil && result.Error == "" {
		result.Error = fmt.Sprintf("sidecar shutdown: %v", err)
	}
	sidecar = nil // already waited/killed; avoid defer double handling? stop() is idempotent via waitOnce but kill on exited process harmless
	time.Sleep(150 * time.Millisecond)

	state, stateErr := eval.LoadState(statePath)
	if stateErr != nil {
		if result.Error == "" {
			result.Error = fmt.Sprintf("read fixture state: %v", stateErr)
		}
		return result
	}
	if result.Error != "" {
		return result
	}
	if err := eval.Check(task, state, finishReason); err != nil {
		result.Error = err.Error()
		return result
	}
	result.Passed = true
	return result
}

func writeJSONLine(w io.Writer, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if _, err := io.WriteString(w, string(data)+"\n"); err != nil {
		return err
	}
	if flusher, ok := w.(interface{ Flush() error }); ok {
		return flusher.Flush()
	}
	return nil
}

func waitForStateFile(path string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		if _, err := eval.LoadState(path); err == nil {
			return nil
		} else {
			lastErr = err
		}
		time.Sleep(100 * time.Millisecond)
	}
	if lastErr == nil {
		lastErr = errors.New("timeout")
	}
	return lastErr
}
