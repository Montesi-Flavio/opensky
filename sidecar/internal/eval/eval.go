package eval

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

type Expect struct {
	Counter       *int    `json:"counter,omitempty"`
	Name          *string `json:"name,omitempty"`
	Notes         *string `json:"notes,omitempty"`
	NotesContains *string `json:"notes_contains,omitempty"`
	Option        *bool   `json:"option,omitempty"`
	Selection     *string `json:"selection,omitempty"`
	FinishReason  *string `json:"finish_reason,omitempty"`
}

type Task struct {
	ID            string `json:"id"`
	Name          string `json:"name"`
	Instruction   string `json:"instruction"`
	Expect        Expect `json:"expect"`
	MaxIterations int    `json:"max_iterations"`
}

type FixtureState struct {
	Counter   int    `json:"counter"`
	Name      string `json:"name"`
	Notes     string `json:"notes"`
	Option    bool   `json:"option"`
	Selection string `json:"selection"`
	UpdatedAt string `json:"updated_at"`
}

type TaskResult struct {
	ID           string `json:"id"`
	Passed       bool   `json:"passed"`
	FinishReason string `json:"finish_reason"`
	Iterations   int    `json:"iterations"`
	DurationMs   int64  `json:"duration_ms"`
	Approvals    int    `json:"approvals"`
	Error        string `json:"error,omitempty"`
	ArtifactsDir string `json:"artifacts_dir,omitempty"`
}

type Report struct {
	Total      int          `json:"total"`
	Passed     int          `json:"passed"`
	Tasks      []TaskResult `json:"tasks"`
	DurationMs int64        `json:"duration_ms"`
}

func LoadTasks(dir string) ([]Task, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	var files []string
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if strings.EqualFold(filepath.Ext(entry.Name()), ".json") {
			files = append(files, entry.Name())
		}
	}
	sort.Strings(files)
	if len(files) == 0 {
		return nil, fmt.Errorf("no task JSON files in %s", dir)
	}
	tasks := make([]Task, 0, len(files))
	seen := make(map[string]bool)
	for _, name := range files {
		path := filepath.Join(dir, name)
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, fmt.Errorf("read task %s: %w", name, err)
		}
		var task Task
		// A misspelled key would leave its check unset and the task would pass.
		decoder := json.NewDecoder(bytes.NewReader(data))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&task); err != nil {
			return nil, fmt.Errorf("parse task %s: %w", name, err)
		}
		if task.Expect == (Expect{}) {
			return nil, fmt.Errorf("task %s expects nothing", name)
		}
		if strings.TrimSpace(task.ID) == "" {
			task.ID = strings.TrimSuffix(name, filepath.Ext(name))
		}
		if strings.TrimSpace(task.Instruction) == "" {
			return nil, fmt.Errorf("task %s has empty instruction", name)
		}
		if seen[task.ID] {
			return nil, fmt.Errorf("duplicate task id %q", task.ID)
		}
		seen[task.ID] = true
		tasks = append(tasks, task)
	}
	return tasks, nil
}

func LoadState(path string) (FixtureState, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return FixtureState{}, err
	}
	var state FixtureState
	if err := json.Unmarshal(data, &state); err != nil {
		return FixtureState{}, fmt.Errorf("parse fixture state: %w", err)
	}
	return state, nil
}

func Check(task Task, state FixtureState, finishReason string) error {
	e := task.Expect
	if e.Counter != nil && state.Counter != *e.Counter {
		return fmt.Errorf("counter = %d, want %d", state.Counter, *e.Counter)
	}
	if e.Name != nil && state.Name != *e.Name {
		return fmt.Errorf("name = %q, want %q", state.Name, *e.Name)
	}
	if e.Notes != nil && state.Notes != *e.Notes {
		return fmt.Errorf("notes = %q, want %q", state.Notes, *e.Notes)
	}
	if e.NotesContains != nil && !strings.Contains(state.Notes, *e.NotesContains) {
		return fmt.Errorf("notes %q does not contain %q", state.Notes, *e.NotesContains)
	}
	if e.Option != nil && state.Option != *e.Option {
		return fmt.Errorf("option = %v, want %v", state.Option, *e.Option)
	}
	if e.Selection != nil && state.Selection != *e.Selection {
		return fmt.Errorf("selection = %q, want %q", state.Selection, *e.Selection)
	}
	if e.FinishReason != nil && finishReason != *e.FinishReason {
		return fmt.Errorf("finish_reason = %q, want %q", finishReason, *e.FinishReason)
	}
	return nil
}
