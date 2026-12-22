package store

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"time"
)

const (
	DefaultRunListLimit = 50
	MaxRunListLimit     = 200
)

// RunMeta is persisted as run.json inside each run directory.
type RunMeta struct {
	RunID        string     `json:"runId"`
	TaskID       string     `json:"taskId"`
	Text         string     `json:"text"`
	StartedAt    time.Time  `json:"startedAt"`
	FinishedAt   *time.Time `json:"finishedAt,omitempty"`
	FinishReason string     `json:"finishReason,omitempty"`
	Summary      string     `json:"summary,omitempty"`
	Error        string     `json:"error,omitempty"`
	Iterations   int        `json:"iterations,omitempty"`
	Policy       string     `json:"policy,omitempty"`
	Mode         string     `json:"mode,omitempty"`
	Model        string     `json:"model,omitempty"`
	// ContinuedFrom is the run whose conversation this one carries on.
	ContinuedFrom string `json:"continuedFrom,omitempty"`
}

// WriteRunMeta atomically writes run.json in runDir.
func WriteRunMeta(runDir string, meta RunMeta) error {
	if err := os.MkdirAll(runDir, 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	temp := filepath.Join(runDir, ".run.json.tmp")
	if err := os.WriteFile(temp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(temp, filepath.Join(runDir, "run.json")); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

// ReadRunMeta reads run.json from runDir.
func ReadRunMeta(runDir string) (RunMeta, error) {
	data, err := os.ReadFile(filepath.Join(runDir, "run.json"))
	if err != nil {
		return RunMeta{}, err
	}
	var meta RunMeta
	if err := json.Unmarshal(data, &meta); err != nil {
		return RunMeta{}, err
	}
	if meta.RunID == "" {
		meta.RunID = filepath.Base(runDir)
	}
	return meta, nil
}

// ListRuns returns run metadata sorted newest-first, skipping corrupt entries.
func ListRuns(runsDir string, limit int) ([]RunMeta, error) {
	if limit <= 0 {
		limit = DefaultRunListLimit
	}
	if limit > MaxRunListLimit {
		limit = MaxRunListLimit
	}
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []RunMeta{}, nil
		}
		return nil, err
	}
	metas := make([]RunMeta, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() {
			continue
		}
		meta, err := ReadRunMeta(filepath.Join(runsDir, entry.Name()))
		if err != nil {
			continue
		}
		metas = append(metas, meta)
	}
	sort.SliceStable(metas, func(i, j int) bool {
		if metas[i].StartedAt.Equal(metas[j].StartedAt) {
			return metas[i].RunID > metas[j].RunID
		}
		return metas[i].StartedAt.After(metas[j].StartedAt)
	})
	if len(metas) > limit {
		metas = metas[:limit]
	}
	return metas, nil
}

// ReadRunEvents reads journal.jsonl into raw JSON event lines.
func ReadRunEvents(runDir string) ([]json.RawMessage, error) {
	data, err := os.ReadFile(filepath.Join(runDir, "journal.jsonl"))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return []json.RawMessage{}, nil
		}
		return nil, err
	}
	events := make([]json.RawMessage, 0)
	for _, line := range bytes.Split(data, []byte{'\n'}) {
		trimmed := bytes.TrimSpace(line)
		if len(trimmed) == 0 || !json.Valid(trimmed) {
			continue
		}
		events = append(events, append(json.RawMessage(nil), trimmed...))
	}
	return events, nil
}

// ClearRuns deletes run directories that contain a run.json metadata file.
// Directories named in keep (for example the run still in progress) are left
// alone.
func ClearRuns(runsDir string, keep ...string) error {
	entries, err := os.ReadDir(runsDir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	for _, entry := range entries {
		if !entry.IsDir() || slices.Contains(keep, entry.Name()) {
			continue
		}
		dir := filepath.Join(runsDir, entry.Name())
		if _, err := os.Stat(filepath.Join(dir, "run.json")); err != nil {
			continue
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	return nil
}

// ValidRunID rejects path separators and traversal components.
func ValidRunID(runID string) bool {
	if runID == "" || runID == "." || runID == ".." {
		return false
	}
	for _, r := range runID {
		if (r >= 'a' && r <= 'z') || (r >= 'A' && r <= 'Z') || (r >= '0' && r <= '9') || r == '.' || r == '_' || r == '-' {
			continue
		}
		return false
	}
	return true
}
