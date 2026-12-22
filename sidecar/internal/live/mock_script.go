package live

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"regexp"
	"strings"
	"time"
)

// mockScript maps the text of a user turn to the tool calls the mock provider
// answers with, to replay what a model did without one.
type mockScript map[string][]mockStep

// mockStep is a group of calls sent together, as models do. The next step
// starts when all of them have a result.
type mockStep struct {
	WaitMs int        `json:"wait_ms,omitempty"`
	Calls  []mockCall `json:"calls"`
}

type mockCall struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input,omitempty"`
}

// mockElementRef stands for the id of a control in the latest element table:
// "@textfield:^File name" is the first text field whose name matches.
var mockElementRef = regexp.MustCompile(`"@([a-z]+):((?:[^"\\]|\\.)+)"`)

// NewScriptedMockAdapter is a mock provider that follows the script in path.
func NewScriptedMockAdapter(path string) (*MockAdapter, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("mock script: %w", err)
	}
	var script mockScript
	if err := json.Unmarshal(raw, &script); err != nil {
		return nil, fmt.Errorf("mock script: %w", err)
	}
	for prompt, steps := range script {
		for i, step := range steps {
			if len(step.Calls) == 0 {
				return nil, fmt.Errorf("mock script: %q: step %d has no calls", prompt, i+1)
			}
		}
	}
	return &MockAdapter{script: script}, nil
}

// startScript begins the steps scripted for text, if any.
func (s *mockSession) startScript(text string) bool {
	steps, ok := s.script[strings.TrimSpace(text)]
	if !ok {
		return false
	}
	s.mu.Lock()
	s.steps, s.waiting, s.elements = steps, nil, nil
	s.mu.Unlock()
	s.nextStep()
	return true
}

func (s *mockSession) nextStep() {
	s.mu.Lock()
	if len(s.steps) == 0 {
		s.steps = nil
		s.mu.Unlock()
		s.emitReply("Mock live script finished.")
		return
	}
	step := s.steps[0]
	s.steps = s.steps[1:]
	s.batches++
	batch := fmt.Sprintf("mock-%d", s.batches)
	events := make([]Event, len(step.Calls))
	s.waiting = make(map[string]bool, len(step.Calls))
	for i, call := range step.Calls {
		input := call.Input
		if len(input) == 0 {
			input = json.RawMessage(`{}`)
		}
		resolved, missing := resolveMockElements(input, s.elements)
		if missing != "" {
			s.steps, s.waiting = nil, nil
			s.mu.Unlock()
			s.emitReply("Mock live script stopped: no element matches " + missing)
			return
		}
		id := fmt.Sprintf("%s-call-%d", batch, i+1)
		s.waiting[id] = true
		events[i] = Event{
			Type: EventToolCall, CallID: id, Name: call.Name, Arguments: resolved,
			BatchID: batch, BatchIndex: i, BatchSize: len(events),
		}
	}
	s.mu.Unlock()

	send := func() {
		for _, ev := range events {
			s.emit(ev)
		}
	}
	if step.WaitMs <= 0 {
		send()
		return
	}
	go func() {
		select {
		case <-s.ctx.Done():
		case <-time.After(time.Duration(step.WaitMs) * time.Millisecond):
			if mockCheckOpen(s, context.Background()) == nil {
				send()
			}
		}
	}()
}

// scriptResult takes the result of a scripted call, and reports whether it was one.
func (s *mockSession) scriptResult(result ToolResult) bool {
	s.mu.Lock()
	if !s.waiting[result.CallID] {
		s.mu.Unlock()
		return false
	}
	delete(s.waiting, result.CallID)
	var payload struct {
		Elements []mockElement `json:"elements"`
	}
	if json.Unmarshal([]byte(result.ResultJSON), &payload) == nil && len(payload.Elements) > 0 {
		s.elements = payload.Elements
	}
	done := len(s.waiting) == 0
	s.mu.Unlock()
	if done {
		s.nextStep()
	}
	return true
}

type mockElement struct {
	ID   string `json:"id"`
	Role string `json:"role"`
	Name string `json:"name"`
}

// resolveMockElements replaces element references with ids. It returns the
// first reference that no element matches.
func resolveMockElements(input json.RawMessage, elements []mockElement) (json.RawMessage, string) {
	missing := ""
	out := mockElementRef.ReplaceAllFunc(input, func(ref []byte) []byte {
		var text string
		if json.Unmarshal(ref, &text) == nil {
			role, pattern, _ := strings.Cut(text[1:], ":")
			if name, err := regexp.Compile("(?i)" + pattern); err == nil {
				for _, element := range elements {
					if element.Role == role && name.MatchString(element.Name) {
						id, _ := json.Marshal(element.ID)
						return id
					}
				}
			}
		}
		if missing == "" {
			missing = string(ref)
		}
		return ref
	})
	return out, missing
}
