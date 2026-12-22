package providers

import (
	"bytes"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/live"
)

// Gemini finalizes the transcript of what the user says only when a turn ends.
// While an action waits for approval the turn waits too, for the result of that
// very action, so a spoken "yes" would never become final. geminiApproval ends
// such an utterance after a pause instead, and keeps the pending call alive when
// the server takes the answer for an interruption.

const (
	// geminiAnswerPause without new words ends a spoken answer.
	geminiAnswerPause = 700 * time.Millisecond
	// geminiAnswerGuard: words transcribed this soon after the request were
	// spoken before it and do not answer it.
	geminiAnswerGuard = 600 * time.Millisecond
	// geminiCancelGrace is how long a call the server cancelled waits for the
	// user's decision.
	geminiCancelGrace = 3 * time.Second
)

type geminiApproval struct {
	mu sync.Mutex
	// inputText is the user's transcript not yet emitted as final.
	inputText string

	// pending lasts from the request to the end of its tool call, answering
	// only until the user decided.
	pending   bool
	answering bool
	opened    time.Time
	utterance string
	tooEarly  bool
	pause     *time.Timer
	cancelled []string
	grace     *time.Timer
}

// SetApprovalPending implements live.ApprovalModeSession.
func (s *geminiSession) SetApprovalPending(pending bool) {
	a := &s.approval
	a.mu.Lock()
	defer a.mu.Unlock()
	a.stopAnswer()
	a.pending = pending
	a.answering = pending
	a.opened = time.Now()
}

// ApprovalAnswered implements live.ApprovalAnswerSession.
func (s *geminiSession) ApprovalAnswered() {
	s.approval.mu.Lock()
	defer s.approval.mu.Unlock()
	s.approval.stopAnswer()
}

func (a *geminiApproval) stopAnswer() {
	a.answering = false
	a.utterance = ""
	a.cancelled = nil
	if a.pause != nil {
		a.pause.Stop()
	}
	if a.grace != nil {
		a.grace.Stop()
	}
}

func (a *geminiApproval) isPending() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.pending
}

// addInputText merges a transcript chunk and returns what is new in it.
func (s *geminiSession) addInputText(chunk string) string {
	a := &s.approval
	a.mu.Lock()
	defer a.mu.Unlock()
	full, delta := mergeGeminiTranscript(a.inputText, chunk)
	a.inputText = full
	if delta == "" || !a.answering {
		return delta
	}
	if a.utterance == "" {
		a.tooEarly = time.Since(a.opened) < geminiAnswerGuard
	}
	a.utterance += delta
	if a.pause != nil {
		a.pause.Stop()
	}
	var timer *time.Timer
	timer = time.AfterFunc(geminiAnswerPause, func() { s.finishAnswer(&timer) })
	a.pause = timer
	return delta
}

// finishAnswer emits the utterance as final, unless its timer was replaced.
func (s *geminiSession) finishAnswer(timer **time.Timer) {
	a := &s.approval
	a.mu.Lock()
	if !a.answering || a.pause != *timer || s.ctx.Err() != nil {
		a.mu.Unlock()
		return
	}
	utterance := a.utterance
	a.utterance = ""
	text := strings.TrimSpace(utterance)
	if a.tooEarly || text == "" {
		a.mu.Unlock()
		return
	}
	a.inputText = strings.TrimSuffix(a.inputText, utterance)
	a.mu.Unlock()
	s.emit(live.Event{Type: live.EventInputTranscript, Role: "user", Text: text, Final: true})
}

// takeInputText returns the transcript to finalize at the end of a turn. While
// an approval is pending it stays back: an earlier "yes" must not answer it.
func (s *geminiSession) takeInputText() string {
	a := &s.approval
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.pending {
		return ""
	}
	text := a.inputText
	a.inputText = ""
	return text
}

// cancelCalls reports calls the server cancelled. It does so when the user
// speaks, also to answer an approval, so the decision comes first.
func (s *geminiSession) cancelCalls(ids []string) {
	if len(ids) == 0 {
		return
	}
	a := &s.approval
	a.mu.Lock()
	if a.answering {
		a.cancelled = append(a.cancelled, ids...)
		if len(a.cancelled) == len(ids) {
			var timer *time.Timer
			timer = time.AfterFunc(geminiCancelGrace, func() { s.finishCancel(&timer) })
			a.grace = timer
		}
		a.mu.Unlock()
		return
	}
	a.mu.Unlock()
	s.reportCancelled(ids)
}

func (s *geminiSession) finishCancel(timer **time.Timer) {
	a := &s.approval
	a.mu.Lock()
	if !a.answering || a.grace != *timer || s.ctx.Err() != nil {
		a.mu.Unlock()
		return
	}
	ids := a.cancelled
	a.cancelled = nil
	a.mu.Unlock()
	s.reportCancelled(ids)
}

func (s *geminiSession) reportCancelled(ids []string) {
	s.callsMu.Lock()
	for _, id := range ids {
		delete(s.pendingCalls, id)
		delete(s.reissued, id)
	}
	s.callsMu.Unlock()
	s.emit(live.Event{Type: live.EventToolCancelled, CallIDs: ids})
}

// adoptReissued reports whether call repeats one that is still waiting for, or
// carrying out, an approved action: after the user speaks the model can send
// the same call again under a new id. The running call then answers for it, so
// the action neither runs nor asks twice.
func (s *geminiSession) adoptReissued(id, name string, args json.RawMessage) bool {
	if !s.approval.isPending() {
		return false
	}
	s.callsMu.Lock()
	defer s.callsMu.Unlock()
	for original, originalArgs := range s.pendingCalls {
		if original == id || s.toolNames[original] != name || !sameJSON(originalArgs, args) {
			continue
		}
		if _, taken := s.reissued[original]; taken {
			continue
		}
		s.toolNames[id] = name
		s.reissued[original] = id
		return true
	}
	return false
}

func sameJSON(a, b json.RawMessage) bool {
	var left, right any
	if json.Unmarshal(a, &left) != nil || json.Unmarshal(b, &right) != nil {
		return bytes.Equal(a, b)
	}
	// Marshal sorts object keys.
	leftText, leftErr := json.Marshal(left)
	rightText, rightErr := json.Marshal(right)
	return leftErr == nil && rightErr == nil && bytes.Equal(leftText, rightText)
}
