package agent

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type eventEmitter func(Event) error

type Loop struct {
	model    model.Model
	registry *tools.Registry
	env      tools.ToolEnv
	journal  store.Journal
	maxSteps int
	policy   *policy.Engine
	approver ApprovalBroker
	guard    GuardConfig
	context  ContextConfig
}

type LoopOption func(*Loop)

func WithPolicy(engine *policy.Engine, broker ApprovalBroker) LoopOption {
	return func(l *Loop) {
		l.policy = engine
		l.approver = broker
	}
}

func WithGuard(cfg GuardConfig) LoopOption {
	return func(l *Loop) {
		l.guard = normalizeGuardConfig(cfg)
	}
}

func WithContext(cfg ContextConfig) LoopOption {
	return func(l *Loop) {
		l.context = normalizeContextConfig(cfg)
	}
}

func NewLoop(m model.Model, registry *tools.Registry, env tools.ToolEnv, journal store.Journal, maxSteps int, opts ...LoopOption) *Loop {
	// maxSteps <= 0 means unlimited. Task timeout, policy limits and loop guards
	// still bound the run.
	if maxSteps < 0 {
		maxSteps = 0
	}
	loop := &Loop{
		model:    m,
		registry: registry,
		env:      env,
		journal:  journal,
		maxSteps: maxSteps,
		guard:    normalizeGuardConfig(GuardConfig{}),
		context:  normalizeContextConfig(ContextConfig{}),
	}
	for _, opt := range opts {
		if opt != nil {
			opt(loop)
		}
	}
	return loop
}

func (l *Loop) Run(ctx context.Context, task Task, sink EventSink) RunResult {
	if ctx == nil {
		ctx = context.Background()
	}
	result := RunResult{TaskID: task.ID, DryRun: task.DryRun}
	plannedCount := 0

	emit := func(ev Event) error {
		ev.TaskID = task.ID
		if task.DryRun {
			ev.DryRun = true
		}
		if ev.Timestamp == "" {
			ev.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
		}
		if l.journal != nil {
			if err := l.journal.Append(ev); err != nil {
				return err
			}
		}
		if sink != nil {
			return sink(ev)
		}
		return nil
	}

	messages := []model.Message{
		model.TextMessage(model.RoleSystem, computerUseSystemPrompt),
		model.TextMessage(model.RoleUser, task.Text),
	}
	guard := newRunGuard(l.guard)

	if err := emit(Event{Type: EventState, State: StatePlanning}); err != nil {
		result.FinishReason = FinishError
		result.Error = "event emission failed: " + err.Error()
		return result
	}

	for iteration := 0; l.maxSteps <= 0 || iteration < l.maxSteps; iteration++ {
		if ctx.Err() != nil {
			return l.finishContext(ctx, emit, result)
		}
		if iteration > 0 {
			if err := emit(Event{Type: EventState, State: StatePlanning}); err != nil {
				result.FinishReason = FinishError
				result.Error = "event emission failed: " + err.Error()
				return result
			}
		}

		if l.model == nil {
			return l.finish(emit, result, StateError, FinishError, "", "model is not configured")
		}

		result.Iterations++
		if projected, compacted, droppedMessages, estimatedTokens := projectContext(messages, l.context); compacted {
			messages = projected
			if err := emit(Event{
				Type:            EventContextCompacted,
				DroppedMessages: droppedMessages,
				EstimatedTokens: estimatedTokens,
			}); err != nil {
				result.FinishReason = FinishError
				result.Error = "event emission failed: " + err.Error()
				return result
			}
		}
		req := model.ModelRequest{
			Messages: cloneMessages(messages),
			Tools:    l.registry.Definitions(),
		}
		resp, err := l.model.Stream(ctx, req, func(model.ModelEvent) error {
			return ctx.Err()
		})
		if err != nil {
			if ctx.Err() != nil {
				return l.finishContext(ctx, emit, result)
			}
			return l.finish(emit, result, StateError, FinishError, "", "model error: "+err.Error())
		}
		if ctx.Err() != nil {
			return l.finishContext(ctx, emit, result)
		}

		assistantParts := make([]model.ContentPart, 0, len(resp.ToolCalls)+1)
		if resp.Text != "" {
			assistantParts = append(assistantParts, model.ContentPart{Type: "text", Text: resp.Text})
		}
		for _, call := range resp.ToolCalls {
			assistantParts = append(assistantParts, model.ContentPart{
				Type:       "tool_call",
				ToolCallID: call.ID,
				Name:       call.Name,
				Input:      call.Input,
			})
		}
		if len(assistantParts) > 0 {
			messages = append(messages, model.Message{Role: model.RoleAssistant, Parts: assistantParts})
		}

		if len(resp.ToolCalls) == 0 {
			// A reply without tool calls ends the run, but one the provider cut
			// off or refused is not a finished task.
			switch resp.FinishReason {
			case "length", "content_filter", "refusal", "model_context_window_exceeded":
				return l.finish(emit, result, StateError, FinishError, resp.Text, "model reply ended early (finish reason: "+resp.FinishReason+")")
			}
			if task.DryRun {
				return l.finish(emit, result, StateDone, FinishDone, dryRunSummary(plannedCount), "")
			}
			return l.finish(emit, result, StateDone, FinishDone, resp.Text, "")
		}

		toolMessages := make([]model.Message, 0, len(resp.ToolCalls))
		var latestFrame *desktop.Frame
		var recoveryHint string
		executingStateEmitted := false

		for _, call := range resp.ToolCalls {
			if ctx.Err() != nil {
				return l.finishContext(ctx, emit, result)
			}

			input := call.Input
			if len(input) == 0 {
				input = json.RawMessage(`{}`)
			}
			var tool tools.Tool
			toolExists := false
			if l.registry != nil {
				tool, toolExists = l.registry.Get(call.Name)
			}
			planSideEffect := task.DryRun && toolExists && policy.IsSideEffect(call.Name)
			if err := emit(Event{
				Type:       EventToolCall,
				ToolCallID: call.ID,
				Name:       call.Name,
				Input:      input,
				Planned:    planSideEffect,
			}); err != nil {
				result.FinishReason = FinishError
				result.Error = "event emission failed: " + err.Error()
				return result
			}
			if !task.DryRun {
				if signal := guard.checkBeforeCall(call); signal != nil {
					return l.finishGuard(emit, result, signal)
				}
			}

			var (
				toolResult    tools.ToolResult
				blocked       bool
				blockedResult tools.ToolResult
				sideEffect    bool
			)

			if planSideEffect {
				sideEffect = true
				plannedCount++
				result.PlannedCount = plannedCount
				toolResult = tools.ToolResult{
					OK:   true,
					Text: describePlannedCall(call.Name, input),
				}
			} else if toolExists && l.policy != nil {
				decision := l.policy.Evaluate(policy.Request{
					TaskID:     task.ID,
					ToolName:   call.Name,
					Input:      input,
					Idempotent: tool.Idempotent(),
				})
				sideEffect = decision.SideEffect
				switch decision.Kind {
				case policy.RequireApproval:
					allowed, denyReason, approvalErr := l.awaitApproval(ctx, emit, task, call, input, decision.Reason)
					if approvalErr != nil {
						if ctx.Err() != nil {
							return l.finishContext(ctx, emit, result)
						}
						return l.finish(emit, result, StateError, FinishError, "", "approval error: "+approvalErr.Error())
					}
					if !allowed {
						reason := denyReason
						if reason == "" {
							reason = "user denied the action"
						}
						blocked = true
						blockedResult = tools.ToolResult{OK: false, Error: "approval denied: " + reason}
					}
				case policy.Deny:
					reason := decision.Reason
					if reason == "" {
						reason = "action denied"
					}
					blocked = true
					blockedResult = tools.ToolResult{OK: false, Error: "policy denied: " + reason}
				}
			}

			if blocked {
				toolResult = blockedResult
			} else if !planSideEffect {
				if sideEffect && l.policy != nil {
					if err := l.policy.WaitForSlot(ctx); err != nil {
						if ctx.Err() != nil {
							return l.finishContext(ctx, emit, result)
						}
						return l.finish(emit, result, StateError, FinishError, "", "policy wait error: "+err.Error())
					}
				}
				if !executingStateEmitted {
					if err := emit(Event{Type: EventState, State: StateExecuting}); err != nil {
						result.FinishReason = FinishError
						result.Error = "event emission failed: " + err.Error()
						return result
					}
					executingStateEmitted = true
				}
				toolResult = l.executeTool(ctx, call)
				if sideEffect && l.policy != nil {
					l.policy.RecordAction()
				}
			}

			if toolResult.Frame != nil {
				frame := toolResult.Frame
				latestFrame = frame
				if err := emit(Event{
					Type:     EventFrame,
					FrameID:  frame.ID,
					WindowID: frame.WindowID,
					Path:     frame.Path,
					MimeType: frame.MimeType,
					Width:    frame.Width,
					Height:   frame.Height,
					Scale:    frame.Scale,
					Hash:     frame.Hash,
				}); err != nil {
					result.FinishReason = FinishError
					result.Error = "event emission failed: " + err.Error()
					return result
				}
			}

			ok := toolResult.OK
			if err := emit(Event{
				Type:       EventToolResult,
				ToolCallID: call.ID,
				Name:       call.Name,
				OK:         &ok,
				Text:       toolResult.Text,
				Error:      toolResult.Error,
				Planned:    planSideEffect,
			}); err != nil {
				result.FinishReason = FinishError
				result.Error = "event emission failed: " + err.Error()
				return result
			}
			if toolResult.PlanItems != nil {
				items := append([]string(nil), toolResult.PlanItems...)
				if err := emit(Event{Type: EventPlanUpdated, Items: items}); err != nil {
					result.FinishReason = FinishError
					result.Error = "event emission failed: " + err.Error()
					return result
				}
			}
			if toolResult.Mark != nil {
				mark := toolResult.Mark
				// X and Y are pointers so a mark on the top or left edge
				// (coordinate 0) is still written to the event.
				x, y := mark.X, mark.Y
				if err := emit(Event{
					Type:    EventMark,
					FrameID: mark.FrameID,
					X:       &x,
					Y:       &y,
					Label:   mark.Label,
				}); err != nil {
					result.FinishReason = FinishError
					result.Error = "event emission failed: " + err.Error()
					return result
				}
			}
			if !task.DryRun {
				if signal := guard.recordOutcome(call, toolResult); signal != nil {
					if !signal.Recoverable {
						return l.finishGuard(emit, result, signal)
					}
					if err := emit(Event{Type: EventGuard, Reason: signal.Reason, Text: signal.Message}); err != nil {
						result.FinishReason = FinishError
						result.Error = "event emission failed: " + err.Error()
						return result
					}
					recoveryHint = noChangeRecoveryHint
				}
			}

			if toolResult.Terminal {
				if task.DryRun && FinishReason(toolResult.FinishReason) != FinishFailed && toolResult.OK {
					return l.finish(emit, result, StateDone, FinishDone, dryRunSummary(plannedCount), "")
				}
				if FinishReason(toolResult.FinishReason) == FinishFailed {
					errText := toolResult.Error
					if errText == "" {
						errText = "task failed"
					}
					return l.finish(emit, result, StateError, FinishFailed, "", errText)
				}
				if toolResult.OK {
					return l.finish(emit, result, StateDone, FinishDone, toolResult.Summary, "")
				}
				errText := toolResult.Error
				if errText == "" {
					errText = "terminal tool failed"
				}
				return l.finish(emit, result, StateError, FinishError, "", errText)
			}

			output := toolResult.Text
			if !toolResult.OK {
				if toolResult.Error != "" {
					output = "error: " + toolResult.Error
				} else {
					output = "error"
				}
			}
			toolMessages = append(toolMessages, model.ToolResultMessage(call.ID, call.Name, output, toolResult.OK))
		}
		messages = append(messages, toolMessages...)
		if latestFrame != nil {
			demoteOldImages(messages)
			messages = append(messages, observationMessage(latestFrame))
		}
		if recoveryHint != "" {
			messages = append(messages, model.TextMessage(model.RoleUser, recoveryHint))
		}
	}

	if task.DryRun {
		return l.finish(emit, result, StateDone, FinishDone, dryRunSummary(plannedCount), "")
	}
	return l.finish(emit, result, StateError, FinishMaxSteps, "", "max steps reached")
}

func dryRunSummary(planned int) string {
	if planned == 1 {
		return "Planned 1 step. Nothing was clicked or typed."
	}
	return fmt.Sprintf("Planned %d steps. Nothing was clicked or typed.", planned)
}

func describePlannedCall(name string, input json.RawMessage) string {
	var parsed map[string]any
	_ = json.Unmarshal(input, &parsed)
	number := func(key string) (float64, bool) {
		value, ok := parsed[key]
		if !ok {
			return 0, false
		}
		number, ok := value.(float64)
		return number, ok
	}
	textOf := func(key string) string {
		value, _ := parsed[key].(string)
		return value
	}
	switch name {
	case "click":
		if x, ok := number("x"); ok {
			if y, yok := number("y"); yok {
				return fmt.Sprintf("Dry run: would click at (%.0f, %.0f). Nothing was executed.", x, y)
			}
		}
	case "scroll":
		if x, ok := number("x"); ok {
			if y, yok := number("y"); yok {
				return fmt.Sprintf("Dry run: would scroll at (%.0f, %.0f). Nothing was executed.", x, y)
			}
		}
	case "drag":
		if x, ok := number("from_x"); ok {
			if y, yok := number("from_y"); yok {
				if tx, tok := number("to_x"); tok {
					if ty, tyok := number("to_y"); tyok {
						return fmt.Sprintf("Dry run: would drag from (%.0f, %.0f) to (%.0f, %.0f). Nothing was executed.", x, y, tx, ty)
					}
				}
			}
		}
	case "type":
		if text := textOf("text"); text != "" {
			return fmt.Sprintf("Dry run: would type %q. Nothing was executed.", text)
		}
	case "press":
		if keys, ok := parsed["keys"].([]any); ok {
			parts := make([]string, 0, len(keys))
			for _, key := range keys {
				if text, ok := key.(string); ok {
					parts = append(parts, text)
				}
			}
			if len(parts) > 0 {
				return fmt.Sprintf("Dry run: would press %s. Nothing was executed.", strings.Join(parts, "+"))
			}
		}
	case "open_url":
		if url := textOf("url"); url != "" {
			return fmt.Sprintf("Dry run: would open %s. Nothing was executed.", url)
		}
	case "open_app":
		if path := textOf("path"); path != "" {
			return fmt.Sprintf("Dry run: would open %s. Nothing was executed.", path)
		}
	}
	return fmt.Sprintf("Dry run: would run %s. Nothing was executed.", name)
}

func (l *Loop) awaitApproval(
	ctx context.Context,
	emit eventEmitter,
	task Task,
	call model.ToolCall,
	input json.RawMessage,
	reason string,
) (allowed bool, denyReason string, err error) {
	if l.approver == nil {
		return false, "approval required but no approval handler is configured", nil
	}
	pending, err := l.approver.Prepare(ApprovalRequest{
		TaskID:     task.ID,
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
	if pending.Wait == nil {
		cancelPending()
		return false, "", errors.New("approval pending request has no wait function")
	}

	if err := emit(Event{
		Type:       EventApprovalRequest,
		RequestID:  pending.RequestID,
		ToolCallID: call.ID,
		Name:       call.Name,
		Input:      input,
		Reason:     reason,
	}); err != nil {
		cancelPending()
		return false, "", err
	}
	if err := emit(Event{Type: EventState, State: StateReviewing}); err != nil {
		cancelPending()
		return false, "", err
	}

	decision, waitErr := pending.Wait(ctx)
	if waitErr != nil {
		if ctx.Err() != nil || errors.Is(waitErr, context.Canceled) || errors.Is(waitErr, context.DeadlineExceeded) {
			denied := false
			_ = emit(Event{
				Type:      EventApprovalResolved,
				RequestID: pending.RequestID,
				Allowed:   &denied,
				Reason:    waitErr.Error(),
			})
		}
		return false, "", waitErr
	}

	allow := decision.Allowed
	if err := emit(Event{
		Type:      EventApprovalResolved,
		RequestID: pending.RequestID,
		Allowed:   &allow,
		Reason:    decision.Reason,
	}); err != nil {
		return false, "", err
	}
	if !allow {
		return false, decision.Reason, nil
	}
	return true, "", nil
}

func (l *Loop) finishContext(ctx context.Context, emit eventEmitter, result RunResult) RunResult {
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return l.finish(emit, result, StateError, FinishTimeout, "", "task timed out")
	}
	return l.finish(emit, result, StateStopped, FinishStopped, "", "")
}

func (l *Loop) finishGuard(emit eventEmitter, result RunResult, signal *guardSignal) RunResult {
	if err := emit(Event{
		Type:   EventGuard,
		Reason: signal.Reason,
		Text:   signal.Message,
	}); err != nil {
		result.FinishReason = FinishError
		result.Error = "event emission failed: " + err.Error()
		return result
	}
	return l.finish(emit, result, StateError, FinishGuard, "", signal.Message)
}

func (l *Loop) executeTool(ctx context.Context, call model.ToolCall) (result tools.ToolResult) {
	if err := ctx.Err(); err != nil {
		return tools.ToolResult{OK: false, Error: err.Error()}
	}
	if l.registry == nil {
		return tools.ToolResult{OK: false, Error: fmt.Sprintf("unknown tool %q", call.Name)}
	}
	tool, ok := l.registry.Get(call.Name)
	if !ok {
		return tools.ToolResult{OK: false, Error: fmt.Sprintf("unknown tool %q", call.Name)}
	}

	defer func() {
		if recovered := recover(); recovered != nil {
			result = tools.ToolResult{
				OK:    false,
				Error: fmt.Sprintf("tool %q panicked: %v", call.Name, recovered),
			}
		}
	}()

	return tool.Execute(ctx, call, l.env)
}

func (l *Loop) finish(emit eventEmitter, result RunResult, state State, reason FinishReason, summary, errText string) RunResult {
	result.FinishReason = reason
	result.Summary = summary
	result.Error = errText

	if err := emit(Event{Type: EventState, State: state}); err != nil {
		if result.Error == "" {
			result.Error = "event emission failed: " + err.Error()
		}
		return result
	}
	if err := emit(Event{
		Type:         EventRunEnd,
		FinishReason: reason,
		Iterations:   result.Iterations,
		Summary:      summary,
		Error:        errText,
		PlannedCount: result.PlannedCount,
	}); err != nil {
		if result.Error == "" {
			result.Error = "event emission failed: " + err.Error()
		}
	}
	return result
}
