package policy

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Mode string

const (
	ModeDryRun Mode = "dry-run"
	ModeReview Mode = "review"
	ModeAuto   Mode = "auto"
)

func ParseMode(value string) (Mode, error) {
	normalized := strings.ToLower(strings.TrimSpace(value))
	switch Mode(normalized) {
	case ModeDryRun, ModeReview, ModeAuto:
		return Mode(normalized), nil
	default:
		return "", fmt.Errorf("unknown policy mode %q (want %q, %q, or %q)", value, ModeDryRun, ModeReview, ModeAuto)
	}
}

type Config struct {
	Mode              Mode
	MaxActions        int
	MinActionInterval time.Duration
}

type Request struct {
	TaskID     string
	ToolName   string
	Input      json.RawMessage
	Idempotent bool
}

type DecisionKind string

const (
	Allow           DecisionKind = "allow"
	RequireApproval DecisionKind = "require_approval"
	Deny            DecisionKind = "deny"
)

type Decision struct {
	Kind       DecisionKind
	Reason     string
	SideEffect bool
}

type Engine struct {
	mu          sync.Mutex
	mode        Mode
	maxActions  int
	minInterval time.Duration
	actions     int
	lastAction  time.Time
}

func New(cfg Config) *Engine {
	mode := cfg.Mode
	if mode == "" {
		mode = ModeReview
	}
	return &Engine{
		mode:        mode,
		maxActions:  cfg.MaxActions,
		minInterval: cfg.MinActionInterval,
	}
}

func (e *Engine) Mode() Mode {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.mode
}

// IsSideEffect classifies tools conservatively: only explicitly read-only tools
// return false. Unknown tools default to side-effect so review mode protects them.
func IsSideEffect(toolName string) bool {
	switch toolName {
	case "observe", "observe_region", "wait_for_change", "mark", "plan", "done", "fail", "ask_user":
		return false
	default:
		return true
	}
}

func (e *Engine) Evaluate(req Request) Decision {
	sideEffect := IsSideEffect(req.ToolName)
	if !sideEffect {
		return Decision{Kind: Allow, SideEffect: false}
	}

	e.mu.Lock()
	mode := e.mode
	actions := e.actions
	maxActions := e.maxActions
	e.mu.Unlock()

	if mode == ModeDryRun {
		return Decision{
			Kind:       Deny,
			Reason:     "dry-run: side-effect actions are disabled",
			SideEffect: true,
		}
	}
	if maxActions > 0 && actions >= maxActions {
		return Decision{
			Kind:       Deny,
			Reason:     fmt.Sprintf("action limit reached (%d)", maxActions),
			SideEffect: true,
		}
	}

	sensitive := sensitiveReason(req.ToolName, req.Input)
	switch mode {
	case ModeAuto:
		if sensitive != "" {
			return Decision{Kind: RequireApproval, Reason: sensitive, SideEffect: true}
		}
		return Decision{Kind: Allow, SideEffect: true}
	case ModeReview:
		if sensitive != "" {
			return Decision{Kind: RequireApproval, Reason: sensitive, SideEffect: true}
		}
		return Decision{
			Kind:       RequireApproval,
			Reason:     "review mode: confirm side-effect action",
			SideEffect: true,
		}
	default:
		return Decision{Kind: Deny, Reason: "unknown policy mode", SideEffect: true}
	}
}

// WaitForSlot waits until the minimum interval since the last executed side
// effect action has elapsed, respecting context cancellation.
func (e *Engine) WaitForSlot(ctx context.Context) error {
	if ctx == nil {
		ctx = context.Background()
	}
	e.mu.Lock()
	last := e.lastAction
	interval := e.minInterval
	e.mu.Unlock()

	if interval <= 0 || last.IsZero() {
		return ctx.Err()
	}
	delay := interval - time.Since(last)
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

// RecordAction records an executed side-effect action attempt.
func (e *Engine) RecordAction() {
	e.mu.Lock()
	e.actions++
	e.lastAction = time.Now()
	e.mu.Unlock()
}

func (e *Engine) Actions() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.actions
}

func sensitiveReason(toolName string, input json.RawMessage) string {
	if toolName != "press" || len(input) == 0 {
		return ""
	}
	var parsed struct {
		Keys []string `json:"keys"`
	}
	if err := json.Unmarshal(input, &parsed); err != nil {
		return ""
	}
	pressed := make(map[string]bool, len(parsed.Keys))
	for _, key := range parsed.Keys {
		normalized := strings.ToLower(strings.TrimSpace(key))
		switch normalized {
		case "control":
			normalized = "ctrl"
		case "escape":
			normalized = "esc"
		case "return":
			normalized = "enter"
		}
		if normalized != "" {
			pressed[normalized] = true
		}
	}
	switch {
	case pressed["win"] || pressed["lwin"] || pressed["rwin"]:
		return "sensitive action: Win key requires confirmation"
	case pressed["alt"] && pressed["f4"]:
		return "sensitive action: Alt+F4 requires confirmation"
	case pressed["ctrl"] && pressed["shift"] && pressed["esc"]:
		return "sensitive action: Ctrl+Shift+Esc requires confirmation"
	default:
		return ""
	}
}
