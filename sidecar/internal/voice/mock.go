package voice

import "context"

// MockTranscriber returns a fixed transcript for tests and local demos.
type MockTranscriber struct {
	Text string
}

func (m MockTranscriber) Transcribe(ctx context.Context, clip AudioClip) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if len(clip.PCM) == 0 {
		return "", nil
	}
	if m.Text != "" {
		return m.Text, nil
	}
	return "mock voice task", nil
}
