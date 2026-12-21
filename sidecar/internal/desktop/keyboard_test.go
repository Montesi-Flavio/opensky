package desktop

import (
	"testing"
	"time"
)

func TestKeyboardActivityInterrupts(t *testing.T) {
	started := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	if KeyboardActivityInterrupts(time.Time{}, started) {
		t.Fatal("zero activity must not interrupt")
	}
	if KeyboardActivityInterrupts(started.Add(-500*time.Millisecond), started) {
		t.Fatal("activity outside the recent window must not interrupt")
	}
	if !KeyboardActivityInterrupts(started.Add(-100*time.Millisecond), started) {
		t.Fatal("recent physical key before start must interrupt")
	}
	if !KeyboardActivityInterrupts(started, started) {
		t.Fatal("physical key at start must interrupt")
	}
	if !KeyboardActivityInterrupts(started.Add(50*time.Millisecond), started) {
		t.Fatal("physical key during action must interrupt")
	}
}
