package agent

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/icodehq/icode-dive/internal/desktop"
	"github.com/icodehq/icode-dive/internal/model"
	"github.com/icodehq/icode-dive/internal/store"
	"github.com/icodehq/icode-dive/internal/tools"
)

type eventEmitter func(Event) error

type Loop struct {
	model    model.Model
	registry *tools.Registry
	env      tools.ToolEnv
	journal  store.Journal
	maxSteps int
}

func NewLoop(m model.Model, registry *tools.Registry, env tools.ToolEnv, journal store.Journal, maxSteps int) *Loop {
	if maxSteps <= 0 {
		maxSteps = 8
	}
	return &Loop{
		model:    m,
		registry: registry,
		env:      env,
		journal:  journal,
		maxSteps: maxSteps,
	}
}

func (l *Loop) Run(ctx context.Context, task Task, sink EventSink) RunResult {
	if ctx == nil {
		ctx = context.Background()
	}
	result := RunResult{TaskID: task.ID}

	emit := func(ev Event) error {
		ev.TaskID = task.ID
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

	messages := []model.Message{model.TextMessage(model.RoleUser, task.Text)}

	if err := emit(Event{Type: EventState, State: StatePlanning}); err != nil {
		result.FinishReason = FinishError
		result.Error = "event emission failed: " + err.Error()
		return result
	}

	for iteration := 0; iteration < l.maxSteps; iteration++ {
		if err := ctx.Err(); err != nil {
			return l.finish(emit, result, StateStopped, FinishStopped, "", "")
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
		req := model.ModelRequest{
			Messages: cloneMessages(messages),
			Tools:    l.registry.Definitions(),
		}
		resp, err := l.model.Stream(ctx, req, func(model.ModelEvent) error {
			return ctx.Err()
		})
		if err != nil {
			if ctx.Err() != nil {
				return l.finish(emit, result, StateStopped, FinishStopped, "", "")
			}
			return l.finish(emit, result, StateError, FinishError, "", "model error: "+err.Error())
		}
		if ctx.Err() != nil {
			return l.finish(emit, result, StateStopped, FinishStopped, "", "")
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
			return l.finish(emit, result, StateDone, FinishDone, resp.Text, "")
		}

		toolMessages := make([]model.Message, 0, len(resp.ToolCalls))
		var latestFrame *desktop.Frame
		for i, call := range resp.ToolCalls {
			if err := ctx.Err(); err != nil {
				return l.finish(emit, result, StateStopped, FinishStopped, "", "")
			}

			input := call.Input
			if len(input) == 0 {
				input = json.RawMessage(`{}`)
			}
			if err := emit(Event{
				Type:       EventToolCall,
				ToolCallID: call.ID,
				Name:       call.Name,
				Input:      input,
			}); err != nil {
				result.FinishReason = FinishError
				result.Error = "event emission failed: " + err.Error()
				return result
			}
			if i == 0 {
				if err := emit(Event{Type: EventState, State: StateExecuting}); err != nil {
					result.FinishReason = FinishError
					result.Error = "event emission failed: " + err.Error()
					return result
				}
			}

			toolResult := l.executeTool(ctx, call)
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
			}); err != nil {
				result.FinishReason = FinishError
				result.Error = "event emission failed: " + err.Error()
				return result
			}

			if toolResult.Terminal {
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
	}

	return l.finish(emit, result, StateError, FinishMaxSteps, "", "max steps reached")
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
	}); err != nil {
		if result.Error == "" {
			result.Error = "event emission failed: " + err.Error()
		}
	}
	return result
}
