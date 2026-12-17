package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

const (
	defaultLiveApprovalTimeout = 60 * time.Second
	toolQueueSize              = 64
	loopGuardNoChangeLimit     = 2
)

var screenDependentTools = map[string]bool{
	"observe":         true,
	"observe_region":  true,
	"wait_for_change": true,
	"mark":            true,
	"click":           true,
	"scroll":          true,
	"drag":            true,
}

// ToolBridge executes provider-neutral tool calls with the same policy,
// approval, observation and audit model as the text agent loop.
type ToolBridge struct {
	sessionID string
	deps      Dependencies
	adapter   Session
	state     *tools.RunState
	scheduler *FrameScheduler
	policy    *policy.Engine
	env       tools.ToolEnv
	emit      func(Event)
	journal   store.Journal

	approvalTimeout time.Duration
	queue           chan Event

	// Loop guard state is only accessed by the single run goroutine.
	lastActionSig  string
	noChangeStreak int
	lastNoChange   bool

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewToolBridge(
	ctx context.Context,
	sessionID string,
	deps Dependencies,
	adapter Session,
	state *tools.RunState,
	scheduler *FrameScheduler,
	env tools.ToolEnv,
	emit func(Event),
	journal store.Journal,
) *ToolBridge {
	if ctx == nil {
		ctx = context.Background()
	}
	runCtx, cancel := context.WithCancel(ctx)
	bridge := &ToolBridge{
		sessionID:       sessionID,
		deps:            deps.withDefaults(),
		adapter:         adapter,
		state:           state,
		scheduler:       scheduler,
		env:             env,
		emit:            emit,
		journal:         journal,
		approvalTimeout: defaultLiveApprovalTimeout,
		queue:           make(chan Event, toolQueueSize),
		ctx:             runCtx,
		cancel:          cancel,
	}
	if deps.Tools != nil {
		cfg := deps.PolicyConfig
		if cfg.Mode == "" {
			cfg.Mode = policy.ModeReview
		}
		bridge.policy = policy.New(cfg)
	}
	bridge.wg.Add(1)
	go bridge.run()
	return bridge
}

// Enqueue schedules one normalized tool_call event for serial execution.
func (b *ToolBridge) Enqueue(ev Event) error {
	if b == nil {
		return errors.New("live: tool bridge is not configured")
	}
	select {
	case <-b.ctx.Done():
		return b.ctx.Err()
	case b.queue <- ev:
		return nil
	default:
		return errors.New("live: tool queue is full")
	}
}

func (b *ToolBridge) Close() {
	if b == nil {
		return
	}
	b.cancel()
	b.wg.Wait()
}

func (b *ToolBridge) run() {
	defer b.wg.Done()
	for {
		select {
		case <-b.ctx.Done():
			return
		case ev := <-b.queue:
			b.handle(b.ctx, ev)
		}
	}
}

func (b *ToolBridge) handle(ctx context.Context, ev Event) {
	call := model.ToolCall{
		ID:    ev.CallID,
		Name:  ev.Name,
		Input: normalizeToolInput(ev.Arguments),
	}
	var result tools.ToolResult
	if reason := b.loopGuardReason(call); reason != "" {
		result = tools.ToolResult{OK: false, Error: reason}
	} else {
		result = b.runCall(ctx, call)
		if ctx.Err() != nil {
			return
		}
		b.recordActionResult(call, result)
	}
	if result.OK && b.scheduler != nil {
		sendFrame := result.Frame != nil || (b.policy != nil && policy.IsSideEffect(call.Name))
		if sendFrame {
			_, _ = b.scheduler.CaptureNow(ctx)
		}
	}
	ok := result.OK
	output := result.Text
	errText := result.Error
	resultEvent := Event{
		Type:   EventToolResult,
		CallID: call.ID,
		Name:   call.Name,
		OK:     &ok,
		Output: output,
		Error:  errText,
	}
	b.emitEvent(resultEvent)
	if b.journal != nil {
		_ = b.journal.Append(resultEvent)
	}
	if b.adapter != nil {
		if err := b.adapter.SendToolResult(ctx, ToolResult{
			CallID: call.ID,
			Name:   call.Name,
			OK:     ok,
			Output: output,
			Error:  errText,
		}); err != nil && ctx.Err() == nil {
			b.emitEvent(Event{
				Type:      EventError,
				Code:      ErrorTool,
				Message:   "send tool result: " + err.Error(),
				Retryable: true,
			})
		}
	}
}

func (b *ToolBridge) runCall(ctx context.Context, call model.ToolCall) tools.ToolResult {
	if b.deps.Tools == nil {
		return tools.ToolResult{OK: false, Error: "tools are not configured"}
	}
	if b.scheduler != nil && !b.scheduler.ScreenSharingEnabled() && screenDependentTools[call.Name] {
		return tools.ToolResult{
			OK:    false,
			Error: `screen sharing is disabled; enable "Let the model see my screen" in Settings → Model before using ` + call.Name,
		}
	}
	tool, ok := b.deps.Tools.Get(call.Name)
	if !ok {
		return tools.ToolResult{OK: false, Error: fmt.Sprintf("unknown tool %q", call.Name)}
	}
	decision := policy.Decision{Kind: policy.Allow}
	if b.policy != nil {
		decision = b.policy.Evaluate(policy.Request{
			TaskID:     b.sessionID,
			ToolName:   call.Name,
			Input:      call.Input,
			Idempotent: tool.Idempotent(),
		})
		switch decision.Kind {
		case policy.Deny:
			reason := decision.Reason
			if reason == "" {
				reason = "action denied"
			}
			return tools.ToolResult{OK: false, Error: "policy denied: " + reason}
		case policy.RequireApproval:
			allowed, denyReason, err := b.awaitApproval(ctx, call, call.Input, decision.Reason)
			if err != nil {
				return tools.ToolResult{OK: false, Error: "approval error: " + err.Error()}
			}
			if !allowed {
				reason := denyReason
				if reason == "" {
					reason = "user denied the action"
				}
				return tools.ToolResult{OK: false, Error: "approval denied: " + reason}
			}
		}
	}
	if err := b.ensureObservation(ctx); err != nil && decision.SideEffect {
		return tools.ToolResult{OK: false, Error: "observe active window: " + err.Error()}
	}
	if decision.SideEffect && b.policy != nil {
		if err := b.policy.WaitForSlot(ctx); err != nil {
			return tools.ToolResult{OK: false, Error: "policy wait error: " + err.Error()}
		}
	}
	result := tool.Execute(ctx, call, b.env)
	if decision.SideEffect && b.policy != nil {
		b.policy.RecordAction()
	}
	return result
}

func (b *ToolBridge) awaitApproval(ctx context.Context, call model.ToolCall, input json.RawMessage, reason string) (bool, string, error) {
	if b.deps.Approver == nil {
		return false, "approval required but no approval handler is configured", nil
	}
	pending, err := b.deps.Approver.Prepare(approval.Request{
		TaskID:     b.sessionID,
		ToolCallID: call.ID,
		ToolName:   call.Name,
		Input:      append(json.RawMessage(nil), input...),
		Reason:     reason,
	})
	if err != nil {
		return false, "", fmt.Errorf("prepare approval: %w", err)
	}
	if pending == nil {
		return false, "", errors.New("approval broker returned no pending request")
	}
	cancelPending := func() {
		if pending.Cancel != nil {
			pending.Cancel()
		}
	}
	approvalEvent := Event{
		Type:      EventApprovalRequest,
		RequestID: pending.RequestID,
		CallID:    call.ID,
		Name:      call.Name,
		Input:     append(json.RawMessage(nil), input...),
		Reason:    reason,
	}
	b.emitEvent(approvalEvent)
	if b.journal != nil {
		_ = b.journal.Append(approvalEvent)
	}
	waitCtx, cancel := context.WithTimeout(ctx, b.approvalTimeout)
	defer cancel()
	decision, err := pending.Wait(waitCtx)
	if err != nil {
		cancelPending()
		if errors.Is(err, context.DeadlineExceeded) {
			return false, "approval timed out", nil
		}
		return false, "", err
	}
	if !decision.Allowed {
		return false, decision.Reason, nil
	}
	return true, "", nil
}

func (b *ToolBridge) ensureObservation(ctx context.Context) error {
	if b.deps.Bridge == nil {
		return errors.New("desktop bridge is not configured")
	}
	if b.state == nil {
		return errors.New("run state is not configured")
	}
	capture, err := b.deps.Bridge.Capture(ctx, desktop.CaptureRequest{})
	if err != nil {
		return err
	}
	if capture.Image == nil {
		return errors.New("capture returned no image")
	}
	window := capture.Window
	bounds := capture.Image.Bounds()
	frame := desktop.Frame{
		WindowID: window.ID,
		MimeType: "image/jpeg",
		Width:    bounds.Dx(),
		Height:   bounds.Dy(),
	}
	thumbnail := desktop.ThumbnailFromImage(capture.Image)
	b.state.RecordObservation(&window, &frame, &thumbnail, nil)
	return nil
}

func (b *ToolBridge) loopGuardReason(call model.ToolCall) string {
	if !policy.IsSideEffect(call.Name) {
		return ""
	}
	if !b.lastNoChange || b.noChangeStreak < loopGuardNoChangeLimit {
		return ""
	}
	if actionSignature(call) != b.lastActionSig {
		return ""
	}
	return fmt.Sprintf(
		"loop guard: repeated %s with identical input produced no visible change %d times; observe the screen and choose a different target",
		call.Name,
		b.noChangeStreak,
	)
}

func (b *ToolBridge) recordActionResult(call model.ToolCall, result tools.ToolResult) {
	changed := result.OK && result.Changed != nil && *result.Changed
	if !policy.IsSideEffect(call.Name) {
		if changed {
			b.lastActionSig = ""
			b.noChangeStreak = 0
			b.lastNoChange = false
		}
		return
	}
	signature := actionSignature(call)
	noChange := result.OK && result.Changed != nil && !*result.Changed
	switch {
	case noChange && b.lastNoChange && signature == b.lastActionSig:
		b.noChangeStreak++
	case noChange:
		b.noChangeStreak = 1
	default:
		b.noChangeStreak = 0
	}
	b.lastActionSig = signature
	b.lastNoChange = noChange
}

func actionSignature(call model.ToolCall) string {
	raw := strings.TrimSpace(string(call.Input))
	if raw == "" || raw == "null" {
		return call.Name
	}
	var decoded any
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		return call.Name + ":" + raw
	}
	canonical, err := json.Marshal(decoded)
	if err != nil {
		return call.Name + ":" + raw
	}
	return call.Name + ":" + string(canonical)
}

func (b *ToolBridge) emitEvent(ev Event) {
	if b.emit != nil {
		b.emit(ev)
	}
}

func normalizeToolInput(raw json.RawMessage) json.RawMessage {
	trimmed := json.RawMessage(string(raw))
	for len(trimmed) > 0 && (trimmed[0] == ' ' || trimmed[0] == '\n' || trimmed[0] == '\t' || trimmed[0] == '\r') {
		trimmed = trimmed[1:]
	}
	if len(trimmed) == 0 {
		return json.RawMessage(`{}`)
	}
	if json.Valid(trimmed) {
		return trimmed
	}
	quoted, _ := json.Marshal(string(raw))
	return json.RawMessage(quoted)
}
