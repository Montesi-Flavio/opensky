package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestRunMetaWriteReadListAndClear(t *testing.T) {
	runsDir := filepath.Join(t.TempDir(), "runs")
	base := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	for i, id := range []string{"run_old", "run_new", "run_mid"} {
		dir := filepath.Join(runsDir, id)
		finished := base.Add(time.Duration(i) * time.Minute)
		meta := RunMeta{
			RunID:        id,
			TaskID:       "task_1",
			Text:         "do " + id,
			StartedAt:    base.Add(time.Duration(i) * time.Minute),
			FinishedAt:   &finished,
			FinishReason: "done",
			Summary:      "summary",
		}
		if err := WriteRunMeta(dir, meta); err != nil {
			t.Fatalf("WriteRunMeta(%s): %v", id, err)
		}
	}
	// Corrupt and metadata-less directories must be skipped.
	if err := os.MkdirAll(filepath.Join(runsDir, "corrupt"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(runsDir, "corrupt", "run.json"), []byte("{bad"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(runsDir, "legacy"), 0o755); err != nil {
		t.Fatal(err)
	}

	meta, err := ReadRunMeta(filepath.Join(runsDir, "run_mid"))
	if err != nil {
		t.Fatalf("ReadRunMeta(): %v", err)
	}
	if meta.RunID != "run_mid" || meta.Text != "do run_mid" || meta.FinishReason != "done" {
		t.Fatalf("meta = %+v", meta)
	}

	runs, err := ListRuns(runsDir, 0)
	if err != nil {
		t.Fatalf("ListRuns(): %v", err)
	}
	if len(runs) != 3 {
		t.Fatalf("runs len = %d: %+v", len(runs), runs)
	}
	// i=2 (run_mid) has the latest StartedAt, then i=1 (run_new), then i=0 (run_old).
	wantOrder := []string{"run_mid", "run_new", "run_old"}
	for i, want := range wantOrder {
		if runs[i].RunID != want {
			t.Fatalf("runs[%d] = %q, want %q", i, runs[i].RunID, want)
		}
	}
	limited, err := ListRuns(runsDir, 2)
	if err != nil || len(limited) != 2 || limited[0].RunID != "run_mid" {
		t.Fatalf("limited runs = %+v err=%v", limited, err)
	}

	// Journal events are raw JSON lines; invalid lines are skipped.
	journal := filepath.Join(runsDir, "run_mid", "journal.jsonl")
	lines := `{"type":"state","state":"planning"}` + "\n" + `{bad` + "\n" + `{"type":"run_end","finishReason":"done"}` + "\n"
	if err := os.WriteFile(journal, []byte(lines), 0o644); err != nil {
		t.Fatal(err)
	}
	events, err := ReadRunEvents(filepath.Join(runsDir, "run_mid"))
	if err != nil {
		t.Fatalf("ReadRunEvents(): %v", err)
	}
	if len(events) != 2 || !json.Valid(events[0]) || !json.Valid(events[1]) {
		t.Fatalf("events = %s", events)
	}

	// Clear removes only directories with run.json (legacy dirs stay).
	if err := ClearRuns(runsDir); err != nil {
		t.Fatalf("ClearRuns(): %v", err)
	}
	if _, err := os.Stat(filepath.Join(runsDir, "run_mid")); !os.IsNotExist(err) {
		t.Fatalf("run_mid should be removed, err=%v", err)
	}
	if _, err := os.Stat(filepath.Join(runsDir, "legacy")); err != nil {
		t.Fatalf("legacy dir should remain: %v", err)
	}
	runs, err = ListRuns(runsDir, 0)
	if err != nil || len(runs) != 0 {
		t.Fatalf("runs after clear = %+v err=%v", runs, err)
	}
}

func TestValidRunID(t *testing.T) {
	valid := []string{"task_1-1765", "run.mid", "A_b-9"}
	for _, id := range valid {
		if !ValidRunID(id) {
			t.Errorf("ValidRunID(%q) = false", id)
		}
	}
	invalid := []string{"", ".", "..", "../escape", "a/b", `a\b`, "run id", "run:1"}
	for _, id := range invalid {
		if ValidRunID(id) {
			t.Errorf("ValidRunID(%q) = true", id)
		}
	}
}

func TestClearRunsSkipsKeptRuns(t *testing.T) {
	runsDir := t.TempDir()
	for _, id := range []string{"run_active", "run_done"} {
		if err := WriteRunMeta(filepath.Join(runsDir, id), RunMeta{RunID: id}); err != nil {
			t.Fatal(err)
		}
	}
	if err := ClearRuns(runsDir, "run_active"); err != nil {
		t.Fatalf("ClearRuns(): %v", err)
	}
	if _, err := os.Stat(filepath.Join(runsDir, "run_active", "run.json")); err != nil {
		t.Fatalf("kept run should remain: %v", err)
	}
	if _, err := os.Stat(filepath.Join(runsDir, "run_done")); !os.IsNotExist(err) {
		t.Fatalf("run_done should be removed, err=%v", err)
	}
}
