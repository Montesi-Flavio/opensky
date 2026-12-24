package live

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/execution"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

const (
	defaultLiveApprovalTimeout = execution.DefaultApprovalTimeout
	toolQueueSize              = 64
)

// ToolResultSink receives tool results for a session loop. Realtime passes its
// provider session; a turn-based agent loop can collect the result and continue
// its planner loop without implementing a realtime Session.
type ToolResultSink interface {
	SendToolResult(ctx context.Context, result ToolResult) error
}

type queuedToolCall struct {
	event      Event
	scene      *desktop.ObservationSnapshot
	elements   []desktop.Element // the table the model had: ids change with each one
	generation uint64
	queuedAt   time.Time
}

// ToolBridge is the realtime session adapter around the shared execution core.
// It owns the queue, interruption/generation fencing, context budget and
// provider result forwarding; validation, policy, approvals, execution,
// verification and loop guards live in internal/execution.
type ToolBridge struct {
	sessionID     string
	deps          Dependencies
	resultSink    ToolResultSink
	state         *tools.RunState
	scheduler     *FrameScheduler
	env           tools.ToolEnv
	emit          func(Event)
	journal       store.Journal
	contextBudget *ContextBudget
	exec          *execution.Executor

	approvalTimeout time.Duration
	queue           chan queuedToolCall
	generation      atomic.Uint64

	callIDsMu sync.Mutex
	callIDs   map[string]bool

	activeMu     sync.Mutex
	activeCallID string
	activeCancel context.CancelFunc

	ctx    context.Context
	cancel context.CancelFunc
	wg     sync.WaitGroup
}

func NewToolBridge(
	ctx context.Context,
	sessionID string,
	deps Dependencies,
	resultSink ToolResultSink,
	state *tools.RunState,
	scheduler *FrameScheduler,
	env tools.ToolEnv,
	emit func(Event),
	journal store.Journal,
) *ToolBridge {
	if ctx == nil {
		ctx = context.Background()
	}
	deps = deps.withDefaults()
	runCtx, cancel := context.WithCancel(ctx)
	bridge := &ToolBridge{
		sessionID:       sessionID,
		deps:            deps,
		resultSink:      resultSink,
		state:           state,
		scheduler:       scheduler,
		env:             env,
		emit:            emit,
		journal:         journal,
		approvalTimeout: defaultLiveApprovalTimeout,
		queue:           make(chan queuedToolCall, toolQueueSize),
		callIDs:         make(map[string]bool),
		ctx:             runCtx,
		cancel:          cancel,
	}
	bridge.generation.Store(1)
	execDeps := execution.Dependencies{
		Bridge:          deps.Bridge,
		Tools:           deps.Tools,
		Approver:        deps.Approver,
		Grants:          deps.Grants,
		PolicyConfig:    deps.PolicyConfig,
		SettleDelay:     deps.SettleDelay,
		SettleMax:       deps.SettleMax,
		Verifier:        deps.Verifier,
		Grounder:        deps.Grounder,
		ClarifyMode:     deps.ClarifyMode,
		ClarifyAnalyzer: deps.ClarifyAnalyzer,
		DisableStale:    deps.DisableStale,
		DisableVerifier: deps.DisableVerifier,
		DisableFencing:  deps.DisableFencing,
	}
	opts := execution.Options{
		ApprovalTimeout: defaultLiveApprovalTimeout,
		ScreenSharingEnabled: func() bool {
			return scheduler == nil || scheduler.ScreenSharingEnabled()
		},
		RefreshObservation: func(ctx context.Context) {
			if scheduler != nil {
				_, _ = scheduler.CaptureNow(ctx)
			}
		},
	}
	bridge.exec = execution.NewExecutor(sessionID, execDeps, state, env, bridge.emitEvent, opts)
	bridge.wg.Add(1)
	go bridge.run()
	return bridge
}

// Enqueue schedules one normalized tool_call event for serial execution. The
// scene snapshot is captured at enqueue time so a delayed queue item cannot
// silently retarget a newer screen state.
func (b *ToolBridge) Enqueue(ev Event) error {
	if b == nil {
		return errors.New("live: tool bridge is not configured")
	}
	if strings.TrimSpace(ev.CallID) == "" {
		return errors.New("live: tool call id is required")
	}
	if err := b.reserveCallID(ev.CallID); err != nil {
		return err
	}
	item := queuedToolCall{
		event:      ev,
		scene:      b.sceneSnapshot(),
		elements:   b.exec.SentElements(),
		generation: b.generation.Load(),
		queuedAt:   time.Now(),
	}
	select {
	case <-b.ctx.Done():
		b.releaseCallID(ev.CallID)
		return b.ctx.Err()
	case b.queue <- item:
		return nil
	default:
		b.releaseCallID(ev.CallID)
		return errors.New("live: tool queue is full")
	}
}

// EnqueueBatch validates every call in a batch before queueing any of them.
// If one call is malformed, duplicate or invalid, the whole batch is rejected.
func (b *ToolBridge) EnqueueBatch(events []Event) error {
	if b == nil {
		return errors.New("live: tool bridge is not configured")
	}
	if len(events) == 0 {
		return nil
	}
	seen := make(map[string]bool, len(events))
	for _, ev := range events {
		if strings.TrimSpace(ev.CallID) == "" {
			return errors.New("live: tool call id is required")
		}
		if seen[ev.CallID] {
			return fmt.Errorf("live: duplicate tool call id %q in batch", ev.CallID)
		}
		seen[ev.CallID] = true
		call := model.ToolCall{ID: ev.CallID, Name: ev.Name, Input: execution.NormalizeToolInput(ev.Arguments)}
		if err := b.validateCall(call); err != nil {
			return fmt.Errorf("live: invalid tool batch: %w", err)
		}
	}
	// Check all ids against pending calls and reserve them atomically.
	b.callIDsMu.Lock()
	for id := range seen {
		if b.callIDs[id] {
			b.callIDsMu.Unlock()
			return fmt.Errorf("live: duplicate tool call id %q", id)
		}
	}
	for id := range seen {
		b.callIDs[id] = true
	}
	b.callIDsMu.Unlock()
	scene, elements := b.sceneSnapshot(), b.exec.SentElements()
	generation := b.generation.Load()
	queuedAt := time.Now()
	queued := 0
	for _, ev := range events {
		item := queuedToolCall{event: ev, scene: scene, elements: elements, generation: generation, queuedAt: queuedAt}
		select {
		case <-b.ctx.Done():
			for _, e := range events[queued:] {
				b.releaseCallID(e.CallID)
			}
			return b.ctx.Err()
		case b.queue <- item:
			queued++
		default:
			for _, e := range events[queued:] {
				b.releaseCallID(e.CallID)
			}
			return errors.New("live: tool queue is full")
		}
	}
	return nil
}

func (b *ToolBridge) sceneSnapshot() *desktop.ObservationSnapshot {
	if b == nil || b.state == nil {
		return nil
	}
	return b.state.LastSent()
}

// RecordTranscriptDelta accumulates partial user transcript text so a tool
// call that arrives before the provider's final transcript can still be gated.
func (b *ToolBridge) RecordTranscriptDelta(delta string) {
	if b == nil {
		return
	}
	b.exec.RecordTranscriptDelta(delta)
}

// SetContextBudget attaches the session's proactive context budget tracker.
func (b *ToolBridge) SetContextBudget(budget *ContextBudget) {
	if b != nil {
		b.contextBudget = budget
	}
}

// RecordUserText appends a final user transcript for clarification context.
func (b *ToolBridge) RecordUserText(text string) {
	if b == nil {
		return
	}
	b.exec.RecordUserText(text)
}

// RecordAssistantText appends a final assistant reply for clarification context.
func (b *ToolBridge) RecordAssistantText(text string) {
	if b == nil {
		return
	}
	b.exec.RecordAssistantText(text)
}

// LastUserText returns the latest finalized user utterance, falling back to an
// in-flight transcript when a tool call arrives before its final transcript.
func (b *ToolBridge) LastUserText() string {
	if b == nil {
		return ""
	}
	return b.exec.LastUserText()
}

func (b *ToolBridge) reserveCallID(id string) error {
	b.callIDsMu.Lock()
	defer b.callIDsMu.Unlock()
	if b.callIDs[id] {
		return fmt.Errorf("duplicate tool call id %q", id)
	}
	b.callIDs[id] = true
	return nil
}

func (b *ToolBridge) releaseCallID(id string) {
	b.callIDsMu.Lock()
	delete(b.callIDs, id)
	b.callIDsMu.Unlock()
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
		case item := <-b.queue:
			b.handle(b.ctx, item)
		}
	}
}

func (b *ToolBridge) handle(ctx context.Context, item queuedToolCall) {
	ev := item.event
	call := model.ToolCall{
		ID:    ev.CallID,
		Name:  ev.Name,
		Input: execution.NormalizeToolInput(ev.Arguments),
	}
	defer b.releaseCallID(call.ID)

	callCtx, cancelCall := context.WithCancel(ctx)
	b.setActiveCall(call.ID, cancelCall)
	defer func() {
		b.clearActiveCall(call.ID)
		cancelCall()
	}()

	b.exec.SetApprovalTimeout(b.approvalTimeout)
	fence := func() bool { return item.generation == b.generation.Load() }
	result := b.exec.Execute(callCtx, execution.Request{
		Call:     call,
		Scene:    item.scene,
		Elements: item.elements,
		SentAt:   item.queuedAt,
		Fence:    fence,
	})
	if result.OK && b.scheduler != nil {
		sendFrame := result.Frame != nil || policy.IsSideEffect(call.Name)
		if sendFrame {
			_, _ = b.scheduler.CaptureNow(callCtx)
		}
	}
	b.publishToolResult(ctxWithResult(ctx, callCtx), call, result)
}

func ctxWithResult(parent, callCtx context.Context) context.Context {
	if callCtx != nil && callCtx.Err() == nil {
		return parent
	}
	return context.Background()
}

func (b *ToolBridge) validateCall(call model.ToolCall) error {
	if b.deps.Tools == nil {
		return errors.New("tools are not configured")
	}
	return b.deps.Tools.ValidateCallWithOptions(call, b.env.DefinitionOptions)
}

func (b *ToolBridge) publishToolResult(sendCtx context.Context, call model.ToolCall, result tools.ToolResult) {
	if result.Status == "" {
		if result.OK {
			result.Status = tools.StatusExecuted
		} else {
			result.Status = tools.StatusFailed
		}
	}
	if result.ObservationID == "" && result.Frame != nil {
		result.ObservationID = result.Frame.ID
	}
	b.exec.NoteSent(result)
	if b.contextBudget != nil && b.contextBudget.Soft() && len(result.Elements) > 12 {
		result.Elements = result.Elements[:12]
	}
	resultJSON := execution.EncodeToolResultJSON(result)
	if b.contextBudget != nil {
		b.contextBudget.AddText(resultJSON)
	}
	ok := result.OK
	resultEvent := execution.ToolResultEvent(call, result)
	b.emitEvent(resultEvent)
	if b.journal != nil {
		_ = b.journal.Append(resultEvent)
	}
	// Terminal tools end the live task; do not ask the provider to continue.
	// When the context budget is exhausted we also skip the in-session
	// continuation and let the manager hand off to a fresh provider session.
	if b.resultSink != nil && !result.Terminal && (b.contextBudget == nil || !b.contextBudget.Hard()) {
		if sendCtx == nil {
			sendCtx = context.Background()
		}
		if err := b.resultSink.SendToolResult(sendCtx, ToolResult{
			CallID:        call.ID,
			Name:          call.Name,
			OK:            ok,
			Output:        result.Text,
			ResultJSON:    resultJSON,
			Error:         result.Error,
			Status:        result.Status,
			ObservationID: result.ObservationID,
			Verdict:       result.Verdict,
			Target:        result.Target,
			Question:      result.Question,
			Options:       result.Options,
			Changed:       result.Changed,
			ChangeRatio:   result.ChangeRatio,
			ElapsedMs:     result.ElapsedMs,
		}); err != nil && sendCtx.Err() == nil {
			b.emitEvent(Event{
				Type:      EventError,
				Code:      ErrorTool,
				Message:   "send tool result: " + err.Error(),
				Retryable: true,
			})
		}
	}
}

func (b *ToolBridge) setActiveCall(id string, cancel context.CancelFunc) {
	b.activeMu.Lock()
	b.activeCallID = id
	b.activeCancel = cancel
	b.activeMu.Unlock()
}

func (b *ToolBridge) clearActiveCall(id string) {
	b.activeMu.Lock()
	if b.activeCallID == id {
		b.activeCallID = ""
		b.activeCancel = nil
	}
	b.activeMu.Unlock()
}

func (b *ToolBridge) cancelActive() {
	b.activeMu.Lock()
	cancel := b.activeCancel
	b.activeMu.Unlock()
	if cancel != nil {
		cancel()
	}
}

// CancelPending invalidates all queued and in-flight calls for this bridge.
func (b *ToolBridge) CancelPending(reason string) {
	if b == nil {
		return
	}
	b.generation.Add(1)
	b.cancelActive()
	var drained []queuedToolCall
	for {
		select {
		case item := <-b.queue:
			drained = append(drained, item)
		default:
			goto done
		}
	}
done:
	if len(drained) > 0 {
		go b.publishCancelled(drained, reason)
	}
}

// CancelCalls invalidates only the specified tool call ids while preserving
// unrelated queued calls.
func (b *ToolBridge) CancelCalls(reason string, ids []string) {
	if b == nil || len(ids) == 0 {
		return
	}
	wanted := make(map[string]bool, len(ids))
	for _, id := range ids {
		if id != "" {
			wanted[id] = true
		}
	}
	b.activeMu.Lock()
	activeID := b.activeCallID
	cancel := b.activeCancel
	b.activeMu.Unlock()
	if wanted[activeID] && cancel != nil {
		cancel()
	}
	var cancelled, kept []queuedToolCall
	for {
		select {
		case item := <-b.queue:
			if wanted[item.event.CallID] {
				cancelled = append(cancelled, item)
			} else {
				kept = append(kept, item)
			}
		default:
			goto drained
		}
	}
drained:
	for _, item := range kept {
		select {
		case b.queue <- item:
		default:
			cancelled = append(cancelled, item)
		}
	}
	if len(cancelled) > 0 {
		go b.publishCancelled(cancelled, reason)
	}
}

func (b *ToolBridge) publishCancelled(items []queuedToolCall, reason string) {
	for _, item := range items {
		call := model.ToolCall{
			ID:    item.event.CallID,
			Name:  item.event.Name,
			Input: execution.NormalizeToolInput(item.event.Arguments),
		}
		b.releaseCallID(call.ID)
		result := execution.CancelledResult(reason)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		b.publishToolResult(ctx, call, result)
		cancel()
	}
}

func (b *ToolBridge) emitEvent(ev Event) {
	if (ev.Type == EventApprovalRequest || ev.Type == EventApprovalResolved) && b.journal != nil {
		_ = b.journal.Append(ev)
	}
	if b.emit != nil {
		b.emit(ev)
	}
}

func encodeToolResultJSON(result tools.ToolResult) string {
	return execution.EncodeToolResultJSON(result)
}

func normalizeToolInput(raw json.RawMessage) json.RawMessage {
	return execution.NormalizeToolInput(raw)
}

func sceneFresh(before, current desktop.ObservationSnapshot) bool {
	return execution.SceneFresh(before, current)
}

func actionHadNoVisibleChange(result tools.ToolResult) bool {
	return execution.ActionHadNoVisibleChange(result)
}
