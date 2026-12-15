package store

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFileJournalAppendClose(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "run.jsonl")
	journal, err := NewFileJournal(path)
	if err != nil {
		t.Fatalf("NewFileJournal(): %v", err)
	}

	e1 := map[string]any{"type": "state", "state": "planning"}
	e2 := map[string]any{"type": "run_end", "finishReason": "done"}
	if err := journal.Append(e1); err != nil {
		t.Fatalf("Append e1: %v", err)
	}
	if err := journal.Append(e2); err != nil {
		t.Fatalf("Append e2: %v", err)
	}
	if err := journal.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}

	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d lines, want 2: %q", len(lines), string(data))
	}
	var got map[string]any
	if err := json.Unmarshal([]byte(lines[0]), &got); err != nil {
		t.Fatalf("unmarshal line 0: %v", err)
	}
	if got["type"] != "state" || got["state"] != "planning" {
		t.Fatalf("unexpected line 0: %#v", got)
	}
	if err := json.Unmarshal([]byte(lines[1]), &got); err != nil {
		t.Fatalf("unmarshal line 1: %v", err)
	}
	if got["type"] != "run_end" || got["finishReason"] != "done" {
		t.Fatalf("unexpected line 1: %#v", got)
	}

	if err := journal.Append(e1); err == nil {
		t.Fatal("Append after Close returned nil error")
	}
	if err := journal.Close(); err != nil {
		t.Fatalf("second Close: %v", err)
	}
}

func TestMemoryJournalEntriesAreCopies(t *testing.T) {
	journal := NewMemoryJournal()
	if err := journal.Append(map[string]any{"type": "state"}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	entries := journal.Entries()
	if len(entries) != 1 {
		t.Fatalf("got %d entries, want 1", len(entries))
	}
	entries[0][0] = 'x'
	fresh := journal.Entries()
	if string(fresh[0][0:1]) == "x" {
		t.Fatal("Entries returned an alias to internal storage")
	}
}

func TestMultiJournalWritesAll(t *testing.T) {
	first := NewMemoryJournal()
	second := NewMemoryJournal()
	multi := NewMultiJournal(first, nil, second)
	if err := multi.Append(map[string]any{"type": "state"}); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if len(first.Entries()) != 1 || len(second.Entries()) != 1 {
		t.Fatalf("entries first=%d second=%d, want 1 each", len(first.Entries()), len(second.Entries()))
	}
	if err := multi.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
}
