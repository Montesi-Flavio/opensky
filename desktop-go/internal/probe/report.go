// Package probe provides the JSON report shared by the Phase 0 probes.
package probe

import (
	"encoding/json"
	"io"
	"time"
)

// Report is one probe result written as JSON on stdout.
type Report struct {
	Probe      string         `json:"probe"`
	OK         bool           `json:"ok"`
	DurationMs int64          `json:"durationMs"`
	Details    map[string]any `json:"details,omitempty"`
	Error      string         `json:"error,omitempty"`

	started time.Time
}

func New(name string) *Report {
	return &Report{
		Probe:   name,
		OK:      true,
		Details: map[string]any{},
		started: time.Now(),
	}
}

func (r *Report) Set(key string, value any) {
	if r == nil {
		return
	}
	if r.Details == nil {
		r.Details = map[string]any{}
	}
	r.Details[key] = value
}

func (r *Report) Fail(err error) {
	if r == nil || err == nil {
		return
	}
	r.OK = false
	r.Error = err.Error()
}

func (r *Report) Finish() {
	if r == nil {
		return
	}
	r.DurationMs = time.Since(r.started).Milliseconds()
}

func (r *Report) Write(w io.Writer) error {
	if r == nil {
		return nil
	}
	r.Finish()
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	return enc.Encode(r)
}
