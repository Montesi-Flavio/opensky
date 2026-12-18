package eval

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Verify types supported by the benchmark runner.
const (
	VerifyFixtureEvents = "fixture_events"
	VerifyOutputAny     = "output_any"
	VerifyOutputAll     = "output_all"
	VerifyTools         = "tools"
	VerifyAudioOutput   = "audio_output"
)

// VerifySpec describes how a task result is scored. Task results are verified
// against deterministic fixture events or explicit output/tool expectations,
// never by asking another model to grade the answer.
type VerifySpec struct {
	Type             string   `json:"type"`
	FixtureEvents    []string `json:"fixtureEvents,omitempty"`
	Keywords         []string `json:"keywords,omitempty"`
	RequiredTools    []string `json:"requiredTools,omitempty"`
	ForbiddenTools   []string `json:"forbiddenTools,omitempty"`
	MinOutputAudioMs int64    `json:"minOutputAudioMs,omitempty"`
}

// Task is one benchmark task. Input defaults to "text"; "audio" streams
// AudioFile as 16 kHz mono PCM16 through live.audio.
type Task struct {
	ID              string     `json:"id"`
	Category        string     `json:"category"`
	Input           string     `json:"input,omitempty"`
	Prompt          string     `json:"prompt,omitempty"`
	AudioFile       string     `json:"audioFile,omitempty"`
	RequiresFixture bool       `json:"requiresFixture,omitempty"`
	Verify          VerifySpec `json:"verify"`
	MaxToolCalls    int        `json:"maxToolCalls,omitempty"`
}

// TaskFile is the JSON schema for a benchmark suite.
type TaskFile struct {
	Version int    `json:"version"`
	Name    string `json:"name"`
	BaseDir string `json:"-"`
	Tasks   []Task `json:"tasks"`
}

// LoadTasks reads and validates a task file. Relative audio paths resolve
// against the directory containing the task file.
func LoadTasks(path string) (TaskFile, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return TaskFile{}, err
	}
	data, err := os.ReadFile(abs)
	if err != nil {
		return TaskFile{}, err
	}
	var file TaskFile
	if err := json.Unmarshal(data, &file); err != nil {
		return TaskFile{}, fmt.Errorf("parse task file: %w", err)
	}
	file.BaseDir = filepath.Dir(abs)
	if err := ValidateTasks(file); err != nil {
		return TaskFile{}, err
	}
	return file, nil
}

// ValidateTasks checks structural requirements before a benchmark run.
func ValidateTasks(file TaskFile) error {
	if file.Version != 1 {
		return fmt.Errorf("unsupported task file version %d (want 1)", file.Version)
	}
	if strings.TrimSpace(file.Name) == "" {
		return fmt.Errorf("task file name is required")
	}
	if len(file.Tasks) == 0 {
		return fmt.Errorf("task file contains no tasks")
	}
	seen := map[string]bool{}
	for i, task := range file.Tasks {
		prefix := fmt.Sprintf("task[%d]", i)
		if task.ID == "" {
			return fmt.Errorf("%s: id is required", prefix)
		}
		if seen[task.ID] {
			return fmt.Errorf("%s: duplicate id %q", prefix, task.ID)
		}
		seen[task.ID] = true
		if strings.TrimSpace(task.Category) == "" {
			return fmt.Errorf("%s (%s): category is required", prefix, task.ID)
		}
		input := strings.ToLower(strings.TrimSpace(task.Input))
		if input == "" {
			input = "text"
		}
		switch input {
		case "text":
			if strings.TrimSpace(task.Prompt) == "" {
				return fmt.Errorf("%s (%s): text task requires prompt", prefix, task.ID)
			}
		case "audio":
			if strings.TrimSpace(task.AudioFile) == "" {
				return fmt.Errorf("%s (%s): audio task requires audioFile", prefix, task.ID)
			}
		default:
			return fmt.Errorf("%s (%s): unsupported input %q", prefix, task.ID, task.Input)
		}
		if task.MaxToolCalls < 0 {
			return fmt.Errorf("%s (%s): maxToolCalls must not be negative", prefix, task.ID)
		}
		if err := validateVerify(task.Verify); err != nil {
			return fmt.Errorf("%s (%s): %w", prefix, task.ID, err)
		}
		if task.Verify.Type == VerifyFixtureEvents && !task.RequiresFixture {
			return fmt.Errorf("%s (%s): fixture_events verification requires requiresFixture=true", prefix, task.ID)
		}
	}
	return nil
}

func validateVerify(spec VerifySpec) error {
	switch spec.Type {
	case VerifyFixtureEvents:
		if len(spec.FixtureEvents) == 0 {
			return fmt.Errorf("fixture_events verification requires fixtureEvents")
		}
	case VerifyOutputAny, VerifyOutputAll:
		if len(spec.Keywords) == 0 {
			return fmt.Errorf("%s verification requires keywords", spec.Type)
		}
	case VerifyTools:
		if len(spec.RequiredTools) == 0 && len(spec.ForbiddenTools) == 0 {
			return fmt.Errorf("tools verification requires requiredTools or forbiddenTools")
		}
	case VerifyAudioOutput:
		// minOutputAudioMs is optional; >0 wins over a simple >0 byte check.
	case "":
		return fmt.Errorf("verify.type is required")
	default:
		return fmt.Errorf("unsupported verify.type %q", spec.Type)
	}
	for _, list := range []struct {
		name    string
		entries []string
	}{
		{"fixtureEvents", spec.FixtureEvents},
		{"keywords", spec.Keywords},
		{"requiredTools", spec.RequiredTools},
		{"forbiddenTools", spec.ForbiddenTools},
	} {
		for _, entry := range list.entries {
			if strings.TrimSpace(entry) == "" {
				return fmt.Errorf("%s must not contain empty or whitespace-only entries", list.name)
			}
		}
	}
	if spec.MinOutputAudioMs < 0 {
		return fmt.Errorf("minOutputAudioMs must not be negative")
	}
	return nil
}

// FilterTasks restricts a task file to the requested task ids while preserving
// the canonical task order. An empty selection returns the file unchanged.
func FilterTasks(file TaskFile, only []string) (TaskFile, error) {
	if len(only) == 0 {
		return file, nil
	}
	wanted := make(map[string]bool)
	for _, raw := range only {
		for _, part := range strings.Split(raw, ",") {
			id := strings.TrimSpace(part)
			if id != "" {
				wanted[id] = true
			}
		}
	}
	if len(wanted) == 0 {
		return file, nil
	}
	known := make(map[string]bool, len(file.Tasks))
	for _, task := range file.Tasks {
		known[task.ID] = true
	}
	for id := range wanted {
		if !known[id] {
			return TaskFile{}, fmt.Errorf("unknown task id %q", id)
		}
	}
	filtered := file
	filtered.Tasks = nil
	for _, task := range file.Tasks {
		if wanted[task.ID] {
			filtered.Tasks = append(filtered.Tasks, task)
		}
	}
	return filtered, nil
}

// EffectiveInput returns "text" or "audio".
func (t Task) EffectiveInput() string {
	input := strings.ToLower(strings.TrimSpace(t.Input))
	if input == "" {
		return "text"
	}
	return input
}

// ResolveAudioPath returns the absolute audio file path for an audio task.
func (t Task) ResolveAudioPath(baseDir string) string {
	if filepath.IsAbs(t.AudioFile) {
		return t.AudioFile
	}
	return filepath.Join(baseDir, t.AudioFile)
}
