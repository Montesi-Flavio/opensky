package live

import (
	"strconv"
	"strings"
	"sync"

	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

const (
	taskStateMaxRecentUser = 5
	taskStateMaxCompleted  = 12
	taskStateMaxFeedback   = 6
	taskStateMaxNotes      = 5
	taskStateMaxPlan       = 8
	taskStateMaxRenderLen  = 900
	taskStateDefaultSteps  = 16
)

type taskStepRecord struct {
	Name    string
	Status  string
	Summary string
}

// TaskState is the compact, harness-owned state for the current desktop task.
// It is intentionally independent of provider conversation history: a fresh
// realtime session can be handed this state and continue without replaying old
// screenshots or tool results.
type TaskState struct {
	mu sync.Mutex

	goal           string
	constraints    []string
	plan           []string
	completed      []taskStepRecord
	completedTotal int
	feedback       []string
	notes          []string
	recentUser     []string
	step           int
	maxSteps       int
	lastError      string
	complete       bool
}

func NewTaskState() *TaskState {
	return &TaskState{maxSteps: taskStateDefaultSteps}
}

func taskStateTruncate(value string, limit int) string {
	value = strings.Join(strings.Fields(strings.TrimSpace(value)), " ")
	if limit <= 0 {
		return value
	}
	runes := []rune(value)
	if len(runes) <= limit {
		return value
	}
	return string(runes[:limit]) + "…"
}

func appendTaskList(items []string, value string, limit int) []string {
	value = strings.TrimSpace(value)
	if value == "" {
		return items
	}
	items = append(items, value)
	if limit > 0 && len(items) > limit {
		items = append([]string(nil), items[len(items)-limit:]...)
	}
	return items
}

func (s *TaskState) RecordUserText(text string) {
	if s == nil {
		return
	}
	text = taskStateTruncate(text, 240)
	if text == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.complete {
		s.resetLocked(text)
		return
	}
	if s.goal == "" {
		s.goal = text
	}
	s.recentUser = appendTaskList(s.recentUser, text, taskStateMaxRecentUser)
}

func (s *TaskState) MarkComplete() {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.complete = true
	s.mu.Unlock()
}

func (s *TaskState) resetLocked(goal string) {
	maxSteps := s.maxSteps
	if maxSteps <= 0 {
		maxSteps = taskStateDefaultSteps
	}
	goal = taskStateTruncate(goal, 240)
	s.goal = goal
	s.constraints = nil
	s.plan = nil
	s.completed = nil
	s.completedTotal = 0
	s.feedback = nil
	s.notes = nil
	s.step = 0
	s.maxSteps = maxSteps
	s.lastError = ""
	s.complete = false
	s.recentUser = nil
	if goal != "" {
		s.recentUser = []string{goal}
	}
}

func (s *TaskState) Reset(goal string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.resetLocked(goal)
}

func (s *TaskState) RecordToolResult(name string, result tools.ToolResult) {
	if s == nil {
		return
	}
	status := strings.TrimSpace(result.Status)
	if status == "" {
		if result.OK {
			status = tools.StatusExecuted
		} else {
			status = tools.StatusFailed
		}
	}
	summary := strings.TrimSpace(result.Text)
	if summary == "" {
		summary = strings.TrimSpace(result.Error)
	}
	summary = taskStateTruncate(summary, 140)
	if result.Verdict != nil {
		status = string(result.Verdict.Kind)
	}
	record := taskStepRecord{
		Name:    strings.TrimSpace(name),
		Status:  taskStateTruncate(status, 32),
		Summary: summary,
	}
	feedback := record.Name + ": " + record.Status
	if record.Summary != "" && record.Summary != record.Status {
		feedback += " — " + record.Summary
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	s.step++
	s.completedTotal++
	s.completed = append(s.completed, record)
	if len(s.completed) > taskStateMaxCompleted {
		s.completed = append([]taskStepRecord(nil), s.completed[len(s.completed)-taskStateMaxCompleted:]...)
	}
	s.feedback = appendTaskList(s.feedback, feedback, taskStateMaxFeedback)
	if !result.OK && result.Error != "" {
		s.lastError = taskStateTruncate(result.Error, 160)
	} else if result.OK {
		s.lastError = ""
	}
	if len(result.PlanItems) > 0 {
		s.plan = s.plan[:0]
		for _, item := range result.PlanItems {
			item = taskStateTruncate(item, 100)
			if item == "" {
				continue
			}
			s.plan = append(s.plan, item)
			if len(s.plan) >= taskStateMaxPlan {
				break
			}
		}
	}
	if result.Mark != nil {
		if note := taskStateTruncate(result.Mark.Label, 100); note != "" {
			s.notes = appendTaskList(s.notes, note, taskStateMaxNotes)
		}
	}
}

func (s *TaskState) StepLimitReached() bool {
	if s == nil {
		return false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maxSteps > 0 && s.step >= s.maxSteps
}

func (s *TaskState) AddNote(note string) {
	if s == nil {
		return
	}
	note = taskStateTruncate(note, 160)
	if note == "" {
		return
	}
	s.mu.Lock()
	s.notes = appendTaskList(s.notes, note, taskStateMaxNotes)
	s.mu.Unlock()
}

// Render returns the compact text handed to a fresh model session. It is
// deliberately bounded: older completed steps are summarized by count and
// never expanded into full history.
func (s *TaskState) Render() string {
	if s == nil {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var b strings.Builder
	if s.goal != "" {
		b.WriteString("Goal: ")
		b.WriteString(s.goal)
		b.WriteByte('\n')
	}
	for _, c := range s.constraints {
		if c = strings.TrimSpace(c); c != "" {
			b.WriteString("Constraint: ")
			b.WriteString(taskStateTruncate(c, 120))
			b.WriteByte('\n')
		}
	}
	if len(s.plan) > 0 {
		b.WriteString("Plan: ")
		b.WriteString(strings.Join(s.plan, " | "))
		b.WriteByte('\n')
	}
	if s.step > 0 {
		omitted := s.completedTotal - len(s.completed)
		b.WriteString("Step: ")
		b.WriteString(strconv.Itoa(s.step))
		if s.maxSteps > 0 {
			b.WriteByte('/')
			b.WriteString(strconv.Itoa(s.maxSteps))
		}
		b.WriteString("; completed ")
		b.WriteString(strconv.Itoa(s.completedTotal))
		if omitted > 0 {
			b.WriteString(" (")
			b.WriteString(strconv.Itoa(omitted))
			b.WriteString(" earlier summarized)")
		}
		b.WriteByte('\n')
	}
	if len(s.feedback) > 0 {
		b.WriteString("Feedback: ")
		b.WriteString(strings.Join(s.feedback, " | "))
		b.WriteByte('\n')
	}
	if s.lastError != "" {
		b.WriteString("Last error: ")
		b.WriteString(s.lastError)
		b.WriteByte('\n')
	}
	if len(s.notes) > 0 {
		b.WriteString("Notes: ")
		b.WriteString(strings.Join(s.notes, " | "))
		b.WriteByte('\n')
	}
	if len(s.recentUser) > 0 {
		b.WriteString("Recent user: ")
		b.WriteString(strings.Join(s.recentUser, " | "))
		b.WriteByte('\n')
	}
	if len(s.completed) > 0 {
		b.WriteString("Recent actions:\n")
		for _, record := range s.completed {
			line := "- " + record.Name + ": " + record.Status
			if record.Summary != "" && record.Summary != record.Status {
				line += " — " + record.Summary
			}
			b.WriteString(taskStateTruncate(line, 180))
			b.WriteByte('\n')
		}
	}
	out := strings.TrimSpace(b.String())
	if len([]rune(out)) > taskStateMaxRenderLen {
		out = string([]rune(out)[:taskStateMaxRenderLen]) + "…"
	}
	return out
}
