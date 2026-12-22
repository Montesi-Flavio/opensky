package live

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Journal event types of a saved conversation.
const (
	JournalUserText      = "user_text"
	JournalAssistantText = "assistant_text"
)

// transcriptRecorder journals what the user and the model say. Providers may
// finalize a transcript only when the turn ends, that is after the turn's
// actions, or never when `done` ends the session first. So what was said so far
// is written before each action and at the end of the session.
type transcriptRecorder struct {
	user, assistant spokenText
	write           func(kind, timestamp, text string)
}

func newTranscriptRecorder(write func(kind, timestamp, text string)) *transcriptRecorder {
	r := &transcriptRecorder{write: write}
	r.user.kind = JournalUserText
	r.assistant.kind = JournalAssistantText
	return r
}

func (r *transcriptRecorder) record(ev Event) {
	if r == nil {
		return
	}
	switch ev.Type {
	case EventInputTranscript:
		r.observe(&r.user, ev)
	case EventOutputText:
		r.observe(&r.assistant, ev)
	case EventToolCall:
		r.flush(ev.Timestamp)
	case EventTurnEnd:
		r.flush(ev.Timestamp)
		r.user.written, r.assistant.written = "", ""
	}
}

func (r *transcriptRecorder) observe(s *spokenText, ev Event) {
	if !ev.Final {
		s.pending += ev.Delta
		return
	}
	text := ev.Text
	if strings.TrimSpace(text) == "" {
		text = s.pending
	}
	s.pending = ""
	r.put(s.kind, ev.Timestamp, s.unwritten(text))
}

// typed records a typed turn. Some providers echo it as a transcript.
func (r *transcriptRecorder) typed(text string) {
	if r == nil {
		return
	}
	timestamp := time.Now().UTC().Format(time.RFC3339Nano)
	r.flush(timestamp)
	r.user.written = strings.TrimSpace(text)
	r.put(JournalUserText, timestamp, text)
}

// flush writes what was said but is not final yet.
func (r *transcriptRecorder) flush(timestamp string) {
	if r == nil {
		return
	}
	for _, s := range []*spokenText{&r.user, &r.assistant} {
		text := s.pending
		s.pending = ""
		if strings.TrimSpace(text) == "" {
			continue
		}
		s.written += text
		r.put(s.kind, timestamp, text)
	}
}

func (r *transcriptRecorder) put(kind, timestamp, text string) {
	if text = strings.TrimSpace(text); text != "" {
		r.write(kind, timestamp, text)
	}
}

type spokenText struct {
	kind string
	// pending is transcribed but not journaled yet; written was journaled in
	// this turn before it was final.
	pending, written string
}

// unwritten returns the part of a final transcript not journaled yet.
func (s *spokenText) unwritten(final string) string {
	if strings.TrimSpace(s.written) == "" {
		return final
	}
	if rest, ok := cutPrefixIgnoringSpace(final, s.written); ok {
		s.written = ""
		return rest
	}
	// The answer to an approval becomes final on its own, before the request
	// that led to it.
	if strings.HasSuffix(withoutSpace(s.written), withoutSpace(final)) {
		s.written = strings.TrimSuffix(strings.TrimSpace(s.written), strings.TrimSpace(final))
		return ""
	}
	return final
}

func withoutSpace(text string) string {
	return strings.Join(strings.Fields(text), "")
}

// cutPrefixIgnoringSpace cuts prefix from text where only spacing may differ.
func cutPrefixIgnoringSpace(text, prefix string) (string, bool) {
	for _, want := range withoutSpace(prefix) {
		text = strings.TrimLeftFunc(text, unicode.IsSpace)
		got, size := utf8.DecodeRuneInString(text)
		if size == 0 || got != want {
			return "", false
		}
		text = text[size:]
	}
	return text, true
}
