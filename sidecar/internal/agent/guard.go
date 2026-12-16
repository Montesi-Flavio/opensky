package agent

import (
	"encoding/json"
	"fmt"
	"math"
	"strings"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

const (
	DefaultNoChangeThreshold    = 4
	DefaultRepeatCallThreshold  = 4
	DefaultRepeatClickThreshold = 4
)

type GuardConfig struct {
	NoChangeThreshold    int
	RepeatCallThreshold  int
	RepeatClickThreshold int
}

func DefaultGuardConfig() GuardConfig {
	return GuardConfig{
		NoChangeThreshold:    DefaultNoChangeThreshold,
		RepeatCallThreshold:  DefaultRepeatCallThreshold,
		RepeatClickThreshold: DefaultRepeatClickThreshold,
	}
}

func normalizeGuardConfig(cfg GuardConfig) GuardConfig {
	defaults := DefaultGuardConfig()
	if cfg.NoChangeThreshold <= 0 {
		cfg.NoChangeThreshold = defaults.NoChangeThreshold
	}
	if cfg.RepeatCallThreshold <= 0 {
		cfg.RepeatCallThreshold = defaults.RepeatCallThreshold
	}
	if cfg.RepeatClickThreshold <= 0 {
		cfg.RepeatClickThreshold = defaults.RepeatClickThreshold
	}
	return cfg
}

type guardSignal struct {
	Reason      string
	Message     string
	Recoverable bool
}

type runGuard struct {
	cfg GuardConfig

	lastSignature string
	repeatCount   int

	clickValid bool
	clickX     int
	clickY     int
	clickCount int

	noChangeCount int
}

func newRunGuard(cfg GuardConfig) *runGuard {
	return &runGuard{cfg: normalizeGuardConfig(cfg)}
}

func (g *runGuard) checkBeforeCall(call model.ToolCall) *guardSignal {
	if call.Name == "click" {
		if x, y, ok := parseClickCoordinates(call.Input); ok {
			if g.clickValid && g.clickX == x && g.clickY == y {
				g.clickCount++
			} else {
				g.clickValid = true
				g.clickX = x
				g.clickY = y
				g.clickCount = 1
			}
			if g.clickCount >= g.cfg.RepeatClickThreshold {
				return &guardSignal{
					Reason:  "repeated_click",
					Message: fmt.Sprintf("clicked the same coordinates (%d, %d) %d times", x, y, g.clickCount),
				}
			}
		}
	} else if policy.IsSideEffect(call.Name) {
		g.clickValid = false
		g.clickCount = 0
	}

	signature := toolCallSignature(call)
	if signature == g.lastSignature {
		g.repeatCount++
	} else {
		g.lastSignature = signature
		g.repeatCount = 1
	}
	// Waiting is a single long-poll operation, not a repeated side-effect loop.
	// Long builds and downloads can legitimately need several waiting turns, and
	// the task timeout and optional iteration limit still bound the run.
	if call.Name != "wait_for_change" && g.repeatCount >= g.cfg.RepeatCallThreshold {
		return &guardSignal{
			Reason:  "repeated_call",
			Message: fmt.Sprintf("repeated tool call %q %d times", call.Name, g.repeatCount),
		}
	}
	return nil
}

func (g *runGuard) recordOutcome(call model.ToolCall, result tools.ToolResult) *guardSignal {
	if result.Changed == nil {
		return nil
	}
	changed := *result.Changed
	if policy.IsSideEffect(call.Name) {
		if changed {
			g.noChangeCount = 0
			return nil
		}
		g.noChangeCount++
		if g.noChangeCount >= g.cfg.NoChangeThreshold {
			count := g.noChangeCount
			g.noChangeCount = 0
			return &guardSignal{
				Reason:      "no_change",
				Message:     fmt.Sprintf("no visible change after %d side-effect actions", count),
				Recoverable: true,
			}
		}
		return nil
	}
	if changed {
		g.noChangeCount = 0
	}
	return nil
}

func toolCallSignature(call model.ToolCall) string {
	return call.Name + "\x00" + canonicalJSON(call.Input)
}

func canonicalJSON(raw json.RawMessage) string {
	if len(raw) == 0 {
		return "{}"
	}
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return strings.TrimSpace(string(raw))
	}
	normalized, err := json.Marshal(value)
	if err != nil {
		return strings.TrimSpace(string(raw))
	}
	return string(normalized)
}

func parseClickCoordinates(raw json.RawMessage) (int, int, bool) {
	var input struct {
		X *float64 `json:"x"`
		Y *float64 `json:"y"`
	}
	if err := json.Unmarshal(raw, &input); err != nil || input.X == nil || input.Y == nil {
		return 0, 0, false
	}
	if math.IsNaN(*input.X) || math.IsInf(*input.X, 0) || math.IsNaN(*input.Y) || math.IsInf(*input.Y, 0) {
		return 0, 0, false
	}
	return int(math.Round(*input.X)), int(math.Round(*input.Y)), true
}
