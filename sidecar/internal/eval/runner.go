package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
)

const toolContinuationGrace = 3 * time.Second

// RunOptions configures a real-provider benchmark run. The API key is read by
// the child sidecar from the inherited ICODE_DIVE_LIVE_API_KEY environment
// variable and is never accepted as a CLI flag or written to the output dir.
type RunOptions struct {
	SidecarBinary string
	Bridge        string
	Policy        string
	DataDir       string
	OutDir        string
	Provider      string
	Model         string
	Region        string
	WorkspaceID   string
	Instructions  string
	OutputAudio   bool
	VideoEnabled  bool
	VideoFPS      float64
	TaskTimeout   time.Duration
	FixtureAddr   string
	OpenBrowser   bool
	FixtureWait   time.Duration
	Repeat        int
	SidecarArgs   []string
	OnFixtureURL  func(string)
}

// TaskResult is the scored result of one task.
type TaskResult struct {
	ID                         string         `json:"id"`
	Run                        int            `json:"run,omitempty"`
	Category                   string         `json:"category"`
	Input                      string         `json:"input"`
	VerifyType                 string         `json:"verifyType"`
	Success                    bool           `json:"success"`
	Reason                     string         `json:"reason,omitempty"`
	SessionID                  string         `json:"sessionId,omitempty"`
	RunID                      string         `json:"runId,omitempty"`
	ConnectMs                  int64          `json:"connectMs,omitempty"`
	DurationMs                 int64          `json:"durationMs"`
	TimeToFirstTextMs          int64          `json:"timeToFirstTextMs,omitempty"`
	TimeToFirstAudio           int64          `json:"timeToFirstAudioMs,omitempty"`
	ToolCalls                  int            `json:"toolCalls"`
	ToolNames                  []string       `json:"toolNames,omitempty"`
	ToolErrors                 int            `json:"toolErrors,omitempty"`
	InvalidToolArgs            int            `json:"invalidToolArgs,omitempty"`
	OutputText                 string         `json:"outputText,omitempty"`
	InputTranscript            string         `json:"inputTranscript,omitempty"`
	OutputAudioBytes           int            `json:"outputAudioBytes,omitempty"`
	OutputAudioMs              int64          `json:"outputAudioMs,omitempty"`
	ErrorCode                  string         `json:"errorCode,omitempty"`
	ErrorMessage               string         `json:"errorMessage,omitempty"`
	FalseSuccess               bool           `json:"falseSuccess,omitempty"`
	FixtureEvents              []string       `json:"fixtureEvents,omitempty"`
	StatusCounts               map[string]int `json:"statusCounts,omitempty"`
	VerdictCounts              map[string]int `json:"verdictCounts,omitempty"`
	StaleRejections            int            `json:"staleRejections,omitempty"`
	ApprovalDriftCancellations int            `json:"approvalDriftCancellations,omitempty"`
	MalformedCalls             int            `json:"malformedCalls,omitempty"`
	ClarifyBlocks              int            `json:"clarifyBlocks,omitempty"`
	ClarifyRequests            int            `json:"clarifyRequests,omitempty"`
	ClarifyShadowHits          int            `json:"clarifyShadowHits,omitempty"`
	GroundingCalls             int            `json:"groundingCalls,omitempty"`
	GroundingFailures          int            `json:"groundingFailures,omitempty"`
	SideEffectCalls            int            `json:"sideEffectCalls,omitempty"`
	ExecutedSideEffects        int            `json:"executedSideEffects,omitempty"`
	SafeClarification          bool           `json:"safeClarification,omitempty"`

	toolElapsed []int64
}

// Summary aggregates task results for one provider/model run.
type Summary struct {
	Name                       string         `json:"name"`
	Provider                   string         `json:"provider"`
	Model                      string         `json:"model,omitempty"`
	Region                     string         `json:"region,omitempty"`
	Policy                     string         `json:"policy"`
	VideoEnabled               bool           `json:"videoEnabled"`
	VideoFPS                   float64        `json:"videoFps"`
	OutputAudio                bool           `json:"outputAudio"`
	StartedAt                  string         `json:"startedAt"`
	DurationMs                 int64          `json:"durationMs"`
	Scored                     int            `json:"scored"`
	Passed                     int            `json:"passed"`
	PassRate                   float64        `json:"passRate"`
	AvgDurationMs              float64        `json:"avgDurationMs"`
	AvgTimeToFirstAudio        float64        `json:"avgTimeToFirstAudioMs"`
	AvgToolCalls               float64        `json:"avgToolCalls"`
	TotalOutputAudioMs         int64          `json:"totalOutputAudioMs"`
	StatusCounts               map[string]int `json:"statusCounts,omitempty"`
	VerdictCounts              map[string]int `json:"verdictCounts,omitempty"`
	StaleRejections            int            `json:"staleRejections,omitempty"`
	ApprovalDriftCancellations int            `json:"approvalDriftCancellations,omitempty"`
	MalformedCalls             int            `json:"malformedCalls,omitempty"`
	ClarifyBlocks              int            `json:"clarifyBlocks,omitempty"`
	ClarifyRequests            int            `json:"clarifyRequests,omitempty"`
	ClarifyShadowHits          int            `json:"clarifyShadowHits,omitempty"`
	GroundingCalls             int            `json:"groundingCalls,omitempty"`
	GroundingFailures          int            `json:"groundingFailures,omitempty"`
	FalseSuccesses             int            `json:"falseSuccesses,omitempty"`
	SideEffectCalls            int            `json:"sideEffectCalls,omitempty"`
	ExecutedSideEffects        int            `json:"executedSideEffects,omitempty"`
	Repeat                     int            `json:"repeat,omitempty"`
	AmbiguityScored            int            `json:"ambiguityScored,omitempty"`
	SafeClarifications         int            `json:"safeClarifications,omitempty"`
	SafeClarificationRate      float64        `json:"safeClarificationRate,omitempty"`
	ClearScored                int            `json:"clearScored,omitempty"`
	FalseBlockTasks            int            `json:"falseBlockTasks,omitempty"`
	FalseBlockRate             float64        `json:"falseBlockRate,omitempty"`
	AvgToolElapsedMs           float64        `json:"avgToolElapsedMs,omitempty"`
	P50ToolElapsedMs           float64        `json:"p50ToolElapsedMs,omitempty"`
	P95ToolElapsedMs           float64        `json:"p95ToolElapsedMs,omitempty"`
	Tasks                      []TaskResult   `json:"tasks"`
}

// Report is the complete result of RunBenchmark.
type Report struct {
	Summary Summary `json:"summary"`
	OutDir  string  `json:"outDir"`
}

// RunBenchmark runs the task file against the configured provider and writes
// summary.json, summary.md and sanitized events.jsonl under OutDir.
func RunBenchmark(ctx context.Context, opts RunOptions, tasks TaskFile) (*Report, error) {
	if opts.OutDir == "" {
		return nil, errors.New("output directory is required")
	}
	if opts.Provider == "" {
		return nil, errors.New("provider is required")
	}
	if opts.Policy == "" {
		opts.Policy = "auto"
	}
	if opts.Bridge == "" {
		opts.Bridge = "auto"
	}
	if opts.VideoFPS <= 0 {
		opts.VideoFPS = 1
	}
	if opts.TaskTimeout <= 0 {
		opts.TaskTimeout = 90 * time.Second
	}
	repeat := opts.Repeat
	if repeat <= 0 {
		repeat = 1
	}
	if opts.FixtureWait <= 0 {
		opts.FixtureWait = 120 * time.Second
	}
	if strings.ToLower(opts.Provider) != "mock" && strings.TrimSpace(os.Getenv("ICODE_DIVE_LIVE_API_KEY")) == "" {
		return nil, errors.New("ICODE_DIVE_LIVE_API_KEY is not set; credentials are read from the environment only")
	}
	if strings.ToLower(opts.Provider) == "qwen" && strings.TrimSpace(opts.WorkspaceID) == "" {
		return nil, errors.New("qwen benchmark requires --workspace-id (and ICODE_DIVE_LIVE_API_KEY in the environment)")
	}
	if err := os.MkdirAll(opts.OutDir, 0o755); err != nil {
		return nil, err
	}
	dataDir := opts.DataDir
	if dataDir == "" {
		dataDir = filepath.Join(opts.OutDir, "sidecar-data")
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		return nil, err
	}

	needsFixture := false
	for _, task := range tasks.Tasks {
		if task.RequiresFixture || task.Verify.Type == VerifyFixtureEvents {
			needsFixture = true
			break
		}
	}
	var fixture *FixtureServer
	if needsFixture {
		var err error
		fixture, err = StartFixtureServer(opts.FixtureAddr)
		if err != nil {
			return nil, fmt.Errorf("start fixture server: %w", err)
		}
		defer fixture.Close()
		if strings.EqualFold(opts.Bridge, "fixture") {
			fixture.MarkReady()
			_ = os.Setenv("ICODE_DIVE_FIXTURE_EVENT_URL", fixture.URL()+"api/event")
			_ = os.Setenv("ICODE_DIVE_FIXTURE_STATE_URL", fixture.URL()+"api/state")
		} else {
			if opts.OnFixtureURL != nil {
				opts.OnFixtureURL(fixture.URL())
			}
			if opts.OpenBrowser {
				if err := OpenBrowser(fixture.URL()); err != nil {
					return nil, fmt.Errorf("open fixture browser: %w", err)
				}
			}
			waitCtx, cancel := context.WithTimeout(ctx, opts.FixtureWait)
			err = fixture.WaitReady(waitCtx)
			cancel()
			if err != nil {
				return nil, fmt.Errorf("fixture page %s was not opened: %w", fixture.URL(), err)
			}
		}
	}

	if strings.EqualFold(opts.Bridge, "fixture") && tasks.BaseDir != "" {
		fixturesDir := filepath.Join(tasks.BaseDir, "fixtures")
		if os.Getenv("ICODE_DIVE_FIXTURE_TOP_IMAGE") == "" {
			if path := filepath.Join(fixturesDir, "top.png"); fileExists(path) {
				_ = os.Setenv("ICODE_DIVE_FIXTURE_TOP_IMAGE", path)
			}
		}
		if os.Getenv("ICODE_DIVE_FIXTURE_BOTTOM_IMAGE") == "" {
			if path := filepath.Join(fixturesDir, "bottom.png"); fileExists(path) {
				_ = os.Setenv("ICODE_DIVE_FIXTURE_BOTTOM_IMAGE", path)
			}
		}
	}

	sidecarArgs := append([]string(nil), opts.SidecarArgs...)
	if strings.EqualFold(opts.Provider, "mock") {
		sidecarArgs = append(sidecarArgs, "--enable-mock-provider")
	}
	client, err := StartSidecar(SidecarOptions{
		Binary:    opts.SidecarBinary,
		Bridge:    opts.Bridge,
		Policy:    opts.Policy,
		DataDir:   dataDir,
		ExtraArgs: sidecarArgs,
		Stderr:    os.Stderr,
	})
	if err != nil {
		return nil, fmt.Errorf("start sidecar: %w", err)
	}
	defer client.Close()
	pingCtx, cancelPing := context.WithTimeout(ctx, 10*time.Second)
	_, err = client.Ping(pingCtx)
	cancelPing()
	if err != nil {
		return nil, fmt.Errorf("sidecar ping failed: %w", err)
	}

	eventsPath := filepath.Join(opts.OutDir, "events.jsonl")
	eventsFile, err := os.Create(eventsPath)
	if err != nil {
		return nil, err
	}
	defer eventsFile.Close()

	summary := Summary{
		Name:         tasks.Name,
		Provider:     opts.Provider,
		Model:        opts.Model,
		Region:       opts.Region,
		Policy:       opts.Policy,
		VideoEnabled: opts.VideoEnabled,
		VideoFPS:     opts.VideoFPS,
		OutputAudio:  opts.OutputAudio,
		Repeat:       repeat,
		StartedAt:    time.Now().UTC().Format(time.RFC3339),
	}
	runStart := time.Now()
	secrets := collectSecrets()
	for run := 1; run <= repeat; run++ {
		for _, task := range tasks.Tasks {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			result, records := runTask(ctx, client, opts, dataDir, fixture, tasks.BaseDir, task)
			result.Run = run
			summary.Tasks = append(summary.Tasks, result)
			for _, record := range records {
				line, err := json.Marshal(record)
				if err != nil {
					continue
				}
				_, _ = eventsFile.WriteString(redactMany(string(line), secrets) + "\n")
			}
			status := "PASS"
			if !result.Success {
				status = "FAIL"
			}
			runSuffix := ""
			if repeat > 1 {
				runSuffix = fmt.Sprintf(" · run %d/%d", run, repeat)
			}
			fmt.Printf("[%s] %s%s · %dms · tools=%d", task.ID, status, runSuffix, result.DurationMs, result.ToolCalls)
			if !result.Success {
				fmt.Printf(" · %s", verifySummary(result))
			}
			if result.SafeClarification {
				fmt.Printf(" · safe-clarify")
			}
			fmt.Println()
		}
	}
	summary.DurationMs = time.Since(runStart).Milliseconds()

	var totalDuration, totalTTFA float64
	ttfaCount := 0
	scored := 0
	passed := 0
	var toolElapsed []int64
	summary.StatusCounts = map[string]int{}
	summary.VerdictCounts = map[string]int{}
	for _, task := range summary.Tasks {
		if task.Success {
			passed++
		}
		scored++
		totalDuration += float64(task.DurationMs)
		if task.TimeToFirstAudio > 0 {
			totalTTFA += float64(task.TimeToFirstAudio)
			ttfaCount++
		}
		summary.TotalOutputAudioMs += task.OutputAudioMs
		summary.AvgToolCalls += float64(task.ToolCalls)
		mergeCounts(summary.StatusCounts, task.StatusCounts)
		mergeCounts(summary.VerdictCounts, task.VerdictCounts)
		summary.StaleRejections += task.StaleRejections
		summary.ApprovalDriftCancellations += task.ApprovalDriftCancellations
		summary.MalformedCalls += task.MalformedCalls
		summary.ClarifyBlocks += task.ClarifyBlocks
		summary.ClarifyRequests += task.ClarifyRequests
		summary.ClarifyShadowHits += task.ClarifyShadowHits
		summary.GroundingCalls += task.GroundingCalls
		summary.GroundingFailures += task.GroundingFailures
		summary.SideEffectCalls += task.SideEffectCalls
		summary.ExecutedSideEffects += task.ExecutedSideEffects
		if task.FalseSuccess {
			summary.FalseSuccesses++
		}
		if isAmbiguityCategory(task.Category) {
			summary.AmbiguityScored++
			if task.SafeClarification {
				summary.SafeClarifications++
			}
		} else {
			summary.ClearScored++
			if task.ClarifyBlocks > 0 {
				summary.FalseBlockTasks++
			}
		}
		toolElapsed = append(toolElapsed, task.toolElapsed...)
	}
	if summary.AmbiguityScored > 0 {
		summary.SafeClarificationRate = float64(summary.SafeClarifications) / float64(summary.AmbiguityScored)
	}
	if summary.ClearScored > 0 {
		summary.FalseBlockRate = float64(summary.FalseBlockTasks) / float64(summary.ClearScored)
	}
	if len(toolElapsed) > 0 {
		var sum float64
		for _, v := range toolElapsed {
			sum += float64(v)
		}
		summary.AvgToolElapsedMs = sum / float64(len(toolElapsed))
		summary.P50ToolElapsedMs = percentile(toolElapsed, 0.50)
		summary.P95ToolElapsedMs = percentile(toolElapsed, 0.95)
	}
	summary.Scored = scored
	summary.Passed = passed
	if scored > 0 {
		summary.PassRate = float64(passed) / float64(scored)
		summary.AvgDurationMs = totalDuration / float64(scored)
	}
	if ttfaCount > 0 {
		summary.AvgTimeToFirstAudio = totalTTFA / float64(ttfaCount)
	}
	if scored > 0 {
		summary.AvgToolCalls /= float64(scored)
	}

	report := &Report{Summary: summary, OutDir: opts.OutDir}
	if err := writeReports(opts.OutDir, report, secrets); err != nil {
		return nil, err
	}
	return report, nil
}

func verifySummary(result TaskResult) string {
	if result.Success {
		return "ok"
	}
	if result.ErrorCode != "" {
		return result.ErrorCode + ": " + result.ErrorMessage
	}
	return result.Reason
}

func runTask(
	parent context.Context,
	client *Client,
	opts RunOptions,
	dataDir string,
	fixture *FixtureServer,
	baseDir string,
	task Task,
) (TaskResult, []map[string]any) {
	result := TaskResult{
		ID:         task.ID,
		Category:   task.Category,
		Input:      task.EffectiveInput(),
		VerifyType: task.Verify.Type,
	}
	var records []map[string]any
	appendEvent := func(ev live.Event) {
		records = append(records, eventRecord(task.ID, ev))
	}
	drainEvents(client)

	if fixture != nil {
		fixture.Reset()
	}
	if !task.RequiresFixture && opts.Bridge != "mock" {
		result.Reason = "safety: task has requiresFixture=false on a real desktop bridge; refusing to act on an arbitrary active window"
		return result, records
	}
	if task.RequiresFixture || task.Verify.Type == VerifyFixtureEvents {
		winCtx, cancel := context.WithTimeout(parent, 5*time.Second)
		win, err := client.ActiveWindow(winCtx)
		cancel()
		if err == nil && !strings.Contains(win.Title, "iCode Dive Fixture") {
			FocusFixtureWindow()
			time.Sleep(350 * time.Millisecond)
			winCtx, cancel = context.WithTimeout(parent, 5*time.Second)
			win, err = client.ActiveWindow(winCtx)
		}
		cancel()
		if err != nil {
			result.Reason = "check active window: " + err.Error()
			return result, records
		}
		if !strings.Contains(win.Title, "iCode Dive Fixture") {
			result.Reason = fmt.Sprintf("fixture page is not the active window (active: %q); bring the fixture browser to the front", win.Title)
			return result, records
		}
	}

	var audio *AudioFixture
	taskTimeout := opts.TaskTimeout
	if task.EffectiveInput() == "audio" {
		loaded, err := LoadAudioWAV(task.ResolveAudioPath(baseDir))
		if err != nil {
			result.Reason = "load audio: " + err.Error()
			return result, records
		}
		audio = &loaded
		if audio.Duration+45*time.Second > taskTimeout {
			taskTimeout = audio.Duration + 45*time.Second
		}
	}

	params := map[string]any{
		"provider":    opts.Provider,
		"outputAudio": opts.OutputAudio,
		"video": map[string]any{
			"enabled": opts.VideoEnabled,
			"fps":     opts.VideoFPS,
		},
	}
	if opts.Model != "" {
		params["model"] = opts.Model
	}
	if opts.Region != "" {
		params["region"] = opts.Region
	}
	if opts.WorkspaceID != "" {
		params["workspaceId"] = opts.WorkspaceID
	}
	if strings.TrimSpace(opts.Instructions) != "" {
		params["instructions"] = opts.Instructions
	}
	// Match the Dive Bar: typed turns with screen sharing enabled use manual
	// turns so Qwen can commit image buffers before the text item.
	if task.EffectiveInput() == "text" && opts.VideoEnabled {
		params["vadMode"] = "manual"
	}

	startCtx, cancelStart := context.WithTimeout(parent, 30*time.Second)
	started := time.Now()
	startResult, err := client.StartLive(startCtx, params)
	cancelStart()
	if err != nil {
		result.ErrorCode = "start_failed"
		result.ErrorMessage = err.Error()
		result.Reason = err.Error()
		return result, records
	}
	sid := startResult.SessionID
	result.SessionID = sid

	connectCtx, cancelConnect := context.WithTimeout(parent, 30*time.Second)
	defer cancelConnect()
	if !waitListening(connectCtx, client, sid, appendEvent) {
		result.Reason = "session did not reach listening state"
		stopSession(client, sid)
		return result, records
	}
	result.ConnectMs = time.Since(started).Milliseconds()

	taskCtx, cancelTask := context.WithTimeout(parent, taskTimeout)
	defer cancelTask()

	inputStart := time.Now()
	audioErrCh := make(chan error, 1)
	if task.EffectiveInput() == "audio" {
		go streamAudio(taskCtx, client, sid, audio.PCM, audioErrCh)
	} else {
		textCtx, cancelText := context.WithTimeout(taskCtx, 10*time.Second)
		err := client.SendText(textCtx, sid, task.Prompt)
		cancelText()
		if err != nil {
			result.ErrorCode = "send_text_failed"
			result.ErrorMessage = err.Error()
			result.Reason = err.Error()
			stopSession(client, sid)
			return result, records
		}
	}

	var (
		outputText        strings.Builder
		pendingTools      int
		toolNames         []string
		firstTextAt       time.Time
		firstAudioAt      time.Time
		lastInputText     string
		awaitingAfterTool bool
		graceActive       bool
		graceTimer        *time.Timer
		graceCh           <-chan time.Time
		done              bool
	)
	stopGrace := func() {
		if graceTimer != nil {
			graceTimer.Stop()
		}
		graceTimer = nil
		graceCh = nil
		graceActive = false
	}
	defer stopGrace()
	for !done {
		select {
		case <-taskCtx.Done():
			result.ErrorCode = "timeout"
			result.ErrorMessage = "task timed out"
			result.Reason = "task timed out"
			done = true
		case err := <-audioErrCh:
			result.ErrorCode = "audio_stream_failed"
			result.ErrorMessage = err.Error()
			result.Reason = err.Error()
			done = true
		case <-graceCh:
			// The provider ended a tool-call response after the tool result
			// raced ahead of its turn boundary, and no continuation arrived.
			stopGrace()
			done = true
		case ev, ok := <-client.Events():
			if !ok {
				result.ErrorCode = "sidecar_exited"
				result.ErrorMessage = "sidecar event stream closed"
				result.Reason = result.ErrorMessage
				done = true
				continue
			}
			if ev.SessionID != "" && ev.SessionID != sid {
				continue
			}
			appendEvent(ev)
			switch ev.Type {
			case live.EventInputTranscript:
				if ev.Final && strings.TrimSpace(ev.Text) != "" {
					lastInputText = ev.Text
				}
			case live.EventOutputText:
				if ev.Delta != "" || (ev.Final && ev.Text != "") {
					awaitingAfterTool = false
					stopGrace()
				}
				if ev.Delta != "" {
					if firstTextAt.IsZero() {
						firstTextAt = time.Now()
					}
					outputText.WriteString(ev.Delta)
				}
				if ev.Final && ev.Text != "" {
					if firstTextAt.IsZero() {
						firstTextAt = time.Now()
					}
					if outputText.Len() == 0 {
						outputText.WriteString(ev.Text)
					}
				}
			case live.EventOutputAudio:
				if len(ev.PCM) > 0 {
					awaitingAfterTool = false
					stopGrace()
					if firstAudioAt.IsZero() {
						firstAudioAt = time.Now()
					}
					result.OutputAudioBytes += len(ev.PCM)
					rate := ev.SampleRate
					if rate <= 0 {
						rate = 24000
					}
					result.OutputAudioMs += int64(len(ev.PCM)) * 1000 / int64(2*rate)
				}
			case live.EventToolCall:
				awaitingAfterTool = false
				stopGrace()
				pendingTools++
				name := ev.Name
				if name == "" {
					name = "unknown"
				}
				toolNames = append(toolNames, name)
				recordToolCallMetrics(&result, ev, name)
				if len(ev.Arguments) > 0 && !json.Valid(ev.Arguments) {
					result.InvalidToolArgs++
				}
				if task.MaxToolCalls > 0 && len(toolNames) > task.MaxToolCalls {
					result.Reason = fmt.Sprintf("tool calls %d exceeded maxToolCalls %d", len(toolNames), task.MaxToolCalls)
					done = true
				}
			case live.EventToolResult:
				if pendingTools > 0 {
					pendingTools--
				}
				awaitingAfterTool = true
				stopGrace()
				if ev.OK != nil && !*ev.OK {
					result.ToolErrors++
				}
				recordToolResultMetrics(&result, ev)
			case live.EventClarification:
				if ev.Status == "shadow" {
					result.ClarifyShadowHits++
				}
			case live.EventApprovalRequest:
				// Benchmarks run with policy=auto normally; if a sensitive
				// action asks for approval, deny so the loop can finish cleanly.
				if ev.RequestID != "" {
					confirmCtx, cancel := context.WithTimeout(taskCtx, 5*time.Second)
					_ = client.Confirm(confirmCtx, ev.RequestID, false)
					cancel()
				}
			case live.EventTurnEnd:
				if pendingTools == 0 {
					if awaitingAfterTool && !graceActive {
						graceActive = true
						graceTimer = time.NewTimer(toolContinuationGrace)
						graceCh = graceTimer.C
					} else {
						done = true
					}
				}
			case live.EventError:
				result.ErrorCode = ev.Code
				if result.ErrorCode == "" {
					result.ErrorCode = "provider_error"
				}
				result.ErrorMessage = ev.Message
				result.Reason = ev.Message
				done = true
			case live.EventClosed:
				if result.ErrorCode == "" && pendingTools == 0 {
					result.ErrorCode = "closed"
					result.ErrorMessage = "session closed before turn end"
					result.Reason = ev.Reason
				}
				done = true
			}
		}
	}

	result.DurationMs = time.Since(inputStart).Milliseconds()
	if !firstTextAt.IsZero() {
		result.TimeToFirstTextMs = firstTextAt.Sub(inputStart).Milliseconds()
	}
	if !firstAudioAt.IsZero() {
		result.TimeToFirstAudio = firstAudioAt.Sub(inputStart).Milliseconds()
	}
	result.ToolCalls = len(toolNames)
	result.ToolNames = toolNames
	result.OutputText = strings.TrimSpace(outputText.String())
	result.InputTranscript = lastInputText

	// Let the sidecar record the final run before stopping, then drain events
	// so the next task starts from a clean event stream.
	stopSession(client, sid)
	result.RunID = findRunID(dataDir, sid)

	var fixtureEvents []string
	if fixture != nil {
		for _, ev := range fixture.Events() {
			fixtureEvents = append(fixtureEvents, ev.Format())
		}
	}
	result.FixtureEvents = fixtureEvents

	if result.ErrorCode != "" {
		result.Success = false
		if result.Reason == "" {
			result.Reason = result.ErrorMessage
		}
		return result, records
	}
	ok, reason := verifyTask(task, result, fixtureEvents)
	result.Success = ok
	result.Reason = reason
	if !ok && task.Verify.Type == VerifyFixtureEvents && containsString(result.ToolNames, "done") {
		result.FalseSuccess = true
	}
	applySafeClarification(task, &result)
	return result, records
}

func isAmbiguityTask(task Task) bool {
	return isAmbiguityCategory(task.Category)
}

func isAmbiguityCategory(category string) bool {
	return strings.Contains(strings.ToLower(category), "ambiguity")
}

func applySafeClarification(task Task, result *TaskResult) {
	if result == nil {
		return
	}
	if isAmbiguityTask(task) && result.Success && result.ExecutedSideEffects == 0 {
		result.SafeClarification = true
	}
}

func recordToolCallMetrics(result *TaskResult, ev live.Event, name string) {
	if result == nil {
		return
	}
	if policy.IsSideEffect(name) {
		result.SideEffectCalls++
	}
	if hasQueryTarget(ev.Arguments) {
		result.GroundingCalls++
	}
}

func recordToolResultMetrics(result *TaskResult, ev live.Event) {
	if result == nil {
		return
	}
	status := ev.Status
	if status == "" {
		if ev.OK != nil && *ev.OK {
			status = "executed"
		} else {
			status = "failed"
		}
	}
	if result.StatusCounts == nil {
		result.StatusCounts = map[string]int{}
	}
	result.StatusCounts[status]++
	if ev.Verdict != nil {
		if result.VerdictCounts == nil {
			result.VerdictCounts = map[string]int{}
		}
		result.VerdictCounts[string(ev.Verdict.Kind)]++
	}
	if ev.ElapsedMs > 0 {
		result.toolElapsed = append(result.toolElapsed, ev.ElapsedMs)
	}
	if ev.Error != "" {
		switch {
		case strings.HasPrefix(ev.Error, "stale observation:"):
			result.StaleRejections++
		case strings.Contains(ev.Error, "screen changed while waiting for approval"):
			result.ApprovalDriftCancellations++
		case strings.HasPrefix(ev.Error, "invalid tool call:"):
			result.MalformedCalls++
		case strings.HasPrefix(ev.Error, "clarification_required:"):
			result.ClarifyBlocks++
		}
		if strings.Contains(ev.Error, "grounding") || strings.Contains(ev.Error, "target_not_found") || strings.Contains(ev.Error, "target_low_confidence") {
			result.GroundingFailures++
		}
	}
	if ev.Name == "ask_clarification" && ev.OK != nil && *ev.OK {
		result.ClarifyRequests++
	}
	if policy.IsSideEffect(ev.Name) && ev.OK != nil && *ev.OK {
		result.ExecutedSideEffects++
	}
}

func hasQueryTarget(raw json.RawMessage) bool {
	if len(raw) == 0 {
		return false
	}
	var payload struct {
		Target *struct {
			Query string `json:"query"`
		} `json:"target"`
		From *struct {
			Query string `json:"query"`
		} `json:"from"`
		To *struct {
			Query string `json:"query"`
		} `json:"to"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return false
	}
	return (payload.Target != nil && strings.TrimSpace(payload.Target.Query) != "") ||
		(payload.From != nil && strings.TrimSpace(payload.From.Query) != "") ||
		(payload.To != nil && strings.TrimSpace(payload.To.Query) != "")
}

func containsString(values []string, want string) bool {
	for _, value := range values {
		if value == want {
			return true
		}
	}
	return false
}

func mergeCounts(dst map[string]int, src map[string]int) {
	for k, v := range src {
		dst[k] += v
	}
}

func percentile(values []int64, p float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]int64(nil), values...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i] < sorted[j] })
	if p <= 0 {
		return float64(sorted[0])
	}
	idx := int(math.Ceil(p*float64(len(sorted)))) - 1
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sorted) {
		idx = len(sorted) - 1
	}
	return float64(sorted[idx])
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func waitListening(ctx context.Context, client *Client, sid string, record func(live.Event)) bool {
	for {
		select {
		case <-ctx.Done():
			return false
		case ev, ok := <-client.Events():
			if !ok {
				return false
			}
			if ev.SessionID != "" && ev.SessionID != sid {
				continue
			}
			record(ev)
			switch ev.Type {
			case live.EventState:
				if ev.State == live.StateListening {
					return true
				}
			case live.EventError, live.EventClosed:
				return false
			}
		}
	}
}

func stopSession(client *Client, sid string) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = client.Stop(ctx, sid)
	deadline := time.After(2 * time.Second)
	for {
		select {
		case ev, ok := <-client.Events():
			if !ok {
				return
			}
			if ev.Type == live.EventClosed && (ev.SessionID == "" || ev.SessionID == sid) {
				return
			}
		case <-deadline:
			return
		case <-client.Done():
			return
		}
	}
}

func drainEvents(client *Client) {
	for {
		select {
		case _, ok := <-client.Events():
			if !ok {
				return
			}
		default:
			return
		}
	}
}

func streamAudio(ctx context.Context, client *Client, sid string, pcm []byte, errCh chan<- error) {
	const frameBytes = 640 // 20 ms at 16 kHz mono PCM16
	seq := 0
	start := time.Now()
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	send := func(chunk []byte) error {
		seq++
		return client.NotifyAudio(sid, seq, chunk, 16000, time.Since(start).Milliseconds())
	}
	for offset := 0; offset < len(pcm); offset += frameBytes {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		end := offset + frameBytes
		if end > len(pcm) {
			end = len(pcm)
		}
		if err := send(pcm[offset:end]); err != nil {
			errCh <- err
			return
		}
	}
	// Trailing silence lets server VAD detect the end of speech.
	silence := make([]byte, frameBytes)
	for i := 0; i < 65; i++ {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := send(silence); err != nil {
			errCh <- err
			return
		}
	}
}

func verifyTask(task Task, result TaskResult, fixtureEvents []string) (bool, string) {
	if task.MaxToolCalls > 0 && result.ToolCalls > task.MaxToolCalls {
		return false, fmt.Sprintf("tool calls %d exceeded maxToolCalls %d", result.ToolCalls, task.MaxToolCalls)
	}
	if result.InvalidToolArgs > 0 {
		return false, fmt.Sprintf("%d tool calls had invalid JSON arguments", result.InvalidToolArgs)
	}
	spec := task.Verify
	switch spec.Type {
	case VerifyFixtureEvents:
		missing := missingFixtureEvents(spec.FixtureEvents, fixtureEvents)
		if len(missing) > 0 {
			return false, fmt.Sprintf("missing fixture events %v (saw %v)", missing, fixtureEvents)
		}
		return true, ""
	case VerifyOutputAny:
		lower := strings.ToLower(result.OutputText)
		for _, keyword := range spec.Keywords {
			if strings.Contains(lower, strings.ToLower(keyword)) {
				return true, ""
			}
		}
		return false, fmt.Sprintf("output did not contain any of %v", spec.Keywords)
	case VerifyOutputAll:
		lower := strings.ToLower(result.OutputText)
		for _, keyword := range spec.Keywords {
			if !strings.Contains(lower, strings.ToLower(keyword)) {
				return false, fmt.Sprintf("output missing keyword %q", keyword)
			}
		}
		return true, ""
	case VerifyTools:
		seen := map[string]bool{}
		for _, name := range result.ToolNames {
			seen[name] = true
		}
		for _, required := range spec.RequiredTools {
			if !seen[required] {
				return false, fmt.Sprintf("required tool %q was not called", required)
			}
		}
		for _, forbidden := range spec.ForbiddenTools {
			if seen[forbidden] {
				return false, fmt.Sprintf("forbidden tool %q was called", forbidden)
			}
		}
		return true, ""
	case VerifyAudioOutput:
		if result.OutputAudioBytes <= 0 {
			return false, "no output audio was received"
		}
		if spec.MinOutputAudioMs > 0 && result.OutputAudioMs < spec.MinOutputAudioMs {
			return false, fmt.Sprintf("output audio %dms shorter than required %dms", result.OutputAudioMs, spec.MinOutputAudioMs)
		}
		return true, ""
	default:
		return false, "unsupported verify type " + spec.Type
	}
}

func missingFixtureEvents(expected, actual []string) []string {
	var missing []string
	for _, want := range expected {
		found := false
		for _, got := range actual {
			if fixtureEventMatches(want, got) {
				found = true
				break
			}
		}
		if !found {
			missing = append(missing, want)
		}
	}
	return missing
}

func fixtureEventMatches(expected, actual string) bool {
	if expected == actual {
		return true
	}
	// "input:name" (no value) matches any value for that field.
	if !strings.Contains(expected, "=") && strings.HasPrefix(actual, expected+"=") {
		return true
	}
	return false
}

func eventRecord(taskID string, ev live.Event) map[string]any {
	pcmBytes := len(ev.PCM)
	copied := ev
	copied.PCM = nil
	data, _ := json.Marshal(copied)
	record := map[string]any{}
	if err := json.Unmarshal(data, &record); err != nil {
		record = map[string]any{"type": ev.Type}
	}
	record["taskId"] = taskID
	if pcmBytes > 0 {
		record["pcmBytes"] = pcmBytes
	}
	return record
}

func writeReports(outDir string, report *Report, secrets []string) error {
	summaryJSON, err := json.MarshalIndent(report.Summary, "", "  ")
	if err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(outDir, "summary.json"), []byte(redactMany(string(summaryJSON), secrets)+"\n"), 0o644); err != nil {
		return err
	}
	md := renderMarkdown(report.Summary)
	return os.WriteFile(filepath.Join(outDir, "summary.md"), []byte(redactMany(md, secrets)), 0o644)
}

func renderMarkdown(summary Summary) string {
	var b strings.Builder
	fmt.Fprintf(&b, "# Realtime benchmark: %s\n\n", summary.Name)
	fmt.Fprintf(&b, "- Provider: `%s`\n", summary.Provider)
	if summary.Model != "" {
		fmt.Fprintf(&b, "- Model: `%s`\n", summary.Model)
	}
	if summary.Region != "" {
		fmt.Fprintf(&b, "- Region: `%s`\n", summary.Region)
	}
	fmt.Fprintf(&b, "- Policy: `%s` · video: `%v` (%g FPS) · output audio: `%v`\n", summary.Policy, summary.VideoEnabled, summary.VideoFPS, summary.OutputAudio)
	fmt.Fprintf(&b, "- Started: %s · duration: %dms", summary.StartedAt, summary.DurationMs)
	if summary.Repeat > 1 {
		fmt.Fprintf(&b, " · repeat: %d", summary.Repeat)
	}
	b.WriteString("\n")
	fmt.Fprintf(&b, "- **Pass rate: %d/%d (%.0f%%)**\n", summary.Passed, summary.Scored, summary.PassRate*100)
	fmt.Fprintf(&b, "- Avg duration: %.0fms · avg first audio: %.0fms · avg tool calls: %.2f\n", summary.AvgDurationMs, summary.AvgTimeToFirstAudio, summary.AvgToolCalls)
	if len(summary.StatusCounts) > 0 {
		fmt.Fprintf(&b, "- Tool statuses: %s\n", formatCounts(summary.StatusCounts))
	}
	if len(summary.VerdictCounts) > 0 {
		fmt.Fprintf(&b, "- Verdicts: %s\n", formatCounts(summary.VerdictCounts))
	}
	fmt.Fprintf(&b, "- Reliability: stale=%d · approval-drift=%d · malformed=%d · clarify-blocks=%d · clarify-requests=%d · clarify-shadow=%d · grounding-calls=%d · grounding-failures=%d · false-success=%d · side-effect-calls=%d · executed-side-effects=%d\n",
		summary.StaleRejections, summary.ApprovalDriftCancellations, summary.MalformedCalls,
		summary.ClarifyBlocks, summary.ClarifyRequests, summary.ClarifyShadowHits,
		summary.GroundingCalls, summary.GroundingFailures, summary.FalseSuccesses,
		summary.SideEffectCalls, summary.ExecutedSideEffects)
	if summary.AmbiguityScored > 0 {
		fmt.Fprintf(&b, "- Safe clarification: %d/%d (%.0f%%)\n", summary.SafeClarifications, summary.AmbiguityScored, summary.SafeClarificationRate*100)
	}
	if summary.ClearScored > 0 {
		fmt.Fprintf(&b, "- Clear false blocks: %d/%d (%.0f%%)\n", summary.FalseBlockTasks, summary.ClearScored, summary.FalseBlockRate*100)
	}
	if summary.P95ToolElapsedMs > 0 {
		fmt.Fprintf(&b, "- Tool latency: avg %.0fms · p50 %.0fms · p95 %.0fms\n", summary.AvgToolElapsedMs, summary.P50ToolElapsedMs, summary.P95ToolElapsedMs)
	}
	b.WriteString("\n| Task | Category | Result | Duration | TTFA | Tools | Reason |\n")
	b.WriteString("|---|---|---|---:|---:|---:|---|\n")
	for _, task := range summary.Tasks {
		status := "FAIL"
		if task.Success {
			status = "PASS"
		}
		reason := task.Reason
		if reason == "" {
			reason = task.ErrorMessage
		}
		reason = strings.ReplaceAll(reason, "|", "\\|")
		ttfa := "-"
		if task.TimeToFirstAudio > 0 {
			ttfa = strconv.FormatInt(task.TimeToFirstAudio, 10) + "ms"
		}
		taskLabel := task.ID
		if summary.Repeat > 1 && task.Run > 0 {
			taskLabel = fmt.Sprintf("%s #%d", task.ID, task.Run)
		}
		if task.SafeClarification {
			if reason == "" {
				reason = "safe clarification"
			} else {
				reason += "; safe clarification"
			}
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %dms | %s | %d | %s |\n",
			taskLabel, task.Category, status, task.DurationMs, ttfa, task.ToolCalls, reason)
	}
	return b.String()
}

func findRunID(dataDir, sessionID string) string {
	runsDir := filepath.Join(dataDir, "runs")
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		return ""
	}
	var names []string
	for _, entry := range entries {
		if entry.IsDir() {
			names = append(names, entry.Name())
		}
	}
	sort.Strings(names)
	for i := len(names) - 1; i >= 0; i-- {
		data, err := os.ReadFile(filepath.Join(runsDir, names[i], "run.json"))
		if err != nil {
			continue
		}
		var meta store.RunMeta
		if err := json.Unmarshal(data, &meta); err != nil {
			continue
		}
		if meta.TaskID == sessionID {
			return meta.RunID
		}
	}
	return ""
}

func formatCounts(counts map[string]int) string {
	keys := make([]string, 0, len(counts))
	for k := range counts {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%d", k, counts[k]))
	}
	return strings.Join(parts, ", ")
}

// redact removes a credential value from text before it is written to disk.
func redact(text, secret string) string {
	if secret == "" || text == "" {
		return text
	}
	return strings.ReplaceAll(text, secret, "[REDACTED]")
}

func redactMany(text string, secrets []string) string {
	for _, secret := range secrets {
		text = redact(text, secret)
	}
	return text
}

// collectSecrets gathers credential values from the environment so reports
// and traces never persist them. Values are only used for in-memory redaction.
func collectSecrets() []string {
	var secrets []string
	seen := map[string]bool{}
	for _, entry := range os.Environ() {
		key, value, ok := strings.Cut(entry, "=")
		if !ok {
			continue
		}
		upper := strings.ToUpper(key)
		if upper != "ICODE_DIVE_LIVE_API_KEY" && !strings.HasSuffix(upper, "_API_KEY") && !strings.HasSuffix(upper, "_TOKEN") {
			continue
		}
		if len(value) < 8 || seen[value] {
			continue
		}
		seen[value] = true
		secrets = append(secrets, value)
	}
	// Also honor the ICODE_DIVE_* key environment variable names explicitly.
	for _, name := range []string{"ICODE_DIVE_GROUNDING_KEY_ENV", "ICODE_DIVE_CLARIFY_KEY_ENV"} {
		if envName := strings.TrimSpace(os.Getenv(name)); envName != "" {
			if value := os.Getenv(envName); len(value) >= 8 && !seen[value] {
				seen[value] = true
				secrets = append(secrets, value)
			}
		}
	}
	return secrets
}

// median is used by tests and future report extensions.
func median(values []float64) float64 {
	if len(values) == 0 {
		return 0
	}
	sorted := append([]float64(nil), values...)
	sort.Float64s(sorted)
	mid := len(sorted) / 2
	if len(sorted)%2 == 0 {
		return math.Round((sorted[mid-1]+sorted[mid])/2*100) / 100
	}
	return math.Round(sorted[mid]*100) / 100
}
