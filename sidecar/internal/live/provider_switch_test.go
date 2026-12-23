package live

import "testing"

type answerSession struct {
	voiceTestSession
	answered int
}

func (s *answerSession) ApprovalAnswered() { s.answered++ }

func TestSwitchingSessionForwardsApprovalAnswer(t *testing.T) {
	first, second := &answerSession{}, &answerSession{}
	s := newSwitchingSession(first)
	s.ApprovalAnswered()
	s.Swap(second)
	s.ApprovalAnswered()
	if first.answered != 1 || second.answered != 1 {
		t.Fatalf("answers = %d and %d, want 1 and 1", first.answered, second.answered)
	}
	s.Swap(&voiceTestSession{}) // a provider without the interface
	s.ApprovalAnswered()
}
