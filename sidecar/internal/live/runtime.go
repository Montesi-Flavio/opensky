package live

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

type sessionRuntime struct {
	scheduler     *FrameScheduler
	toolBridge    *ToolBridge
	journal       store.Journal
	contextBudget *ContextBudget
	// transcript is nil unless the session saves its conversation.
	transcript *transcriptRecorder

	runID           string
	runDir          string
	meta            store.RunMeta
	lastReply       string
	lastError       string
	terminalSummary string
	terminalError   string
	finished        bool
}

// consoleEvent matches the RunEvent JSON shape consumed by the Console
// history view, so realtime sessions live in the same run store as before.
type consoleEvent struct {
	Type          string          `json:"type"`
	TaskID        string          `json:"taskId,omitempty"`
	Timestamp     string          `json:"timestamp,omitempty"`
	ToolCallID    string          `json:"toolCallId,omitempty"`
	RequestID     string          `json:"requestId,omitempty"`
	Allowed       *bool           `json:"allowed,omitempty"`
	App           string          `json:"app,omitempty"`
	Grantable     bool            `json:"grantable,omitempty"`
	GrantID       string          `json:"grantId,omitempty"`
	Name          string          `json:"name,omitempty"`
	Input         json.RawMessage `json:"input,omitempty"`
	OK            *bool           `json:"ok,omitempty"`
	Reason        string          `json:"reason,omitempty"`
	Text          string          `json:"text,omitempty"`
	Error         string          `json:"error,omitempty"`
	FinishReason  string          `json:"finishReason,omitempty"`
	Summary       string          `json:"summary,omitempty"`
	Status        string          `json:"status,omitempty"`
	ObservationID string          `json:"observationId,omitempty"`
	Verdict       *verify.Verdict `json:"verdict,omitempty"`
	ElapsedMs     int64           `json:"elapsedMs,omitempty"`
}

func (m *Manager) startRuntime(sess *session, providerSession Session) *sessionRuntime {
	runtime := &sessionRuntime{}
	deps := m.deps.withDefaults()
	if !sess.cfg.FileSearch {
		// Searching the disks is opt-in: without the setting the tool can be
		// neither declared nor executed in this session.
		deps.Tools = deps.Tools.Without(tools.FindFilesToolName)
	}
	state := tools.NewRunState()
	grounder := deps.Grounder
	if sess.cfg.Grounder != nil {
		grounder = sess.cfg.Grounder
	}
	env := tools.ToolEnv{
		Desktop:           deps.Bridge,
		State:             state,
		SettleDelay:       deps.SettleDelay,
		SettleMax:         deps.SettleMax,
		Grounder:          grounder,
		DefinitionOptions: sess.cfg.DefinitionOptions,
		SkipReadBack:      deps.DisableVerifier,
	}
	if deps.DataDir != "" {
		runtime.runID = fmt.Sprintf("live-%s-%d", sess.id, time.Now().UnixMilli())
		runtime.runDir = filepath.Join(deps.DataDir, "runs", runtime.runID)
		runtime.meta = store.RunMeta{
			RunID:         runtime.runID,
			TaskID:        sess.id,
			Text:          "Realtime session",
			StartedAt:     time.Now().UTC(),
			Policy:        string(deps.PolicyConfig.Mode),
			Mode:          sess.cfg.Provider,
			Model:         sess.cfg.Model,
			ContinuedFrom: sess.cfg.ContinuedFrom,
		}
		_ = store.WriteRunMeta(runtime.runDir, runtime.meta)
		if journal, err := store.NewFileJournal(filepath.Join(runtime.runDir, "journal.jsonl")); err == nil {
			runtime.journal = journal
			if sess.cfg.SaveTranscript {
				runtime.transcript = newTranscriptRecorder(func(kind, timestamp, text string) {
					_ = journal.Append(consoleEvent{Type: kind, TaskID: sess.id, Timestamp: timestamp, Text: text})
				})
			}
		}
		if deps.Tools != nil {
			if frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{
				Dir: filepath.Join(runtime.runDir, "frames"),
			}); err == nil {
				env.Frames = frames
			}
		}
	}
	emit := func(ev Event) {
		m.enqueueEvent(sess, ev)
	}
	caps := sess.adapter.Info().Capabilities
	runtime.contextBudget = NewContextBudget(caps.MaxContext)
	runtime.contextBudget.Reset(sess.cfg.Instructions)
	sendFrame := func(ctx context.Context, frame ImageFrame) error {
		if runtime.contextBudget != nil {
			if runtime.contextBudget.Hard() {
				return nil
			}
			runtime.contextBudget.AddImage(frame.Width, frame.Height)
		}
		return providerSession.SendFrame(ctx, frame)
	}
	if deps.Bridge != nil {
		runtime.scheduler = NewFrameScheduler(
			sess.id,
			sess.cfg.Video,
			caps,
			deps.Bridge,
			state,
			sendFrame,
			emit,
		)
	}
	if deps.Tools != nil {
		runtime.toolBridge = NewToolBridge(
			sess.ctx,
			sess.id,
			deps,
			providerSession,
			state,
			runtime.scheduler,
			env,
			emit,
			nil,
		)
		runtime.toolBridge.SetContextBudget(runtime.contextBudget)
	}
	if runtime.scheduler != nil {
		runtime.scheduler.Start(sess.ctx)
	}
	return runtime
}

func (r *sessionRuntime) recordEvent(ev Event) {
	if r == nil {
		return
	}
	if ev.Timestamp == "" {
		ev.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	switch ev.Type {
	case EventInputTranscript:
		if ev.Final && strings.TrimSpace(ev.Text) != "" {
			r.noteUserText(ev.Text)
		}
	case EventOutputText:
		if ev.Delta != "" {
			r.lastReply += ev.Delta
		}
		if ev.Final && strings.TrimSpace(ev.Text) != "" {
			r.lastReply = ev.Text
		}
	case EventError:
		if strings.TrimSpace(ev.Message) != "" {
			r.lastError = ev.Message
		}
	}
	r.transcript.record(ev)
	recorded := consoleEventFor(ev)
	if recorded != nil && r.journal != nil {
		_ = r.journal.Append(recorded)
	}
}

func (r *sessionRuntime) noteUserText(text string) {
	if r == nil || r.journal == nil {
		return
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return
	}
	if r.meta.Text == "" || r.meta.Text == "Realtime session" {
		r.meta.Text = truncateText(text, 120)
		_ = store.WriteRunMeta(r.runDir, r.meta)
	}
}

func (r *sessionRuntime) setTerminalOutcome(summary, errText string) {
	if r == nil {
		return
	}
	if text := strings.TrimSpace(summary); text != "" {
		r.terminalSummary = text
	}
	if text := strings.TrimSpace(errText); text != "" {
		r.terminalError = text
	}
}

func (r *sessionRuntime) finish(reason string, errText string) {
	if r == nil || r.finished || r.runDir == "" {
		return
	}
	r.finished = true
	finishReason := "done"
	switch reason {
	case "stopped":
		finishReason = "stopped"
	case "", "completed":
		finishReason = "done"
	default:
		finishReason = "failed"
	}
	if errText == "" {
		errText = r.lastError
	}
	if r.terminalError != "" {
		errText = r.terminalError
	}
	summary := r.lastReply
	if r.terminalSummary != "" {
		summary = r.terminalSummary
	}
	now := time.Now().UTC()
	r.transcript.flush(now.Format(time.RFC3339Nano))
	r.meta.FinishedAt = &now
	r.meta.FinishReason = finishReason
	r.meta.Error = errText
	r.meta.Summary = truncateText(summary, 240)
	_ = store.WriteRunMeta(r.runDir, r.meta)
	if r.journal != nil {
		_ = r.journal.Append(consoleEvent{
			Type:         "run_end",
			TaskID:       r.meta.TaskID,
			Timestamp:    now.Format(time.RFC3339Nano),
			FinishReason: finishReason,
			Summary:      r.meta.Summary,
			Error:        errText,
		})
	}
}

func consoleEventFor(ev Event) *consoleEvent {
	switch ev.Type {
	case EventToolCall:
		return &consoleEvent{
			Type:       "tool_call",
			TaskID:     ev.SessionID,
			Timestamp:  ev.Timestamp,
			ToolCallID: ev.CallID,
			Name:       ev.Name,
			Input:      ev.Arguments,
		}
	case EventToolResult:
		return &consoleEvent{
			Type:          "tool_result",
			TaskID:        ev.SessionID,
			Timestamp:     ev.Timestamp,
			ToolCallID:    ev.CallID,
			Name:          ev.Name,
			OK:            ev.OK,
			Text:          ev.Output,
			Error:         ev.Error,
			Status:        ev.Status,
			ObservationID: ev.ObservationID,
			Verdict:       ev.Verdict,
			ElapsedMs:     ev.ElapsedMs,
		}
	case EventClarification:
		return &consoleEvent{
			Type:       "clarification",
			TaskID:     ev.SessionID,
			Timestamp:  ev.Timestamp,
			ToolCallID: ev.CallID,
			Name:       ev.Name,
			Status:     ev.Status,
			Text:       ev.Question,
			Reason:     ev.Reason,
		}
	case EventApprovalRequest:
		return &consoleEvent{
			Type:       "approval_request",
			TaskID:     ev.SessionID,
			Timestamp:  ev.Timestamp,
			ToolCallID: ev.CallID,
			RequestID:  ev.RequestID,
			Name:       ev.Name,
			Input:      ev.Input,
			Reason:     ev.Reason,
			App:        ev.App,
			Grantable:  ev.Grantable,
		}
	case EventApprovalResolved:
		return &consoleEvent{
			Type:       "approval_resolved",
			TaskID:     ev.SessionID,
			Timestamp:  ev.Timestamp,
			ToolCallID: ev.CallID,
			RequestID:  ev.RequestID,
			Name:       ev.Name,
			Allowed:    ev.Allowed,
			Reason:     ev.Reason,
			App:        ev.App,
			GrantID:    ev.GrantID,
		}
	case EventError:
		return &consoleEvent{
			Type:      "guard",
			TaskID:    ev.SessionID,
			Timestamp: ev.Timestamp,
			Reason:    ev.Code,
			Text:      ev.Message,
		}
	default:
		return nil
	}
}

// EventJournal writes session events in the format of the run history. What is
// said goes in only when the session saves its conversation.
type EventJournal struct {
	journal    store.Journal
	transcript *transcriptRecorder
}

// NewEventJournal journals the events of a session that has no realtime runtime.
func NewEventJournal(journal store.Journal, taskID string, saveTranscript bool) *EventJournal {
	j := &EventJournal{journal: journal}
	if saveTranscript {
		j.transcript = newTranscriptRecorder(func(kind, timestamp, text string) {
			_ = journal.Append(consoleEvent{Type: kind, TaskID: taskID, Timestamp: timestamp, Text: text})
		})
	}
	return j
}

// Record journals ev if the run history keeps its type.
func (j *EventJournal) Record(ev Event) {
	j.transcript.record(ev)
	if recorded := consoleEventFor(ev); recorded != nil {
		_ = j.journal.Append(recorded)
	}
}

// Close journals the end of the run and closes the journal.
func (j *EventJournal) Close(taskID, finishReason string) {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	j.transcript.flush(now)
	_ = j.journal.Append(consoleEvent{Type: "run_end", TaskID: taskID, Timestamp: now, FinishReason: finishReason})
	_ = j.journal.Close()
}

func truncateText(value string, max int) string {
	cleaned := strings.Join(strings.Fields(value), " ")
	if len(cleaned) <= max {
		return cleaned
	}
	return cleaned[:max-1] + "…"
}

func (r *sessionRuntime) Close() {
	if r == nil {
		return
	}
	if r.scheduler != nil {
		r.scheduler.Stop()
	}
	if r.toolBridge != nil {
		r.toolBridge.Close()
	}
	if r.journal != nil {
		_ = r.journal.Close()
	}
}

func (m *Manager) enqueueEvent(sess *session, ev Event) {
	if ev.SessionID == "" {
		ev.SessionID = sess.id
	}
	select {
	case sess.eventsCh <- ev:
	case <-sess.ctx.Done():
	}
}
