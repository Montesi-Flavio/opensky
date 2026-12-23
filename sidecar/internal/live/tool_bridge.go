package live

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/approval"
	"github.com/icodehq/icode-dive/sidecar/internal/clarification"
	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

const (
	defaultLiveApprovalTimeout = 60 * time.Second
	toolQueueSize              = 64
	loopGuardNoChangeLimit     = 2
	loopGuardHistoryLimit      = 8
	sceneDriftThreshold        = 0.01
	malformedCallLimit         = 3
)

var screenDependentTools = map[string]bool{
	"observe":         true,
	"observe_region":  true,
	"wait_for_change": true,
	"mark":            true,
	"click":           true,
	"scroll":          true,
	"drag":            true,
	"draw":            true,
	"focus_window":    true,
	"act":             true,
}

// windowlessTools bring a window to the front, so they do not need one there
// already: the user may ask for an app from the bare desktop.
var windowlessTools = map[string]bool{"open_app": true, "open_url": true, "focus_window": true}

type queuedToolCall struct {
	event      Event
	scene      *desktop.ObservationSnapshot
	elements   []desktop.Element // the table the model had: ids change with each one
	generation uint64
	queuedAt   time.Time
}

// ToolBridge executes provider-neutral tool calls with the same policy,
// approval, observation, verification and audit model as the agent loop.
type ToolBridge struct {
	sessionID     string
	deps          Dependencies
	adapter       Session
	state         *tools.RunState
	scheduler     *FrameScheduler
	policy        *policy.Engine
	verifier      verify.Verifier
	env           tools.ToolEnv
	emit          func(Event)
	journal       store.Journal
	contextBudget *ContextBudget

	approvalTimeout time.Duration
	queue           chan queuedToolCall
	generation      atomic.Uint64

	disableStale    bool
	disableVerifier bool
	disableFencing  bool
	clarifyMode     clarification.Mode
	clarifyAnalyzer clarification.Analyzer

	callIDsMu sync.Mutex
	callIDs   map[string]bool

	activeMu     sync.Mutex
	activeCallID string
	activeCancel context.CancelFunc

	turnMu                sync.Mutex
	recentTurns           []clarification.Turn
	pendingUserText       string
	clarifyBlocks         int
	failedActions         failedActions
	lastAction            lastAction
	clarificationPrompted bool

	// Loop guard/malformed state is only accessed by the single run goroutine.
	// userTurns is atomic because user transcripts arrive on the session reader.
	loopTurn       uint64
	noChangeBySig  map[string]int
	noChangeOrder  []string
	malformedCalls int
	userTurns      atomic.Uint64

	sentElementsMu sync.Mutex
	sentElements   []desktop.Element // the last table given to the model

	// For the call that is running; only the tool worker uses them.
	seenElements  []desktop.Element // the table its element ids refer to
	sceneElements []desktop.Element // the table of the screen it must still find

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
	deps = deps.withDefaults()
	runCtx, cancel := context.WithCancel(ctx)
	bridge := &ToolBridge{
		sessionID:       sessionID,
		deps:            deps,
		adapter:         adapter,
		state:           state,
		scheduler:       scheduler,
		verifier:        deps.Verifier,
		env:             env,
		emit:            emit,
		journal:         journal,
		approvalTimeout: defaultLiveApprovalTimeout,
		queue:           make(chan queuedToolCall, toolQueueSize),
		callIDs:         make(map[string]bool),
		disableStale:    deps.DisableStale,
		disableVerifier: deps.DisableVerifier,
		disableFencing:  deps.DisableFencing,
		clarifyMode:     deps.ClarifyMode,
		clarifyAnalyzer: deps.ClarifyAnalyzer,
		ctx:             runCtx,
		cancel:          cancel,
	}
	if bridge.clarifyMode == "" {
		bridge.clarifyMode = clarification.ModeOff
	}
	bridge.generation.Store(1)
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
		elements:   b.lastSentElements(),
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
		call := model.ToolCall{ID: ev.CallID, Name: ev.Name, Input: normalizeToolInput(ev.Arguments)}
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
	scene, elements := b.sceneSnapshot(), b.lastSentElements()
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

func (b *ToolBridge) lastSentElements() []desktop.Element {
	b.sentElementsMu.Lock()
	defer b.sentElementsMu.Unlock()
	return b.sentElements
}

// RecordTranscriptDelta accumulates partial user transcript text so a tool
// call that arrives before the provider's final transcript can still be gated.
func (b *ToolBridge) RecordTranscriptDelta(delta string) {
	if b == nil || strings.TrimSpace(delta) == "" {
		return
	}
	b.turnMu.Lock()
	b.pendingUserText += delta
	if len(b.pendingUserText) > 2000 {
		b.pendingUserText = b.pendingUserText[len(b.pendingUserText)-2000:]
	}
	b.turnMu.Unlock()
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
	b.turnMu.Lock()
	if strings.TrimSpace(text) == "" {
		text = b.pendingUserText
	}
	b.pendingUserText = ""
	b.turnMu.Unlock()
	if strings.TrimSpace(text) != "" {
		b.userTurns.Add(1)
	}
	b.recordTurn("user", text, true)
}

// RecordAssistantText appends a final assistant reply for clarification context.
func (b *ToolBridge) RecordAssistantText(text string) {
	b.recordTurn("assistant", text, false)
}

// LastUserText returns the latest finalized user utterance, falling back to an
// in-flight transcript when a tool call arrives before its final transcript.
func (b *ToolBridge) LastUserText() string {
	if b == nil {
		return ""
	}
	b.turnMu.Lock()
	defer b.turnMu.Unlock()
	for i := len(b.recentTurns) - 1; i >= 0; i-- {
		if b.recentTurns[i].Role != "user" {
			continue
		}
		if text := strings.TrimSpace(b.recentTurns[i].Text); text != "" {
			return text
		}
	}
	return strings.TrimSpace(b.pendingUserText)
}

func (b *ToolBridge) recordTurn(role, text string, resetBlocks bool) {
	if b == nil {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	b.turnMu.Lock()
	defer b.turnMu.Unlock()
	b.recentTurns = append(b.recentTurns, clarification.Turn{Role: role, Text: text})
	if len(b.recentTurns) > 8 {
		b.recentTurns = append([]clarification.Turn(nil), b.recentTurns[len(b.recentTurns)-8:]...)
	}
	if resetBlocks {
		b.clarifyBlocks = 0
		b.clarificationPrompted = false
	}
}

func (b *ToolBridge) assessClarification(ctx context.Context, call model.ToolCall) (clarification.Decision, bool) {
	if b == nil || b.clarifyAnalyzer == nil {
		return clarification.Decision{}, false
	}
	b.turnMu.Lock()
	turns := append([]clarification.Turn(nil), b.recentTurns...)
	pending := strings.TrimSpace(b.pendingUserText)
	b.turnMu.Unlock()
	userText := ""
	for i := len(turns) - 1; i >= 0; i-- {
		if turns[i].Role == "user" {
			userText = turns[i].Text
			break
		}
	}
	if pending != "" {
		userText = pending
		turns = append(turns, clarification.Turn{Role: "user", Text: pending})
	}
	if userText == "" {
		return clarification.Decision{}, false
	}
	input := clarification.Input{
		UserText:       userText,
		RecentTurns:    turns,
		ToolName:       call.Name,
		Arguments:      append(json.RawMessage(nil), call.Input...),
		ExpectedEffect: expectedEffectFor(call),
	}
	if b.state != nil {
		if window, _ := b.state.Observation(); window != nil {
			input.Window = *window
		}
	}
	decision, err := b.clarifyAnalyzer.Assess(ctx, input)
	if err != nil {
		// Fail open: an analyzer outage must not block every desktop action.
		return clarification.Decision{}, false
	}
	return decision, true
}

func (b *ToolBridge) markClarificationPrompted() {
	if b == nil {
		return
	}
	b.turnMu.Lock()
	b.clarificationPrompted = true
	b.turnMu.Unlock()
}

func (b *ToolBridge) clarificationWasPrompted() bool {
	if b == nil {
		return false
	}
	b.turnMu.Lock()
	defer b.turnMu.Unlock()
	return b.clarificationPrompted
}

func (b *ToolBridge) emitClarification(call model.ToolCall, status string, decision clarification.Decision) {
	b.emitEvent(Event{
		Type:     EventClarification,
		CallID:   call.ID,
		Name:     call.Name,
		Status:   status,
		Question: decision.Question,
		Reason:   decision.Reason,
	})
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
	started := time.Now()
	call := model.ToolCall{
		ID:    ev.CallID,
		Name:  ev.Name,
		Input: normalizeToolInput(ev.Arguments),
	}
	defer b.releaseCallID(call.ID)
	b.syncLoopGuardTurn()

	if !b.disableFencing && item.generation != b.generation.Load() {
		result := cancelledResult("interrupted")
		b.publishToolResult(context.Background(), call, result)
		return
	}
	callCtx, cancelCall := context.WithCancel(ctx)
	b.setActiveCall(call.ID, cancelCall)
	defer func() {
		b.clearActiveCall(call.ID)
		cancelCall()
	}()

	var result tools.ToolResult
	if err := b.validateCall(call); err != nil {
		b.malformedCalls++
		reason := "invalid tool call: " + err.Error()
		if hint := malformedToolInputHint(call.Input); hint != "" {
			reason = "invalid tool call: " + hint
		}
		if preview := toolInputPreview(call.Input); preview != "" {
			reason += " (input: " + preview + ")"
		}
		log.Printf("invalid tool call: name=%s call_id=%s error=%v input=%q", call.Name, call.ID, err, truncateForLog(string(call.Input), 1000))
		if b.malformedCalls >= malformedCallLimit {
			reason += " (malformed tool-call limit reached)"
		}
		result = rejectedResult(reason)
	} else if reason := b.loopGuardReason(call); reason != "" {
		result = rejectedResult(reason)
	} else if reason := b.failedActions.blockDone(call.Name, b.userTurns.Load()); reason != "" {
		result = rejectedResult(reason)
	} else if reason := b.lastAction.blockFollowUp(call.Name, item); reason != "" {
		result = rejectedResult(reason)
	} else {
		b.malformedCalls = 0
		scene := b.lastAction.sceneFor(call.Name, item)
		b.seenElements, b.sceneElements = item.elements, item.elements
		if scene != item.scene {
			b.sceneElements = b.lastAction.elements
		}
		result = b.runCall(callCtx, call, scene, item.generation)
		if (!b.disableFencing && item.generation != b.generation.Load()) || callCtx.Err() != nil {
			result = cancelledResult("interrupted")
		} else {
			b.recordActionResult(call, result)
			b.failedActions.record(call, result, b.userTurns.Load())
		}
	}
	b.lastAction.record(call, result, b.state)

	if result.OK && call.Name == "ask_clarification" && result.Question != "" {
		b.markClarificationPrompted()
		b.emitEvent(Event{
			Type:     EventClarification,
			CallID:   call.ID,
			Name:     call.Name,
			Status:   "asked",
			Question: result.Question,
			Options:  append([]string(nil), result.Options...),
		})
	}
	if result.OK && b.scheduler != nil {
		sendFrame := result.Frame != nil || policy.IsSideEffect(call.Name)
		if sendFrame {
			_, _ = b.scheduler.CaptureNow(callCtx)
		}
	}
	result.ElapsedMs = time.Since(started).Milliseconds()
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
	if sendsElements(result) && b.state != nil {
		_, elements := b.state.Elements()
		b.sentElementsMu.Lock()
		b.sentElements = elements
		b.sentElementsMu.Unlock()
	}
	if b.contextBudget != nil && b.contextBudget.Soft() && len(result.Elements) > 12 {
		result.Elements = result.Elements[:12]
	}
	resultJSON := encodeToolResultJSON(result)
	if b.contextBudget != nil {
		b.contextBudget.AddText(resultJSON)
	}
	ok := result.OK
	resultEvent := Event{
		Type:          EventToolResult,
		CallID:        call.ID,
		Name:          call.Name,
		OK:            &ok,
		Output:        result.Text,
		Error:         result.Error,
		Status:        result.Status,
		ObservationID: result.ObservationID,
		Verdict:       result.Verdict,
		Target:        result.Target,
		Question:      result.Question,
		Options:       result.Options,
		Data:          result.Data,
		Changed:       result.Changed,
		ChangeRatio:   result.ChangeRatio,
		ElapsedMs:     result.ElapsedMs,
		Terminal:      result.Terminal,
		FinishReason:  result.FinishReason,
		Summary:       result.Summary,
	}
	b.emitEvent(resultEvent)
	if b.journal != nil {
		_ = b.journal.Append(resultEvent)
	}
	// Terminal tools end the live task; do not ask the provider to continue.
	// When the context budget is exhausted we also skip the in-session
	// continuation and let the manager hand off to a fresh provider session.
	if b.adapter != nil && !result.Terminal && (b.contextBudget == nil || !b.contextBudget.Hard()) {
		if sendCtx == nil {
			sendCtx = context.Background()
		}
		if err := b.adapter.SendToolResult(sendCtx, ToolResult{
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

// lastAction is the outcome of the last action. A model often sends a click, the
// text and Enter together: the later calls were written before it saw what the
// first one did. Only the tool worker uses it.
type lastAction struct {
	tool, reason string
	ok, stroke   bool
	after        *desktop.ObservationSnapshot
	elements     []desktop.Element
	finishedAt   time.Time
}

func (l *lastAction) record(call model.ToolCall, result tools.ToolResult, state *tools.RunState) {
	tool := call.Name
	if tool != "act" && !policy.IsSideEffect(tool) {
		return
	}
	*l = lastAction{tool: tool, reason: result.Error, ok: result.OK, stroke: isStroke(tool, call.Input), finishedAt: time.Now()}
	if result.OK {
		if l.after = result.Snapshot; l.after == nil {
			l.after = state.Snapshot()
		}
		_, l.elements = state.Elements()
	}
}

// followedBy reports whether item is keyboard input sent before the last action
// had finished, or a stroke sent with the stroke before it. Other pointer
// actions aim at what the model saw, so they never count.
func (l *lastAction) followedBy(tool string, item queuedToolCall) bool {
	keys := tool == "type" || tool == "press"
	strokes := l.stroke && isStroke(tool, item.event.Arguments)
	return (keys || strokes) && l.tool != "" && item.queuedAt.Before(l.finishedAt)
}

// isStroke reports whether a call draws freehand: draw, or a drag along a path. Strokes
// of one drawing touch, so each may start on what another has just drawn.
func isStroke(tool string, input json.RawMessage) bool {
	var in struct {
		Path []json.RawMessage `json:"path"`
	}
	return tool == "draw" || tool == "drag" && json.Unmarshal(input, &in) == nil && len(in.Path) > 0
}

// blockFollowUp refuses input that counted on an action that failed.
func (l *lastAction) blockFollowUp(tool string, item queuedToolCall) string {
	if l.ok || !l.followedBy(tool, item) {
		return ""
	}
	return fmt.Sprintf("nothing was done: the %s you sent just before did not succeed (%s). Call observe, then act on what you see", l.tool, l.reason)
}

// sceneFor is the screen a call must still find. Input that follows an
// action in the same window finds the screen as that action left it, like the
// steps of act: the change is the action's own. Any other change, or another
// window in front, still makes the call stale.
func (l *lastAction) sceneFor(tool string, item queuedToolCall) *desktop.ObservationSnapshot {
	if !l.ok || !l.followedBy(tool, item) || item.scene == nil || l.after == nil || l.after.Window.ID != item.scene.Window.ID {
		return item.scene
	}
	return l.after
}

// maxDoneRefusals is how often done is refused over the same failed action. The
// limit is for a result that is there anyway, such as a page already open.
const maxDoneRefusals = 2

// failedActions remembers the last action that failed in a user turn, so that
// done is refused: a model may announce success over a failed action. Only the
// tool worker uses it.
type failedActions struct {
	tool, input, reason string
	turn                uint64
	refusals            int
}

func (f *failedActions) record(call model.ToolCall, result tools.ToolResult, turn uint64) {
	tool := call.Name
	if tool != "act" && !policy.IsSideEffect(tool) {
		return
	}
	if !result.OK {
		*f = failedActions{tool: tool, input: compactInput(call.Input), reason: result.Error, turn: turn}
		return
	}
	switch tool {
	case "focus_window", "open_app", "open_url":
		// Getting to a window does not make up for what failed in it.
		if tool != f.tool {
			return
		}
	}
	*f = failedActions{}
}

func compactInput(input json.RawMessage) string {
	var out bytes.Buffer
	if json.Compact(&out, input) != nil {
		return toolInputPreview(input)
	}
	return toolInputPreview(out.Bytes())
}

func (f *failedActions) blockDone(tool string, turn uint64) string {
	if tool != "done" || f.tool == "" {
		return ""
	}
	if f.turn != turn || f.refusals == maxDoneRefusals {
		*f = failedActions{}
		return ""
	}
	f.refusals++
	if f.refusals > 1 {
		return fmt.Sprintf("still not done: %s %s did not succeed and no action has succeeded since, so its effect is missing. If the task needs it, do it now. Call done again only if you can see the final result itself on the screen, not just the step before it; otherwise call fail", f.tool, f.input)
	}
	return fmt.Sprintf("not done: your last %s did not succeed (%s). Observe the screen and finish the task, or call fail and tell the user what is missing. Call done again only if the screen shows the result", f.tool, f.reason)
}

func (b *ToolBridge) runCall(ctx context.Context, call model.ToolCall, scene *desktop.ObservationSnapshot, generation uint64) tools.ToolResult {
	if !b.disableFencing && generation != b.generation.Load() {
		return cancelledResult("interrupted")
	}
	if b.deps.Tools == nil {
		return rejectedResult("tools are not configured")
	}
	if b.scheduler != nil && !b.scheduler.ScreenSharingEnabled() && screenDependentTools[call.Name] {
		return rejectedResult(`screen sharing is disabled; enable "Let the model see my screen" in Settings → Model before using ` + call.Name)
	}
	tool, ok := b.deps.Tools.Get(call.Name)
	if !ok {
		return rejectedResult(fmt.Sprintf("unknown tool %q", call.Name))
	}
	if call.Name == "act" {
		return b.runAct(ctx, call, scene, generation)
	}
	sideEffect := policy.IsSideEffect(call.Name)

	terminalTool := call.Name == "done" || call.Name == "fail"
	if (sideEffect || terminalTool) && b.clarifyMode != clarification.ModeOff && b.clarifyAnalyzer != nil {
		if terminalTool && b.clarificationWasPrompted() {
			// Clarification was already requested/asked in this user turn.
		} else if clarifyDecision, evaluated := b.assessClarification(ctx, call); evaluated && clarifyDecision.NeedsClarification {
			question := strings.TrimSpace(clarifyDecision.Question)
			if question == "" {
				question = "Could you clarify what you want me to do?"
			}
			if b.clarifyMode == clarification.ModeEnforce {
				b.markClarificationPrompted()
				b.turnMu.Lock()
				b.clarifyBlocks++
				blocks := b.clarifyBlocks
				b.turnMu.Unlock()
				message := "clarification_required: " + question + "; ask the user a concise question and wait for the answer"
				if blocks > 2 {
					message = "clarification_required: clarification was already requested; wait for the user's answer before acting"
				}
				b.emitClarification(call, "required", clarification.Decision{Question: question, Reason: clarifyDecision.Reason})
				result := rejectedResult(message)
				result.Question = question
				return result
			}
			if sideEffect {
				b.emitClarification(call, "shadow", clarifyDecision)
			}
		}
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
			return rejectedResult("policy denied: " + reason)
		case policy.RequireApproval:
			// The preflight capture and approval wait happen below in order.
		}
	}

	var preflight *desktop.ObservationSnapshot
	if sideEffect {
		fresh, err := b.captureFresh(ctx)
		noWindow := errors.Is(err, desktop.ErrNoAppWindow) && windowlessTools[call.Name]
		if err != nil && !noWindow {
			return failedResult("observe active window: " + err.Error())
		}
		if !noWindow && !b.disableStale && scene != nil && !b.sceneHolds(ctx, call, *scene, fresh) {
			b.refreshModelFrame(ctx)
			if scene.Window.ID != fresh.Window.ID {
				// Typically calls sent together with the one that switched.
				return rejectedResult(fmt.Sprintf("stale observation: the window in front is now %q and you have not seen its content; nothing was done. Call observe, look at what it holds, then act", fresh.Window.Title))
			}
			return rejectedResult("stale observation: the screen changed since you last observed it; call observe again before acting. If the page keeps changing, use element_id targets")
		}
		if !noWindow {
			preflight = &fresh
		}
	}

	target := approvalTarget{grantable: decision.Grantable}
	if preflight != nil {
		target.app = preflight.Window.ProcessName
		target.title = preflight.Window.Title
	}
	if decision.Kind == policy.RequireApproval && b.standingGrant(call, target) {
		// The user allowed this kind of action in this application always.
		decision.Kind = policy.Allow
	}
	if decision.Kind == policy.RequireApproval {
		allowed, denyReason, err := b.awaitApproval(ctx, call, call.Input, decision.Reason, target)
		if err != nil {
			return rejectedResult("approval error: " + err.Error())
		}
		if !allowed {
			reason := denyReason
			if reason == "" {
				reason = "user denied the action"
			}
			return rejectedResult("approval denied: " + reason)
		}
		if sideEffect {
			fresh, err := b.captureFresh(ctx)
			// Still on the desktop, as when the approval was asked for.
			noWindow := preflight == nil && errors.Is(err, desktop.ErrNoAppWindow)
			if err != nil && !noWindow {
				return failedResult("re-observe after approval: " + err.Error())
			}
			if !b.disableStale && preflight != nil && !b.sceneHolds(ctx, call, *preflight, fresh) {
				b.refreshModelFrame(ctx)
				return rejectedResult("screen changed while waiting for approval; action cancelled; call observe again")
			}
			if !noWindow {
				preflight = &fresh
			}
		}
	}

	if !b.disableFencing && generation != b.generation.Load() {
		return cancelledResult("interrupted")
	}
	if sideEffect && b.policy != nil {
		if err := b.policy.WaitForSlot(ctx); err != nil {
			return failedResult("policy wait error: " + err.Error())
		}
	}
	if !b.disableFencing && generation != b.generation.Load() {
		return cancelledResult("interrupted")
	}
	env := b.env
	env.UserTurns = b.userTurns.Load()
	env.UserText = b.LastUserText()
	env.SeenElements = b.seenElements
	if isStroke(call.Name, call.Input) {
		env.Scene = scene
	}
	env.ScreenHidden = b.scheduler != nil && !b.scheduler.ScreenSharingEnabled()
	env.ReportAction = func(report tools.ActionReport) {
		input := append(json.RawMessage(nil), call.Input...)
		if report.Name == "" {
			report.Name = call.Name
		} else {
			// A part of the call, such as a stroke of draw, shown as that action.
			input, _ = json.Marshal(map[string]any{"path": report.Path})
		}
		actionReport := report
		b.emitEvent(Event{
			Type:   EventAction,
			CallID: call.ID,
			Name:   report.Name,
			Input:  input,
			Action: &actionReport,
		})
	}
	result := tool.Execute(ctx, call, env)
	if sideEffect && b.policy != nil {
		b.policy.RecordAction()
	}
	if !result.OK && strings.Contains(strings.ToLower(result.Error), "stale_target") {
		b.refreshModelFrame(ctx)
	}
	if !result.OK {
		if result.Status == "" {
			result.Status = tools.StatusFailed
		}
		if result.TextMismatch {
			// The model has to see what the field holds instead of the text.
			b.refreshModelFrame(ctx)
		}
		return result
	}
	if result.ObservationID == "" && result.Frame != nil {
		result.ObservationID = result.Frame.ID
	}
	if sideEffect && !b.disableVerifier && b.verifier != nil && preflight != nil {
		after := result.Snapshot
		if after == nil {
			after = b.state.Snapshot()
		}
		if after == nil {
			after = preflight
		}
		effect := expectedEffectFor(call)
		if result.Verdict == nil { // else the tool has better evidence
			verdict := b.verifier.Assess(ctx, verify.Check{
				ToolName:       call.Name,
				Before:         *preflight,
				After:          *after,
				ExpectedEffect: effect,
				TargetROI:      result.TargetROI,
			})
			result.Verdict = &verdict
		}
		result.ExpectedEffect = effect
		result.Status = tools.StatusVerified
		applyVerdictToResult(&result, *result.Verdict)
		if result.ObservationID == "" && after.Frame.ID != "" {
			result.ObservationID = after.Frame.ID
		}
	} else if result.Status == "" {
		result.Status = tools.StatusExecuted
	}
	return result
}

func cancelledResult(reason string) tools.ToolResult {
	return tools.ToolResult{OK: false, Status: tools.StatusCancelled, Error: "cancelled: " + reason}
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
			Input: normalizeToolInput(item.event.Arguments),
		}
		b.releaseCallID(call.ID)
		result := cancelledResult(reason)
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		b.publishToolResult(ctx, call, result)
		cancel()
	}
}

func rejectedResult(reason string) tools.ToolResult {
	return tools.ToolResult{OK: false, Status: tools.StatusRejected, Error: reason}
}

func failedResult(reason string) tools.ToolResult {
	return tools.ToolResult{OK: false, Status: tools.StatusFailed, Error: reason}
}

func (b *ToolBridge) captureFresh(ctx context.Context) (desktop.ObservationSnapshot, error) {
	if b.deps.Bridge == nil {
		return desktop.ObservationSnapshot{}, errors.New("desktop bridge is not configured")
	}
	capture, err := b.deps.Bridge.Capture(ctx, desktop.CaptureRequest{})
	if err != nil {
		return desktop.ObservationSnapshot{}, err
	}
	if capture.Image == nil {
		return desktop.ObservationSnapshot{}, errors.New("capture returned no image")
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
	if b.state != nil {
		b.state.RecordObservationWithImage(&window, &frame, &thumbnail, nil, capture.Image)
		if snapshot := b.state.Snapshot(); snapshot != nil {
			return *snapshot, nil
		}
	}
	return desktop.ObservationSnapshot{
		Window:     window,
		Frame:      frame,
		Thumbnail:  thumbnail,
		Image:      capture.Image,
		CapturedAt: time.Now().UTC(),
	}, nil
}

func (b *ToolBridge) refreshModelFrame(ctx context.Context) {
	if b.scheduler != nil {
		_, _ = b.scheduler.CaptureNow(ctx)
	}
}

// sceneFresh reports whether current still matches the snapshot the model was
// given. Window geometry changes are always stale; screen edits use a small
// thumbnail threshold to ignore capture noise.
func sceneFresh(before, current desktop.ObservationSnapshot) bool {
	if !sameWindow(before, current) {
		return false
	}
	// Observe/frame-scheduler snapshots store the downscaled frame dimensions,
	// while preflight captures use raw capture bounds. Compare aspect ratio
	// instead of absolute pixel size so a max-dimension rescale does not look
	// like a screen change. Window geometry is already checked above.
	if before.Frame.Width > 0 && before.Frame.Height > 0 &&
		current.Frame.Width > 0 && current.Frame.Height > 0 {
		beforeRatio := float64(before.Frame.Width) / float64(before.Frame.Height)
		currentRatio := float64(current.Frame.Width) / float64(current.Frame.Height)
		if math.Abs(beforeRatio-currentRatio) > 0.02 {
			return false
		}
	}
	if len(before.Thumbnail.Gray) == 0 || len(current.Thumbnail.Gray) == 0 {
		return true
	}
	opts := desktop.DefaultDiffOptions()
	opts.ChangeThreshold = sceneDriftThreshold
	diff := desktop.CompareThumbnails(before.Thumbnail, current.Thumbnail, opts)
	return !diff.Changed
}

func expectedEffectFor(call model.ToolCall) string {
	var payload struct {
		ExpectedEffect string            `json:"expected_effect"`
		Path           []json.RawMessage `json:"path"`
	}
	if len(call.Input) > 0 {
		_ = json.Unmarshal(call.Input, &payload)
	}
	if effect := strings.TrimSpace(payload.ExpectedEffect); effect != "" {
		return effect
	}
	switch call.Name {
	case "click":
		return "The target was clicked."
	case "scroll":
		return "The page content scrolled."
	case "drag":
		if len(payload.Path) > 0 {
			return "A stroke was drawn along the dragged path."
		}
		return "The dragged item moved to its destination."
	case "draw":
		return "The figure appeared on the drawing sheet."
	case "type":
		return "The typed text appeared in the focused field."
	case "press":
		return "The key press changed the screen."
	case "open_url":
		return "The URL opened."
	case "open_app":
		return "The application opened."
	default:
		return "The action produced a visible result."
	}
}

func compactElementsForModel(elements []tools.ElementInfo) []map[string]any {
	out := make([]map[string]any, 0, len(elements))
	for _, el := range elements {
		item := map[string]any{
			"id":      el.ID,
			"role":    el.Role,
			"enabled": el.Enabled,
		}
		if name := truncateForLog(el.Name, 40); name != "" {
			item["name"] = name
		} else if desc := truncateForLog(el.Description, 40); desc != "" {
			item["description"] = desc
		}
		if el.X != 0 || el.Y != 0 {
			item["x"] = el.X
			item["y"] = el.Y
		}
		out = append(out, item)
	}
	return out
}

// sendsElements reports whether the model is given the element table of result.
// After an action that changed nothing it keeps the ids of the table it has.
// observe has no verdict and always gives the table: the model asked for it.
func sendsElements(result tools.ToolResult) bool {
	return len(result.Elements) > 0 && (result.Verdict == nil || result.Changed == nil || *result.Changed)
}

func encodeToolResultJSON(result tools.ToolResult) string {
	payload := map[string]any{
		"status": result.Status,
		"ok":     result.OK,
	}
	if result.Changed != nil {
		payload["changed"] = *result.Changed
	}
	if result.Window != nil {
		payload["window"] = map[string]any{
			"id":    result.Window.ID,
			"title": result.Window.Title,
		}
	}
	if sendsElements(result) {
		payload["elements"] = compactElementsForModel(result.Elements)
	}
	if len(result.Windows) > 0 {
		payload["windows"] = result.Windows
	}
	if len(result.Steps) > 0 {
		payload["steps"] = result.Steps
	}
	if result.ObservationID != "" {
		payload["observation_id"] = result.ObservationID
	}
	if result.Verdict != nil && result.Verdict.Kind != "" {
		payload["verdict"] = map[string]any{"kind": string(result.Verdict.Kind)}
	}
	if result.Question != "" {
		payload["question"] = result.Question
	}
	if len(result.Options) > 0 {
		payload["options"] = result.Options
	}
	if len(result.Data) > 0 {
		payload["data"] = result.Data
	}
	if result.Error != "" {
		payload["error"] = result.Error
	}
	if result.Text != "" {
		payload["message"] = result.Text
	}
	data, err := json.Marshal(payload)
	if err != nil {
		return ""
	}
	return string(data)
}

// approvalTarget is the application an approval acts in, and whether a
// standing grant may cover it.
type approvalTarget struct {
	app, title string
	grantable  bool
}

// standingGrant reports whether a saved "always allow" covers call in the
// target application, and records it as an approval_resolved event.
func (b *ToolBridge) standingGrant(call model.ToolCall, target approvalTarget) bool {
	if !target.grantable || strings.TrimSpace(target.app) == "" || b.deps.Grants == nil {
		return false
	}
	grant, ok := b.deps.Grants.Lookup(call.Name, target.app)
	if !ok {
		return false
	}
	allowed := true
	ev := Event{
		Type:     EventApprovalResolved,
		CallID:   call.ID,
		Name:     call.Name,
		Allowed:  &allowed,
		Reason:   "always allowed",
		App:      grant.App,
		AppTitle: target.title,
		GrantID:  grant.ID,
	}
	b.emitEvent(ev)
	if b.journal != nil {
		_ = b.journal.Append(ev)
	}
	return true
}

func (b *ToolBridge) awaitApproval(ctx context.Context, call model.ToolCall, input json.RawMessage, reason string, target approvalTarget) (bool, string, error) {
	if b.deps.Approver == nil {
		return false, "approval required but no approval handler is configured", nil
	}
	grantable := target.grantable && strings.TrimSpace(target.app) != "" && b.deps.Grants != nil
	pending, err := b.deps.Approver.Prepare(approval.Request{
		TaskID:     b.sessionID,
		ToolCallID: call.ID,
		ToolName:   call.Name,
		Input:      append(json.RawMessage(nil), input...),
		Reason:     reason,
		App:        target.app,
		Title:      target.title,
		Grantable:  grantable,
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
		App:       target.app,
		AppTitle:  target.title,
		Grantable: grantable,
	}
	b.emitEvent(approvalEvent)
	if b.journal != nil {
		_ = b.journal.Append(approvalEvent)
	}
	resolved := func(allowed bool, why string, grantID string) {
		ev := Event{
			Type:      EventApprovalResolved,
			RequestID: pending.RequestID,
			CallID:    call.ID,
			Name:      call.Name,
			Allowed:   &allowed,
			Reason:    why,
			App:       target.app,
			AppTitle:  target.title,
			GrantID:   grantID,
		}
		b.emitEvent(ev)
		if b.journal != nil {
			_ = b.journal.Append(ev)
		}
	}
	waitCtx, cancel := context.WithTimeout(ctx, b.approvalTimeout)
	defer cancel()
	decision, err := pending.Wait(waitCtx)
	if err != nil {
		cancelPending()
		if errors.Is(err, context.DeadlineExceeded) {
			resolved(false, "approval timed out", "")
			return false, "approval timed out", nil
		}
		resolved(false, "cancelled", "")
		return false, "", err
	}
	if !decision.Allowed {
		resolved(false, decision.Reason, "")
		return false, decision.Reason, nil
	}
	grantID := ""
	if decision.Grant != nil {
		grantID = decision.Grant.ID
	}
	resolved(true, decision.Reason, grantID)
	return true, "", nil
}

// syncLoopGuardTurn clears per-signature no-change history when the user starts
// a new spoken turn, while keeping the run goroutine as the only mutator of the
// loop guard map.
func (b *ToolBridge) syncLoopGuardTurn() {
	turns := b.userTurns.Load()
	if turns == b.loopTurn {
		return
	}
	b.loopTurn = turns
	b.noChangeBySig = nil
	b.noChangeOrder = nil
}

func (b *ToolBridge) loopGuardReason(call model.ToolCall) string {
	if !policy.IsSideEffect(call.Name) {
		return ""
	}
	count := b.noChangeBySig[actionSignature(call)]
	if count < loopGuardNoChangeLimit {
		return ""
	}
	return fmt.Sprintf(
		"loop guard: repeated %s with identical input produced no visible change %d times; observe the screen and try a different approach or target",
		call.Name,
		count,
	)
}

func (b *ToolBridge) recordActionResult(call model.ToolCall, result tools.ToolResult) {
	if !policy.IsSideEffect(call.Name) || (!result.OK && !result.TextMismatch) {
		return
	}
	signature := actionSignature(call)
	if !actionHadNoVisibleChange(result) {
		b.clearNoChangeSignature(signature)
		return
	}
	if b.noChangeBySig == nil {
		b.noChangeBySig = make(map[string]int)
	}
	b.noChangeBySig[signature]++
	b.touchNoChangeSignature(signature)
}

func (b *ToolBridge) clearNoChangeSignature(signature string) {
	if b.noChangeBySig != nil {
		delete(b.noChangeBySig, signature)
	}
	for i := 0; i < len(b.noChangeOrder); {
		if b.noChangeOrder[i] == signature {
			b.noChangeOrder = append(b.noChangeOrder[:i], b.noChangeOrder[i+1:]...)
			continue
		}
		i++
	}
}

func (b *ToolBridge) touchNoChangeSignature(signature string) {
	for i, existing := range b.noChangeOrder {
		if existing == signature {
			b.noChangeOrder = append(b.noChangeOrder[:i], b.noChangeOrder[i+1:]...)
			break
		}
	}
	b.noChangeOrder = append(b.noChangeOrder, signature)
	for len(b.noChangeOrder) > loopGuardHistoryLimit {
		oldest := b.noChangeOrder[0]
		b.noChangeOrder = b.noChangeOrder[1:]
		delete(b.noChangeBySig, oldest)
	}
}

func actionHadNoVisibleChange(result tools.ToolResult) bool {
	if result.TextMismatch {
		// Typing the same text over and over does not help either.
		return true
	}
	if !result.OK {
		return false
	}
	if result.Verdict != nil {
		switch result.Verdict.Kind {
		case verify.VerdictContradicted:
			return true
		case verify.VerdictConfirmed:
			return false
		}
	}
	return result.Changed != nil && !*result.Changed
}

// applyVerdictToResult makes the model-facing changed flag and summary agree
// with the verifier verdict. Without this a stale tool-side diff could report
// "No visible change detected" while the structured verdict said confirmed.
func applyVerdictToResult(result *tools.ToolResult, verdict verify.Verdict) {
	if result == nil {
		return
	}
	switch verdict.Kind {
	case verify.VerdictConfirmed:
		changed := true
		result.Changed = &changed
		if strings.Contains(result.Text, "No visible change detected.") {
			result.Text = strings.ReplaceAll(result.Text, "No visible change detected.", "Visible screen change detected.")
		}
	case verify.VerdictContradicted:
		changed := false
		result.Changed = &changed
		text := strings.TrimSpace(result.Text)
		if !strings.Contains(text, "No visible change detected.") {
			if text == "" {
				text = "No visible change detected."
			} else {
				text += " No visible change detected."
			}
		}
		result.Text = text
	}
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
	if fields, ok := decoded.(map[string]any); ok {
		// expected_effect is verifier guidance, not part of the action.
		delete(fields, "expected_effect")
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

func truncateForLog(value string, max int) string {
	runes := []rune(value)
	if len(runes) <= max {
		return value
	}
	return string(runes[:max]) + "…"
}

func malformedToolInputHint(input json.RawMessage) string {
	trimmed := bytes.TrimSpace(input)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return ""
	}
	var text string
	if err := json.Unmarshal(trimmed, &text); err != nil {
		return ""
	}
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "{") {
		return "arguments were not a complete JSON object (truncated or malformed); retry the tool call with complete JSON arguments"
	}
	return ""
}

func toolInputPreview(input json.RawMessage) string {
	text := strings.TrimSpace(string(input))
	if text == "" {
		return ""
	}
	runes := []rune(text)
	if len(runes) > 160 {
		return string(runes[:160]) + "…"
	}
	return text
}

func normalizeToolInput(raw json.RawMessage) json.RawMessage {
	return normalizeToolInputDepth(raw, 0)
}

func normalizeToolInputDepth(raw json.RawMessage, depth int) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage(`{}`)
	}
	// Providers occasionally double-encode JSON arguments as a JSON string
	// (for example "{\"direction\":\"down\"}"), or wrap the object in a
	// sentence/code fence. Unwrap string layers and salvage an embedded JSON
	// object so schema validation sees the intended arguments.
	candidate := trimmed
	for i := 0; i < 3 && len(candidate) > 0 && candidate[0] == '"'; i++ {
		var decoded string
		if err := json.Unmarshal(candidate, &decoded); err != nil {
			break
		}
		inner := bytes.TrimSpace([]byte(decoded))
		if len(inner) == 0 {
			return json.RawMessage(`{}`)
		}
		if json.Valid(inner) {
			candidate = inner
			continue
		}
		if extracted, ok := extractJSONObject(inner); ok {
			return extracted
		}
		return json.RawMessage(append([]byte(nil), candidate...))
	}
	if len(candidate) == 0 {
		return json.RawMessage(`{}`)
	}
	if json.Valid(candidate) {
		if candidate[0] == '[' {
			var items []json.RawMessage
			if json.Unmarshal(candidate, &items) == nil && len(items) == 1 && depth < 4 {
				item := bytes.TrimSpace(items[0])
				if len(item) > 0 {
					normalized := normalizeToolInputDepth(item, depth+1)
					if len(normalized) > 0 && normalized[0] == '{' && json.Valid(normalized) {
						return normalized
					}
				}
			}
		}
		return json.RawMessage(append([]byte(nil), candidate...))
	}
	if extracted, ok := extractJSONObject(candidate); ok {
		return extracted
	}
	quoted, _ := json.Marshal(string(raw))
	return json.RawMessage(quoted)
}

// extractJSONObject salvages a JSON object from text wrappers such as code
// fences or brief prose around the arguments.
func extractJSONObject(raw []byte) (json.RawMessage, bool) {
	text := string(raw)
	start := bytes.IndexByte([]byte(text), '{')
	end := bytes.LastIndexByte([]byte(text), '}')
	if start < 0 || end <= start {
		return nil, false
	}
	candidate := bytes.TrimSpace([]byte(text[start : end+1]))
	if !json.Valid(candidate) {
		return nil, false
	}
	var obj map[string]any
	if err := json.Unmarshal(candidate, &obj); err != nil {
		return nil, false
	}
	return json.RawMessage(candidate), true
}
