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
	SkipRiskClass     bool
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
	Risk       RiskClass
	// Grantable marks an ordinary review approval that a standing "always
	// allow" for the tool in the target application may answer. Sensitive and
	// destructive approvals are never grantable.
	Grantable bool
}

// Grantable reports whether a standing grant may ever cover toolName: actions
// inside the target window. open_app and open_url act outside it, on whatever
// they open, so they always ask.
func Grantable(toolName string) bool {
	switch toolName {
	case "open_app", "open_url":
		return false
	default:
		return IsSideEffect(toolName)
	}
}

type RiskClass string

const (
	RiskReadOnly    RiskClass = "read_only"
	RiskSideEffect  RiskClass = "side_effect"
	RiskDestructive RiskClass = "destructive"
)

type Engine struct {
	mu            sync.Mutex
	mode          Mode
	maxActions    int
	minInterval   time.Duration
	skipRiskClass bool
	actions       int
	lastAction    time.Time
}

func New(cfg Config) *Engine {
	mode := cfg.Mode
	if mode == "" {
		mode = ModeReview
	}
	return &Engine{
		mode:          mode,
		maxActions:    cfg.MaxActions,
		minInterval:   cfg.MinActionInterval,
		skipRiskClass: cfg.SkipRiskClass,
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
	case "observe", "observe_region", "wait_for_change", "mark", "plan", "done", "fail", "ask_user", "ask_clarification", "find_files", "list_windows",
		"dispatch_harness_task", "resolve_harness_choice", "get_harness_task_status", "stop_harness_task":
		// Harness binding has its own explicit voice confirmation/pending
		// state; these tools do not capture the screen or inherit desktop
		// approval semantics. The coordinator enforces policy mode and
		// harness permission levels.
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
	risk, destructive := ClassifyRisk(req.ToolName, req.Input)
	if e.skipRiskClass {
		risk = RiskSideEffect
		destructive = ""
	}
	switch mode {
	case ModeAuto:
		if sensitive != "" {
			return Decision{Kind: RequireApproval, Reason: sensitive, SideEffect: true, Risk: risk}
		}
		if destructive != "" {
			return Decision{Kind: RequireApproval, Reason: destructive, SideEffect: true, Risk: RiskDestructive}
		}
		return Decision{Kind: Allow, SideEffect: true, Risk: risk}
	case ModeReview:
		if sensitive != "" {
			return Decision{Kind: RequireApproval, Reason: sensitive, SideEffect: true, Risk: risk}
		}
		if destructive != "" {
			return Decision{Kind: RequireApproval, Reason: destructive, SideEffect: true, Risk: RiskDestructive}
		}
		return Decision{
			Kind:       RequireApproval,
			Reason:     "review mode: confirm side-effect action",
			SideEffect: true,
			Risk:       risk,
			Grantable:  Grantable(req.ToolName),
		}
	default:
		return Decision{Kind: Deny, Reason: "unknown policy mode", SideEffect: true, Risk: risk}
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

// ClassifyRisk distinguishes ordinary side effects from actions that can
// destroy data, send communications, spend money, or alter permissions.
func ClassifyRisk(toolName string, input json.RawMessage) (RiskClass, string) {
	if !IsSideEffect(toolName) {
		return RiskReadOnly, ""
	}
	if reason := destructiveReason(toolName, input); reason != "" {
		return RiskDestructive, reason
	}
	return RiskSideEffect, ""
}

func destructiveReason(toolName string, input json.RawMessage) string {
	if len(input) == 0 {
		return ""
	}
	var value any
	if err := json.Unmarshal(input, &value); err != nil {
		return ""
	}
	fields := make(map[string]string)
	collectStringFields(value, fields)
	switch toolName {
	case "type":
		if text := fields["text"]; containsDestructiveToken(text, shellDestructiveWords) || containsDelCommand(text) {
			return "destructive action: shell command in typed text requires confirmation"
		}
		return ""
	case "press":
		var parsed struct {
			Keys []string `json:"keys"`
		}
		if json.Unmarshal(input, &parsed) == nil {
			joined := strings.ToLower(strings.Join(parsed.Keys, "+"))
			if strings.Contains(joined, "delete") || strings.Contains(joined, "backspace") {
				return "destructive action: delete/backspace requires confirmation"
			}
			if strings.Contains(joined, "ctrl") && strings.Contains(joined, "enter") {
				return "destructive action: Ctrl+Enter requires confirmation"
			}
		}
		return ""
	case "click", "scroll", "drag", "move":
		for _, key := range []string{"query", "expected_effect"} {
			if containsDestructiveToken(fields[key], destructiveWords) {
				return "destructive action: target or expected effect requires confirmation"
			}
		}
		return ""
	}
	return ""
}

var destructiveWords = []string{
	"delete", "remove", "trash", "erase", "send", "submit", "purchase", "buy",
	"pay", "checkout", "publish", "grant", "revoke", "permission", "permissions",
	"approve", "allow",
}

var shellDestructiveWords = []string{
	"rm", "rmdir", "erase", "shred", "unlink", "mkfs", "dd", "wipefs",
	"truncate", "chmod", "chown", "chgrp", "setfacl", "remove-item", "diskpart",
	"icacls",
}

func containsDestructiveToken(text string, words []string) bool {
	text = strings.ToLower(text)
	if strings.TrimSpace(text) == "" {
		return false
	}
	tokens := strings.FieldsFunc(text, func(r rune) bool {
		return !(r >= 'a' && r <= 'z') && !(r >= '0' && r <= '9') && r != '-'
	})
	for _, token := range tokens {
		for _, word := range words {
			if token == word {
				return true
			}
		}
	}
	return false
}

// containsDelCommand looks for the shell command del. It is also one of the most
// common words of Italian and Spanish ("il riassunto del 2027"), so it counts
// only where a command can stand or before something like a path or an option.
func containsDelCommand(text string) bool {
	for _, line := range strings.FieldsFunc(strings.ToLower(text), func(r rune) bool {
		return strings.ContainsRune("\n\r;&|(){}`", r)
	}) {
		words := strings.Fields(line)
		for i, word := range words {
			name := strings.Trim(word, "@\"'")
			if name != "del" {
				continue
			}
			if i == 0 || !strings.HasPrefix(word, name) { // first, or opens a quoted command
				return true
			}
			// "cmd /c del x", "powershell -command del x", "C:\> del x"
			if before := words[i-1]; strings.HasPrefix(before, "/") || strings.HasPrefix(before, "-") && len(before) > 1 ||
				strings.HasSuffix(before, ">") || strings.HasSuffix(before, "$") ||
				before == "do" || before == "call" || before == "start" || before == "else" {
				return true
			}
			if i+1 < len(words) {
				after := strings.Trim(words[i+1], ".,:!?\"'")
				if strings.ContainsAny(after, `\*%$~`) || strings.HasPrefix(after, "/") || strings.HasPrefix(after, "-") {
					return true
				}
			}
		}
	}
	return false
}

func collectStringFields(value any, out map[string]string) {
	switch typed := value.(type) {
	case map[string]any:
		for key, child := range typed {
			if text, ok := child.(string); ok {
				if existing, present := out[key]; present {
					out[key] = existing + " " + text
				} else {
					out[key] = text
				}
				continue
			}
			collectStringFields(child, out)
		}
	case []any:
		for _, child := range typed {
			collectStringFields(child, out)
		}
	}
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
