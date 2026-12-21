//go:build windows

package windows

import (
	"testing"
	"time"
)

func TestKeyboardHookRecordsOnlyPhysicalKeyDowns(t *testing.T) {
	lastPhysicalKeyUnixNano.Store(0)
	noteKeyboardHookEvent(wmKeyDown, llkhfInjected)
	if lastPhysicalKeyUnixNano.Load() != 0 {
		t.Fatal("injected keydown must not count as user takeover")
	}
	noteKeyboardHookEvent(wmKeyDown, llkhfLowerILInjected)
	if lastPhysicalKeyUnixNano.Load() != 0 {
		t.Fatal("lower-integrity injected keydown must not count as user takeover")
	}
	noteKeyboardHookEvent(0x0101, 0)
	if lastPhysicalKeyUnixNano.Load() != 0 {
		t.Fatal("keyup must not count as user takeover")
	}
	before := time.Now().Add(-time.Second).UnixNano()
	noteKeyboardHookEvent(wmKeyDown, 0)
	if got := lastPhysicalKeyUnixNano.Load(); got <= before {
		t.Fatalf("physical keydown was not recorded: got %d, before %d", got, before)
	}
	after := lastPhysicalKeyUnixNano.Load()
	noteKeyboardHookEvent(wmSysKeyDown, 0)
	if got := lastPhysicalKeyUnixNano.Load(); got < after {
		t.Fatalf("system keydown should update timestamp: got %d, after %d", got, after)
	}
}
