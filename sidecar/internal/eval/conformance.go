package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/rpc"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

// ConformanceCheck is one pass/fail protocol check.
type ConformanceCheck struct {
	Name       string `json:"name"`
	Passed     bool   `json:"passed"`
	Detail     string `json:"detail,omitempty"`
	DurationMs int64  `json:"durationMs"`
}

// ConformanceReport is the offline protocol conformance result.
type ConformanceReport struct {
	Passed  bool               `json:"passed"`
	Version string             `json:"version,omitempty"`
	Checks  []ConformanceCheck `json:"checks"`
}

// ConformanceOptions configures the offline mock-provider conformance run.
type ConformanceOptions struct {
	SidecarBinary string
	DataDir       string
}

// RunConformance drives the sidecar with the offline mock provider and checks
// protocol behavior, tool-free turns, RPC errors, run recording and credential
// hygiene. It never needs or stores an API key.
func RunConformance(ctx context.Context, opts ConformanceOptions) (*ConformanceReport, error) {
	dataDir := opts.DataDir
	cleanup := func() {}
	if dataDir == "" {
		var err error
		dataDir, err = os.MkdirTemp("", "icode-dive-conformance-*")
		if err != nil {
			return nil, err
		}
		cleanup = func() { _ = os.RemoveAll(dataDir) }
	}
	defer cleanup()

	client, err := StartSidecar(SidecarOptions{
		Binary:    opts.SidecarBinary,
		Bridge:    "mock",
		Policy:    "auto",
		DataDir:   dataDir,
		ExtraArgs: []string{"--enable-mock-provider"},
		Stderr:    os.Stderr,
	})
	if err != nil {
		return nil, err
	}
	defer client.Close()

	report := &ConformanceReport{}
	add := func(name string, started time.Time, detail string, err error) bool {
		check := ConformanceCheck{Name: name, Passed: err == nil, DurationMs: time.Since(started).Milliseconds()}
		if err != nil {
			check.Detail = err.Error()
		} else {
			check.Detail = detail
		}
		report.Checks = append(report.Checks, check)
		return err == nil
	}
	runCtx, cancel := context.WithTimeout(ctx, 45*time.Second)
	defer cancel()

	// 1. ping + version
	started := time.Now()
	ping, err := client.Ping(runCtx)
	if err == nil && !ping.Pong {
		err = errors.New("pong was false")
	}
	report.Version = ping.Version
	pingOK := add("ping", started, "version "+ping.Version, err)

	// 2. provider registry
	started = time.Now()
	providers, err := client.ListProviders(runCtx)
	providerIDs := map[string]bool{}
	for _, p := range providers {
		providerIDs[p.ID] = true
	}
	if err == nil {
		for _, want := range []string{"mock", "qwen", "gemini"} {
			if !providerIDs[want] {
				err = fmt.Errorf("missing provider %q (got %v)", want, providerIDs)
				break
			}
		}
	}
	add("providers.list", started, "mock, qwen, gemini registered", err)

	if !pingOK {
		report.Passed = false
		return report, nil
	}

	// 3. start mock session
	started = time.Now()
	sid := ""
	startResult, startErr := client.StartLive(runCtx, map[string]any{
		"provider":    "mock",
		"outputAudio": true,
		"video":       map[string]any{"enabled": true, "fps": 1},
	})
	if startErr == nil {
		sid = startResult.SessionID
		if sid == "" {
			startErr = errors.New("live.start returned empty sessionId")
		}
	}
	add("live.start", started, "session "+sid, startErr)

	if sid != "" {
		// 4. wait for listening state
		started = time.Now()
		waitErr := waitForEvent(runCtx, client, sid, 15*time.Second, func(ev live.Event) bool {
			return ev.Type == live.EventState && ev.State == live.StateListening
		})
		add("state.listening", started, "ready/listening emitted", waitErr)

		// 5. text turn with output audio + transcript + usage + turn_end
		started = time.Now()
		turnErr := checkMockTextTurn(runCtx, client, sid)
		add("mock.text_turn", started, "transcript, text, audio, turn_end", turnErr)

		// 6. busy error while a session is active
		started = time.Now()
		_, busyErr := client.StartLive(runCtx, map[string]any{"provider": "mock"})
		busyErr = expectRPCError(busyErr, rpc.CodeLiveBusy)
		add("error.live_busy", started, fmt.Sprintf("code %d", rpc.CodeLiveBusy), busyErr)

		// 7. unknown approval id
		started = time.Now()
		approvalErr := client.Confirm(runCtx, "missing-approval-id", true)
		approvalErr = expectRPCError(approvalErr, rpc.CodeApprovalNotFound)
		add("error.approval_not_found", started, fmt.Sprintf("code %d", rpc.CodeApprovalNotFound), approvalErr)

		// 8. stop + closed + run recording
		started = time.Now()
		stopErr := client.Stop(runCtx, sid)
		if stopErr == nil {
			stopErr = waitForEvent(runCtx, client, sid, 5*time.Second, func(ev live.Event) bool {
				return ev.Type == live.EventClosed
			})
		}
		detail := "closed and run recorded"
		if stopErr == nil {
			if err := checkRunRecorded(dataDir, sid); err != nil {
				stopErr = err
			}
		}
		add("live.stop_and_record", started, detail, stopErr)
	}

	// 9. invalid provider maps to invalid params
	started = time.Now()
	_, invalidErr := client.StartLive(runCtx, map[string]any{"provider": "does-not-exist"})
	invalidErr = expectRPCError(invalidErr, rpc.CodeInvalidParams)
	add("error.invalid_provider", started, fmt.Sprintf("code %d", rpc.CodeInvalidParams), invalidErr)

	// 10. credential hygiene: no configured key appears in recorded artifacts
	started = time.Now()
	hygieneErr := checkNoCredentialInArtifacts(dataDir)
	add("credentials.not_recorded", started, "no credential values found in local artifacts", hygieneErr)

	report.Passed = true
	for _, check := range report.Checks {
		if !check.Passed {
			report.Passed = false
			break
		}
	}
	return report, nil
}

func waitForEvent(ctx context.Context, client *Client, sid string, timeout time.Duration, pred func(live.Event) bool) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("timed out waiting for event on %s", sid)
		case ev, ok := <-client.Events():
			if !ok {
				return errors.New("sidecar event stream closed")
			}
			if ev.SessionID != "" && ev.SessionID != sid {
				continue
			}
			if ev.Type == live.EventError {
				return fmt.Errorf("provider error %s: %s", ev.Code, ev.Message)
			}
			if pred(ev) {
				return nil
			}
		}
	}
}

func checkMockTextTurn(ctx context.Context, client *Client, sid string) error {
	start := time.Now()
	if err := client.SendText(ctx, sid, "conformance ping"); err != nil {
		return err
	}
	var (
		gotTranscript bool
		gotText       bool
		gotAudio      bool
		gotTurnEnd    bool
	)
	timer := time.NewTimer(10 * time.Second)
	defer timer.Stop()
	for !gotTurnEnd {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-timer.C:
			return fmt.Errorf("timed out after %s waiting for turn_end (transcript=%v text=%v audio=%v)",
				time.Since(start), gotTranscript, gotText, gotAudio)
		case ev, ok := <-client.Events():
			if !ok {
				return errors.New("sidecar event stream closed")
			}
			if ev.SessionID != "" && ev.SessionID != sid {
				continue
			}
			switch ev.Type {
			case live.EventInputTranscript:
				if ev.Final && ev.Text == "conformance ping" {
					gotTranscript = true
				}
			case live.EventOutputText:
				if strings.Contains(ev.Delta, "Mock live") || strings.Contains(ev.Text, "Mock live") {
					gotText = true
				}
			case live.EventOutputAudio:
				if len(ev.PCM) > 0 {
					gotAudio = true
				}
			case live.EventTurnEnd:
				gotTurnEnd = true
			case live.EventError:
				return fmt.Errorf("provider error %s: %s", ev.Code, ev.Message)
			}
		}
	}
	if !gotTranscript || !gotText || !gotAudio {
		return fmt.Errorf("missing turn events: transcript=%v text=%v audio=%v", gotTranscript, gotText, gotAudio)
	}
	return nil
}

func expectRPCError(err error, wantCode int) error {
	if err == nil {
		return fmt.Errorf("expected rpc error %d, got success", wantCode)
	}
	var rpcErr *RPCError
	if !errors.As(err, &rpcErr) {
		return fmt.Errorf("expected rpc error %d, got %v", wantCode, err)
	}
	if rpcErr.Code != wantCode {
		return fmt.Errorf("expected rpc error %d, got %d (%s)", wantCode, rpcErr.Code, rpcErr.Message)
	}
	return nil
}

func checkRunRecorded(dataDir, sid string) error {
	runsDir := filepath.Join(dataDir, "runs")
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		return fmt.Errorf("read runs dir: %w", err)
	}
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		data, err := os.ReadFile(filepath.Join(runsDir, entry.Name(), "run.json"))
		if err != nil {
			continue
		}
		var meta store.RunMeta
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		if meta.TaskID == sid {
			if meta.Mode != "mock" || meta.FinishReason == "" {
				return fmt.Errorf("unexpected run metadata: mode=%q finish=%q", meta.Mode, meta.FinishReason)
			}
			if _, err := os.Stat(filepath.Join(runsDir, entry.Name(), "journal.jsonl")); err != nil {
				return fmt.Errorf("journal.jsonl missing: %w", err)
			}
			return nil
		}
	}
	return fmt.Errorf("no run.json recorded for session %s", sid)
}

func checkNoCredentialInArtifacts(dataDir string) error {
	secret := strings.TrimSpace(os.Getenv("ICODE_DIVE_LIVE_API_KEY"))
	if secret == "" {
		return nil
	}
	return filepath.WalkDir(dataDir, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		if strings.Contains(string(data), secret) {
			return fmt.Errorf("credential value found in %s", path)
		}
		return nil
	})
}
