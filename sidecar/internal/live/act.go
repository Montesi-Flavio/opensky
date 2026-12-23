package live

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

type actStep struct {
	Tool  string          `json:"tool"`
	Input json.RawMessage `json:"input"`
}

type actInput struct {
	Steps []actStep `json:"steps"`
}

var actAllowedTools = map[string]bool{
	"click":           true,
	"type":            true,
	"press":           true,
	"scroll":          true,
	"drag":            true,
	"draw":            true,
	"open_url":        true,
	"open_app":        true,
	"focus_window":    true,
	"list_windows":    true,
	"observe":         true,
	"observe_region":  true,
	"wait_for_change": true,
}

// isActStepOf reports whether callID is the id runAct gives a step of actID.
// Steps have no tool result of their own.
func isActStepOf(callID, actID string) bool {
	step, ok := strings.CutPrefix(callID, actID+"-")
	if !ok || actID == "" {
		return false
	}
	_, err := strconv.Atoi(step)
	return err == nil
}

func (b *ToolBridge) runAct(ctx context.Context, call model.ToolCall, scene *desktop.ObservationSnapshot, generation uint64) tools.ToolResult {
	if b == nil || b.deps.Tools == nil {
		return rejectedResult("tools are not configured")
	}
	var in actInput
	if err := json.Unmarshal(call.Input, &in); err != nil {
		return rejectedResult("invalid act input: " + err.Error())
	}
	if len(in.Steps) == 0 {
		return rejectedResult("act requires at least one step")
	}
	if len(in.Steps) > 8 {
		return rejectedResult("act accepts at most 8 steps")
	}
	steps := make([]tools.StepResult, 0, len(in.Steps))
	var last tools.ToolResult
	for i, step := range in.Steps {
		if err := ctx.Err(); err != nil {
			return cancelledResult(err.Error())
		}
		if !b.disableFencing && generation != b.generation.Load() {
			return cancelledResult("interrupted")
		}
		toolName := strings.TrimSpace(step.Tool)
		if !actAllowedTools[toolName] {
			res := rejectedResult(fmt.Sprintf("step %d: tool %q is not allowed in act", i+1, toolName))
			res.Steps = append(steps, tools.StepResult{Tool: toolName, OK: false, Status: res.Status, Error: res.Error})
			return res
		}
		input := step.Input
		if len(input) == 0 || string(input) == "null" {
			input = json.RawMessage(`{}`)
		}
		sub := model.ToolCall{
			ID:    fmt.Sprintf("%s-%d", call.ID, i+1),
			Name:  toolName,
			Input: input,
		}
		if err := b.validateCall(sub); err != nil {
			res := rejectedResult(fmt.Sprintf("step %d (%s): %v", i+1, toolName, err))
			res.Steps = append(steps, tools.StepResult{Tool: toolName, OK: false, Status: res.Status, Error: res.Error})
			return res
		}
		stepScene := scene
		if i > 0 && b.state != nil {
			stepScene = b.state.Snapshot()
			_, b.sceneElements = b.state.Elements()
		}
		if stepScene == nil {
			stepScene = b.sceneSnapshot()
		}
		res := b.runCall(ctx, sub, stepScene, generation)
		if res.ObservationID == "" && res.Frame != nil {
			res.ObservationID = res.Frame.ID
		}
		steps = append(steps, tools.StepResult{
			Tool:          toolName,
			OK:            res.OK,
			Status:        res.Status,
			Text:          res.Text,
			Error:         res.Error,
			ObservationID: res.ObservationID,
			Verdict:       res.Verdict,
		})
		if !res.OK {
			res.Steps = steps
			if res.Error == "" {
				res.Error = fmt.Sprintf("step %d (%s) failed", i+1, toolName)
			} else {
				res.Error = fmt.Sprintf("step %d (%s): %s", i+1, toolName, res.Error)
			}
			if res.Status == "" {
				res.Status = tools.StatusFailed
			}
			return res
		}
		last = res
	}
	last.Steps = steps
	last.OK = true
	if last.Status == "" {
		last.Status = tools.StatusExecuted
	}
	prefix := fmt.Sprintf("Executed %d steps in one act call. ", len(steps))
	if last.Text != "" {
		last.Text = prefix + last.Text
	} else {
		last.Text = prefix
	}
	return last
}
