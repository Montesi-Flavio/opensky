package store

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// Journal records run events as JSONL for audit and replay.
type Journal interface {
	Append(v any) error
	Close() error
}

type FileJournal struct {
	mu     sync.Mutex
	file   *os.File
	closed bool
}

func NewFileJournal(path string) (*FileJournal, error) {
	if path == "" {
		return nil, errors.New("journal path is empty")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o644)
	if err != nil {
		return nil, err
	}
	return &FileJournal{file: f}, nil
}

func (j *FileJournal) Append(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	line = append(line, '\n')

	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed || j.file == nil {
		return errors.New("journal is closed")
	}
	_, err = j.file.Write(line)
	return err
}

func (j *FileJournal) Close() error {
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.closed || j.file == nil {
		return nil
	}
	j.closed = true
	err := j.file.Close()
	j.file = nil
	return err
}

// MemoryJournal is an in-memory JSONL journal used by tests.
type MemoryJournal struct {
	mu      sync.Mutex
	entries [][]byte
}

func NewMemoryJournal() *MemoryJournal {
	return &MemoryJournal{}
}

func (j *MemoryJournal) Append(v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	j.entries = append(j.entries, append([]byte(nil), line...))
	return nil
}

func (j *MemoryJournal) Close() error {
	return nil
}

func (j *MemoryJournal) Entries() [][]byte {
	j.mu.Lock()
	defer j.mu.Unlock()
	out := make([][]byte, len(j.entries))
	for i, entry := range j.entries {
		out[i] = append([]byte(nil), entry...)
	}
	return out
}

// MultiJournal writes each entry to every configured journal.
type MultiJournal struct {
	journals []Journal
}

func NewMultiJournal(journals ...Journal) *MultiJournal {
	filtered := make([]Journal, 0, len(journals))
	for _, journal := range journals {
		if journal != nil {
			filtered = append(filtered, journal)
		}
	}
	return &MultiJournal{journals: filtered}
}

func (j *MultiJournal) Append(v any) error {
	var firstErr error
	for _, journal := range j.journals {
		if err := journal.Append(v); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (j *MultiJournal) Close() error {
	var firstErr error
	for _, journal := range j.journals {
		if err := journal.Close(); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}
