// Package execution is the shared tool-execution core used by every session
// loop (turn-based agent harness and realtime voice). It owns validation,
// policy, approvals, target freshness, execution, verification and loop guards;
// it is deliberately independent of any model/provider transport.
package execution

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
	"github.com/icodehq/icode-dive/sidecar/internal/grounding"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/session"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

const (
	DefaultApprovalTimeout = 60 * time.Second
	loopGuardNoChangeLimit = 2
	loopGuardHistoryLimit  = 8
	sceneDriftThreshold    = 0.01
	malformedCallLimit     = 3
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

// ApprovalBroker is the subset of the service approval broker the execution
// core needs.
type ApprovalBroker interface {
	Prepare(req approval.Request) (*approval.Pending, error)
	ClearTask(taskID string)
}

// GrantLookup finds the user's standing "always allow" for a tool in an
// application (by process name). The service approval broker implements it.
type GrantLookup interface {
	Lookup(tool, app string) (approval.Grant, bool)
}

// Dependencies are the shared runtime services required by Executor.
type Dependencies struct {
	Bridge          desktop.Bridge
	Tools           *tools.Registry
	Approver        ApprovalBroker
	Grants          GrantLookup
	PolicyConfig    policy.Config
	SettleDelay     time.Duration
	SettleMax       time.Duration
	Verifier        verify.Verifier
	Grounder        grounding.Grounder
	ClarifyMode     clarification.Mode
	ClarifyAnalyzer clarification.Analyzer
	DisableStale    bool
	DisableVerifier bool
	DisableFencing  bool
}

func (d Dependencies) withDefaults() Dependencies {
	if d.SettleDelay <= 0 {
		d.SettleDelay = tools.DefaultActionSettle
	}
	if d.Verifier == nil {
		d.Verifier = verify.NewOS()
	}
	return d
}

// Options configures optional callbacks owned by a session driver.
type Options struct {
	ApprovalTimeout      time.Duration
	ScreenSharingEnabled func() bool
	RefreshObservation   func(context.Context)
}

// Request is one tool call to execute.
type Request struct {
	Call  model.ToolCall
	Scene *desktop.ObservationSnapshot
	// Elements is the element table the model had when it made the call: ids
	// change with each one.
	Elements []desktop.Element
	// SentAt is when the model sent the call. Keyboard input sent before the
	// previous action had finished counts on that action. Zero means now.
	SentAt time.Time
	// Fence reports whether the call is still valid. Returning false turns the
	// result into cancelled (used for interruption/generation checks).
	Fence func() bool
}

// Executor executes normalized tool calls through policy, approvals,
// verification and loop guards. Callers must serialize Execute (and the
// realtime bridge/agent loop both do).
type Executor struct {
	sessionID string
	deps      Dependencies
	state     *tools.RunState
	env       tools.ToolEnv
	emit      func(session.Event)

	approvalTimeout      time.Duration
	screenSharingEnabled func() bool
	refreshObservation   func(context.Context)

	policy          *policy.Engine
	verifier        verify.Verifier
	disableStale    bool
	disableVerifier bool
	disableFencing  bool
	clarifyMode     clarification.Mode
	clarifyAnalyzer clarification.Analyzer

	execMu sync.Mutex

	turnMu                sync.Mutex
	recentTurns           []clarification.Turn
	pendingUserText       string
	clarifyBlocks         int
	clarificationPrompted bool
	userTurns             atomic.Uint64

	loopTurn       uint64
	noChangeBySig  map[string]int
	noChangeOrder  []string
	malformedCalls int
	failedActions  failedActions
	lastAction     lastAction

	sentElementsMu sync.Mutex
	sentElements   []desktop.Element // the last table given to the model

	// For the call that is running.
	seenElements  []desktop.Element // the table its element ids refer to
	sceneElements []desktop.Element // the table of the screen it must still find
}

// NewExecutor builds a shared tool executor for one session.
func NewExecutor(sessionID string, deps Dependencies, state *tools.RunState, env tools.ToolEnv, emit func(session.Event), opts Options) *Executor {
	deps = deps.withDefaults()
	e := &Executor{
		sessionID:            sessionID,
		deps:                 deps,
		state:                state,
		env:                  env,
		emit:                 emit,
		approvalTimeout:      opts.ApprovalTimeout,
		screenSharingEnabled: opts.ScreenSharingEnabled,
		refreshObservation:   opts.RefreshObservation,
		verifier:             deps.Verifier,
		disableStale:         deps.DisableStale,
		disableVerifier:      deps.DisableVerifier,
		disableFencing:       deps.DisableFencing,
		clarifyMode:          deps.ClarifyMode,
		clarifyAnalyzer:      deps.ClarifyAnalyzer,
	}
	if e.approvalTimeout <= 0 {
		e.approvalTimeout = DefaultApprovalTimeout
	}
	if e.clarifyMode == "" {
		e.clarifyMode = clarification.ModeOff
	}
	if deps.Tools != nil {
		cfg := deps.PolicyConfig
		if cfg.Mode == "" {
			cfg.Mode = policy.ModeReview
		}
		e.policy = policy.New(cfg)
	}
	return e
}

// SetApprovalTimeout overrides the approval wait timeout for subsequent calls.
func (e *Executor) SetApprovalTimeout(timeout time.Duration) {
	if e == nil || timeout <= 0 {
		return
	}
	e.approvalTimeout = timeout
}

// SentElements returns the last element table given to the model.
func (e *Executor) SentElements() []desktop.Element {
	if e == nil {
		return nil
	}
	e.sentElementsMu.Lock()
	defer e.sentElementsMu.Unlock()
	return e.sentElements
}

// NoteSent records that result is about to be given to the model. Session
// drivers call it right before sending the result.
func (e *Executor) NoteSent(result tools.ToolResult) {
	if e == nil || e.state == nil || !sendsElements(result) {
		return
	}
	_, elements := e.state.Elements()
	e.sentElementsMu.Lock()
	e.sentElements = elements
	e.sentElementsMu.Unlock()
}

// RecordTranscriptDelta accumulates partial user transcript text so a tool
// call that arrives before the final transcript can still be gated.
func (e *Executor) RecordTranscriptDelta(delta string) {
	if e == nil || strings.TrimSpace(delta) == "" {
		return
	}
	e.turnMu.Lock()
	e.pendingUserText += delta
	if len(e.pendingUserText) > 2000 {
		e.pendingUserText = e.pendingUserText[len(e.pendingUserText)-2000:]
	}
	e.turnMu.Unlock()
}

// RecordUserText appends a final user message for clarification context.
func (e *Executor) RecordUserText(text string) {
	if e == nil {
		return
	}
	e.turnMu.Lock()
	if strings.TrimSpace(text) == "" {
		text = e.pendingUserText
	}
	e.pendingUserText = ""
	e.turnMu.Unlock()
	if strings.TrimSpace(text) != "" {
		e.userTurns.Add(1)
	}
	e.recordTurn("user", text, true)
}

// RecordAssistantText appends a final assistant reply for clarification context.
func (e *Executor) RecordAssistantText(text string) {
	e.recordTurn("assistant", text, false)
}

// LastUserText returns the latest finalized user utterance, falling back to an
// in-flight transcript when a tool call arrives before its final transcript.
func (e *Executor) LastUserText() string {
	if e == nil {
		return ""
	}
	e.turnMu.Lock()
	defer e.turnMu.Unlock()
	for i := len(e.recentTurns) - 1; i >= 0; i-- {
		if e.recentTurns[i].Role != "user" {
			continue
		}
		if text := strings.TrimSpace(e.recentTurns[i].Text); text != "" {
			return text
		}
	}
	return strings.TrimSpace(e.pendingUserText)
}

func (e *Executor) recordTurn(role, text string, resetBlocks bool) {
	if e == nil {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	e.turnMu.Lock()
	defer e.turnMu.Unlock()
	e.recentTurns = append(e.recentTurns, clarification.Turn{Role: role, Text: text})
	if len(e.recentTurns) > 8 {
		e.recentTurns = append([]clarification.Turn(nil), e.recentTurns[len(e.recentTurns)-8:]...)
	}
	if resetBlocks {
		e.clarifyBlocks = 0
		e.clarificationPrompted = false
	}
}

// Execute runs one normalized tool call through the shared execution path.
func (e *Executor) Execute(ctx context.Context, req Request) tools.ToolResult {
	if e == nil {
		return rejectedResult("execution is not configured")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	e.execMu.Lock()
	defer e.execMu.Unlock()

	call := model.ToolCall{
		ID:    req.Call.ID,
		Name:  req.Call.Name,
		Input: NormalizeToolInput(req.Call.Input),
	}
	started := time.Now()
	valid := func() bool {
		if e.disableFencing || req.Fence == nil {
			return true
		}
		return req.Fence()
	}
	e.syncLoopGuardTurn()
	if !valid() {
		return CancelledResult("interrupted")
	}
	if req.SentAt.IsZero() {
		req.SentAt = started
	}

	var result tools.ToolResult
	if err := e.validateCall(call); err != nil {
		e.malformedCalls++
		reason := "invalid tool call: " + err.Error()
		if hint := malformedToolInputHint(call.Input); hint != "" {
			reason = "invalid tool call: " + hint
		}
		if preview := toolInputPreview(call.Input); preview != "" {
			reason += " (input: " + preview + ")"
		}
		log.Printf("invalid tool call: name=%s call_id=%s error=%v input=%q", call.Name, call.ID, err, truncateForLog(string(call.Input), 1000))
		if e.malformedCalls >= malformedCallLimit {
			reason += " (malformed tool-call limit reached)"
		}
		result = rejectedResult(reason)
	} else if reason := e.loopGuardReason(call); reason != "" {
		result = rejectedResult(reason)
	} else if reason := e.failedActions.blockDone(call.Name, e.userTurns.Load()); reason != "" {
		result = rejectedResult(reason)
	} else if reason := e.lastAction.blockFollowUp(call, req); reason != "" {
		result = rejectedResult(reason)
	} else {
		e.malformedCalls = 0
		scene := e.lastAction.sceneFor(call, req)
		e.seenElements, e.sceneElements = req.Elements, req.Elements
		if scene != req.Scene {
			e.sceneElements = e.lastAction.elements
		}
		result = e.runCall(ctx, call, scene, valid)
		if !valid() || ctx.Err() != nil {
			result = cancelledResult("interrupted")
		} else {
			e.recordActionResult(call, result)
			e.failedActions.record(call, result, e.userTurns.Load())
		}
	}
	e.lastAction.record(call, result, e.state)

	if result.OK && call.Name == "ask_clarification" && result.Question != "" {
		e.markClarificationPrompted()
		e.emitEvent(session.Event{
			Type:     session.EventClarification,
			CallID:   call.ID,
			Name:     call.Name,
			Status:   "asked",
			Question: result.Question,
			Options:  append([]string(nil), result.Options...),
		})
	}
	result.ElapsedMs = time.Since(started).Milliseconds()
	return result
}

func (e *Executor) validateCall(call model.ToolCall) error {
	if e.deps.Tools == nil {
		return errors.New("tools are not configured")
	}
	return e.deps.Tools.ValidateCallWithOptions(call, e.env.DefinitionOptions)
}

// lastAction is the outcome of the last action. A model often sends a click, the
// text and Enter together: the later calls were written before it saw what the
// first one did. Only Execute uses it.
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

// followedBy reports whether call is keyboard input sent before the last action
// had finished, or a stroke sent with the stroke before it. Other pointer
// actions aim at what the model saw, so they never count.
func (l *lastAction) followedBy(call model.ToolCall, req Request) bool {
	keys := call.Name == "type" || call.Name == "press"
	strokes := l.stroke && isStroke(call.Name, call.Input)
	return (keys || strokes) && l.tool != "" && req.SentAt.Before(l.finishedAt)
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
func (l *lastAction) blockFollowUp(call model.ToolCall, req Request) string {
	if l.ok || !l.followedBy(call, req) {
		return ""
	}
	return fmt.Sprintf("nothing was done: the %s you sent just before did not succeed (%s). Call observe, then act on what you see", l.tool, l.reason)
}

// sceneFor is the screen a call must still find. Input that follows an
// action in the same window finds the screen as that action left it, like the
// steps of act: the change is the action's own. Any other change, or another
// window in front, still makes the call stale.
func (l *lastAction) sceneFor(call model.ToolCall, req Request) *desktop.ObservationSnapshot {
	if !l.ok || !l.followedBy(call, req) || req.Scene == nil || l.after == nil || l.after.Window.ID != req.Scene.Window.ID {
		return req.Scene
	}
	return l.after
}

// maxDoneRefusals is how often done is refused over the same failed action. The
// limit is for a result that is there anyway, such as a page already open.
const maxDoneRefusals = 2

// failedActions remembers the last action that failed, or that verification
// contradicted, in a user turn, so that done is refused: a model may announce
// success over a failed action. Only Execute uses it.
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
	reason, failed := result.Error, !result.OK
	if v := result.Verdict; !failed && v != nil && v.Kind == verify.VerdictContradicted {
		reason, failed = "the screen contradicts it", true
		if v.Reason != "" {
			reason += ": " + v.Reason
		}
	}
	if failed {
		*f = failedActions{tool: tool, input: compactInput(call.Input), reason: reason, turn: turn}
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
	return fmt.Sprintf("done rejected: your last %s did not succeed (%s). Observe the screen and finish the task, or call fail and tell the user what is missing. Call done again only if the screen shows the result", f.tool, f.reason)
}

func (e *Executor) runCall(ctx context.Context, call model.ToolCall, scene *desktop.ObservationSnapshot, valid func() bool) tools.ToolResult {
	if !valid() {
		return cancelledResult("interrupted")
	}
	if e.deps.Tools == nil {
		return rejectedResult("tools are not configured")
	}
	if e.screenSharingEnabled != nil && !e.screenSharingEnabled() && screenDependentTools[call.Name] {
		return rejectedResult(`screen sharing is disabled; enable "Let the model see my screen" in Settings → Model before using ` + call.Name)
	}
	tool, ok := e.deps.Tools.Get(call.Name)
	if !ok {
		return rejectedResult(fmt.Sprintf("unknown tool %q", call.Name))
	}
	if call.Name == "act" {
		return e.runAct(ctx, call, scene, valid)
	}
	sideEffect := policy.IsSideEffect(call.Name)

	terminalTool := call.Name == "done" || call.Name == "fail"
	if (sideEffect || terminalTool) && e.clarifyMode != clarification.ModeOff && e.clarifyAnalyzer != nil {
		if terminalTool && e.clarificationWasPrompted() {
			// Clarification was already requested/asked in this user turn.
		} else if clarifyDecision, evaluated := e.assessClarification(ctx, call); evaluated && clarifyDecision.NeedsClarification {
			question := strings.TrimSpace(clarifyDecision.Question)
			if question == "" {
				question = "Could you clarify what you want me to do?"
			}
			if e.clarifyMode == clarification.ModeEnforce {
				e.markClarificationPrompted()
				e.turnMu.Lock()
				e.clarifyBlocks++
				blocks := e.clarifyBlocks
				e.turnMu.Unlock()
				message := "clarification_required: " + question + "; ask the user a concise question and wait for the answer"
				if blocks > 2 {
					message = "clarification_required: clarification was already requested; wait for the user's answer before acting"
				}
				e.emitClarification(call, "required", clarification.Decision{Question: question, Reason: clarifyDecision.Reason})
				result := rejectedResult(message)
				result.Question = question
				return result
			}
			if sideEffect {
				e.emitClarification(call, "shadow", clarifyDecision)
			}
		}
	}

	decision := policy.Decision{Kind: policy.Allow}
	if e.policy != nil {
		decision = e.policy.Evaluate(policy.Request{
			TaskID:     e.sessionID,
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
		fresh, err := e.captureFresh(ctx)
		noWindow := errors.Is(err, desktop.ErrNoAppWindow) && windowlessTools[call.Name]
		if err != nil && !noWindow {
			return failedResult("observe active window: " + err.Error())
		}
		if !noWindow && !e.disableStale && scene != nil && !e.sceneHolds(ctx, call, *scene, fresh) {
			e.refreshModelFrame(ctx)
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
	if decision.Kind == policy.RequireApproval && e.standingGrant(call, target) {
		// The user allowed this kind of action in this application always.
		decision.Kind = policy.Allow
	}
	if decision.Kind == policy.RequireApproval {
		allowed, denyReason, err := e.awaitApproval(ctx, call, call.Input, decision.Reason, target)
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
			fresh, err := e.captureFresh(ctx)
			// Still on the desktop, as when the approval was asked for.
			noWindow := preflight == nil && errors.Is(err, desktop.ErrNoAppWindow)
			if err != nil && !noWindow {
				return failedResult("re-observe after approval: " + err.Error())
			}
			if !e.disableStale && preflight != nil && !e.sceneHolds(ctx, call, *preflight, fresh) {
				e.refreshModelFrame(ctx)
				return rejectedResult("screen changed while waiting for approval; action cancelled; call observe again")
			}
			if !noWindow {
				preflight = &fresh
			}
		}
	}

	if !valid() {
		return cancelledResult("interrupted")
	}
	if sideEffect && e.policy != nil {
		if err := e.policy.WaitForSlot(ctx); err != nil {
			return failedResult("policy wait error: " + err.Error())
		}
	}
	if !valid() {
		return cancelledResult("interrupted")
	}
	env := e.env
	env.UserTurns = e.userTurns.Load()
	env.UserText = e.LastUserText()
	env.SeenElements = e.seenElements
	if isStroke(call.Name, call.Input) {
		env.Scene = scene
	}
	env.ScreenHidden = e.screenSharingEnabled != nil && !e.screenSharingEnabled()
	env.ReportAction = func(report tools.ActionReport) {
		input := append(json.RawMessage(nil), call.Input...)
		if report.Name == "" {
			report.Name = call.Name
		} else {
			// A part of the call, such as a stroke of draw, shown as that action.
			input, _ = json.Marshal(map[string]any{"path": report.Path})
		}
		actionReport := report
		e.emitEvent(session.Event{
			Type:   session.EventAction,
			CallID: call.ID,
			Name:   report.Name,
			Input:  input,
			Action: &actionReport,
		})
	}
	result := tool.Execute(ctx, call, env)
	if sideEffect && e.policy != nil {
		e.policy.RecordAction()
	}
	if !result.OK && strings.Contains(strings.ToLower(result.Error), "stale_target") {
		e.refreshModelFrame(ctx)
	}
	if !result.OK {
		if result.Status == "" {
			result.Status = tools.StatusFailed
		}
		if result.TextMismatch {
			// The model has to see what the field holds instead of the text.
			e.refreshModelFrame(ctx)
		}
		return result
	}
	if result.ObservationID == "" && result.Frame != nil {
		result.ObservationID = result.Frame.ID
	}
	if sideEffect && !e.disableVerifier && e.verifier != nil && preflight != nil {
		after := result.Snapshot
		if after == nil {
			after = e.state.Snapshot()
		}
		if after == nil {
			after = preflight
		}
		effect := expectedEffectFor(call)
		if result.Verdict == nil { // else the tool has better evidence
			verdict := e.verifier.Assess(ctx, verify.Check{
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

func (e *Executor) assessClarification(ctx context.Context, call model.ToolCall) (clarification.Decision, bool) {
	if e == nil || e.clarifyAnalyzer == nil {
		return clarification.Decision{}, false
	}
	e.turnMu.Lock()
	turns := append([]clarification.Turn(nil), e.recentTurns...)
	pending := strings.TrimSpace(e.pendingUserText)
	e.turnMu.Unlock()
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
	if e.state != nil {
		if window, _ := e.state.Observation(); window != nil {
			input.Window = *window
		}
	}
	decision, err := e.clarifyAnalyzer.Assess(ctx, input)
	if err != nil {
		// Fail open: an analyzer outage must not block every desktop action.
		return clarification.Decision{}, false
	}
	return decision, true
}

func (e *Executor) markClarificationPrompted() {
	if e == nil {
		return
	}
	e.turnMu.Lock()
	e.clarificationPrompted = true
	e.turnMu.Unlock()
}

func (e *Executor) clarificationWasPrompted() bool {
	if e == nil {
		return false
	}
	e.turnMu.Lock()
	defer e.turnMu.Unlock()
	return e.clarificationPrompted
}

func (e *Executor) emitClarification(call model.ToolCall, status string, decision clarification.Decision) {
	e.emitEvent(session.Event{
		Type:     session.EventClarification,
		CallID:   call.ID,
		Name:     call.Name,
		Status:   status,
		Question: decision.Question,
		Reason:   decision.Reason,
	})
}

// approvalTarget is the application an approval acts in, and whether a
// standing grant may cover it.
type approvalTarget struct {
	app, title string
	grantable  bool
}

// standingGrant reports whether a saved "always allow" covers call in the
// target application, and records it as an approval_resolved event.
func (e *Executor) standingGrant(call model.ToolCall, target approvalTarget) bool {
	if !target.grantable || strings.TrimSpace(target.app) == "" || e.deps.Grants == nil {
		return false
	}
	grant, ok := e.deps.Grants.Lookup(call.Name, target.app)
	if !ok {
		return false
	}
	allowed := true
	ev := session.Event{
		Type:     session.EventApprovalResolved,
		CallID:   call.ID,
		Name:     call.Name,
		Allowed:  &allowed,
		Reason:   "always allowed",
		App:      grant.App,
		AppTitle: target.title,
		GrantID:  grant.ID,
	}
	e.emitEvent(ev)
	return true
}

func (e *Executor) awaitApproval(ctx context.Context, call model.ToolCall, input json.RawMessage, reason string, target approvalTarget) (bool, string, error) {
	if e.deps.Approver == nil {
		return false, "approval required but no approval handler is configured", nil
	}
	grantable := target.grantable && strings.TrimSpace(target.app) != "" && e.deps.Grants != nil
	pending, err := e.deps.Approver.Prepare(approval.Request{
		TaskID:     e.sessionID,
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
	approvalEvent := session.Event{
		Type:      session.EventApprovalRequest,
		RequestID: pending.RequestID,
		CallID:    call.ID,
		Name:      call.Name,
		Input:     append(json.RawMessage(nil), input...),
		Reason:    reason,
		App:       target.app,
		AppTitle:  target.title,
		Grantable: grantable,
	}
	e.emitEvent(approvalEvent)
	resolved := func(allowed bool, why string, grantID string) {
		ev := session.Event{
			Type:      session.EventApprovalResolved,
			RequestID: pending.RequestID,
			CallID:    call.ID,
			Name:      call.Name,
			Allowed:   &allowed,
			Reason:    why,
			App:       target.app,
			AppTitle:  target.title,
			GrantID:   grantID,
		}
		e.emitEvent(ev)
	}
	waitCtx, cancel := context.WithTimeout(ctx, e.approvalTimeout)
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

func (e *Executor) captureFresh(ctx context.Context) (desktop.ObservationSnapshot, error) {
	if e.deps.Bridge == nil {
		return desktop.ObservationSnapshot{}, errors.New("desktop bridge is not configured")
	}
	capture, err := e.deps.Bridge.Capture(ctx, desktop.CaptureRequest{})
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
	if e.state != nil {
		e.state.RecordObservationWithImage(&window, &frame, &thumbnail, nil, capture.Image)
		if snapshot := e.state.Snapshot(); snapshot != nil {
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

func (e *Executor) refreshModelFrame(ctx context.Context) {
	if e.refreshObservation != nil {
		e.refreshObservation(ctx)
	}
}

// SceneFresh reports whether current still matches the snapshot the model was
// given. Window geometry changes are always stale; screen edits use a small
// thumbnail threshold to ignore capture noise.
func SceneFresh(before, current desktop.ObservationSnapshot) bool {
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

// ToolResultEvent builds the normalized tool_result event for a finished call.
func ToolResultEvent(call model.ToolCall, result tools.ToolResult) session.Event {
	ok := result.OK
	return session.Event{
		Type:          session.EventToolResult,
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
}

// EncodeToolResultJSON returns the compact JSON representation sent to models.
func EncodeToolResultJSON(result tools.ToolResult) string {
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

func (e *Executor) syncLoopGuardTurn() {
	turns := e.userTurns.Load()
	if turns == e.loopTurn {
		return
	}
	e.loopTurn = turns
	e.noChangeBySig = nil
	e.noChangeOrder = nil
}

func (e *Executor) loopGuardReason(call model.ToolCall) string {
	if !policy.IsSideEffect(call.Name) {
		return ""
	}
	count := e.noChangeBySig[actionSignature(call)]
	if count < loopGuardNoChangeLimit {
		return ""
	}
	return fmt.Sprintf(
		"loop guard: repeated %s with identical input produced no visible change %d times; observe the screen and try a different approach or target",
		call.Name,
		count,
	)
}

func (e *Executor) recordActionResult(call model.ToolCall, result tools.ToolResult) {
	if !policy.IsSideEffect(call.Name) || (!result.OK && !result.TextMismatch) {
		return
	}
	signature := actionSignature(call)
	if !ActionHadNoVisibleChange(result) {
		e.clearNoChangeSignature(signature)
		return
	}
	if e.noChangeBySig == nil {
		e.noChangeBySig = make(map[string]int)
	}
	e.noChangeBySig[signature]++
	e.touchNoChangeSignature(signature)
}

func (e *Executor) clearNoChangeSignature(signature string) {
	if e.noChangeBySig != nil {
		delete(e.noChangeBySig, signature)
	}
	for i := 0; i < len(e.noChangeOrder); {
		if e.noChangeOrder[i] == signature {
			e.noChangeOrder = append(e.noChangeOrder[:i], e.noChangeOrder[i+1:]...)
			continue
		}
		i++
	}
}

func (e *Executor) touchNoChangeSignature(signature string) {
	for i, existing := range e.noChangeOrder {
		if existing == signature {
			e.noChangeOrder = append(e.noChangeOrder[:i], e.noChangeOrder[i+1:]...)
			break
		}
	}
	e.noChangeOrder = append(e.noChangeOrder, signature)
	for len(e.noChangeOrder) > loopGuardHistoryLimit {
		oldest := e.noChangeOrder[0]
		e.noChangeOrder = e.noChangeOrder[1:]
		delete(e.noChangeBySig, oldest)
	}
}

func ActionHadNoVisibleChange(result tools.ToolResult) bool {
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

func (e *Executor) emitEvent(ev session.Event) {
	if e.emit != nil {
		e.emit(ev)
	}
}

func CancelledResult(reason string) tools.ToolResult {
	return tools.ToolResult{OK: false, Status: tools.StatusCancelled, Error: "cancelled: " + reason}
}

func cancelledResult(reason string) tools.ToolResult { return CancelledResult(reason) }

func rejectedResult(reason string) tools.ToolResult {
	return tools.ToolResult{OK: false, Status: tools.StatusRejected, Error: reason}
}

func failedResult(reason string) tools.ToolResult {
	return tools.ToolResult{OK: false, Status: tools.StatusFailed, Error: reason}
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

// NormalizeToolInput unwraps provider quirks (double-encoded JSON, fenced or
// prose-wrapped objects) before schema validation.
func NormalizeToolInput(raw json.RawMessage) json.RawMessage {
	return normalizeToolInputDepth(raw, 0)
}

func normalizeToolInputDepth(raw json.RawMessage, depth int) json.RawMessage {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return json.RawMessage(`{}`)
	}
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
