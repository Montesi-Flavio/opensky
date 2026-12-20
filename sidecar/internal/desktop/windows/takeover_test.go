//go:build windows

package windows

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

type fakePointer struct {
	cursorX  int
	cursorY  int
	cursorOK bool
	width    int
	height   int
	sent     []input
	moves    int
	sleeps   int
	onSleep  func(*fakePointer, int)
}

func (f *fakePointer) ops() pointerOps {
	return pointerOps{
		cursor: func() (int, int, bool) {
			return f.cursorX, f.cursorY, f.cursorOK
		},
		bounds: func() (int, int, int, int, error) {
			return 0, 0, f.width, f.height, nil
		},
		send: func(inputs []input) error {
			for _, in := range inputs {
				f.sent = append(f.sent, in)
				if in.Type == inputTypeMouse && in.Mi.Flags&mouseEventMove != 0 && in.Mi.Flags&mouseEventAbsolute != 0 {
					f.moves++
					f.cursorX = int(in.Mi.DX)
					f.cursorY = int(in.Mi.DY)
				}
			}
			return nil
		},
		sleep: func(ctx context.Context, _ time.Duration) error {
			f.sleeps++
			if f.onSleep != nil {
				f.onSleep(f, f.sleeps)
			}
			return ctx.Err()
		},
	}
}

func (f *fakePointer) countFlag(flag uint32) int {
	count := 0
	for _, in := range f.sent {
		if in.Type == inputTypeMouse && in.Mi.Flags == flag {
			count++
		}
	}
	return count
}

func deviateFar(f *fakePointer) {
	f.cursorX += 12000
	f.cursorY += 12000
}

func TestMovePointerDetectsUserTakeover(t *testing.T) {
	f := &fakePointer{
		cursorX:  1000,
		cursorY:  1000,
		cursorOK: true,
		width:    1920,
		height:   1080,
	}
	f.onSleep = func(fp *fakePointer, count int) {
		if count == 1 {
			deviateFar(fp)
		}
	}
	err := movePointerToWithOps(context.Background(), f.ops(), 10000, 8000, 180*time.Millisecond)
	if !errors.Is(err, desktop.ErrUserTakeover) {
		t.Fatalf("movePointer error = %v, want ErrUserTakeover", err)
	}
	if f.moves != 1 {
		t.Fatalf("moves after takeover = %d, want 1 (must stop immediately)", f.moves)
	}
}

func TestMovePointerNormalPathDoesNotTriggerTakeover(t *testing.T) {
	f := &fakePointer{
		cursorX:  1000,
		cursorY:  1000,
		cursorOK: true,
		width:    1920,
		height:   1080,
	}
	err := movePointerToWithOps(context.Background(), f.ops(), 10000, 8000, 180*time.Millisecond)
	if err != nil {
		t.Fatalf("movePointer normal path failed: %v", err)
	}
	if f.cursorX != 10000 || f.cursorY != 8000 {
		t.Fatalf("cursor = (%d,%d), want target (10000,8000)", f.cursorX, f.cursorY)
	}
	if f.moves < 4 {
		t.Fatalf("moves = %d, want at least 4 eased steps", f.moves)
	}
}

func TestMovePointerWithoutCursorInfoSkipsTakeover(t *testing.T) {
	f := &fakePointer{cursorOK: false, width: 1920, height: 1080}
	err := movePointerToWithOps(context.Background(), f.ops(), 10000, 8000, 180*time.Millisecond)
	if err != nil {
		t.Fatalf("movePointer without cursor info failed: %v", err)
	}
	if f.moves != 1 || f.cursorX != 10000 || f.cursorY != 8000 {
		t.Fatalf("expected direct move to target, got moves=%d cursor=(%d,%d)", f.moves, f.cursorX, f.cursorY)
	}
}

func TestDragReleasesButtonOnUserTakeover(t *testing.T) {
	f := &fakePointer{
		cursorX:  1000,
		cursorY:  1000,
		cursorOK: true,
		width:    1920,
		height:   1080,
	}
	f.onSleep = func(fp *fakePointer, count int) {
		if count == 1 {
			deviateFar(fp)
		}
	}
	err := dragBetweenWithOps(
		context.Background(), f.ops(),
		1000, 1000, 9000, 7000,
		mouseEventLeftDown, mouseEventLeftUp,
		120, 0,
	)
	if !errors.Is(err, desktop.ErrUserTakeover) {
		t.Fatalf("drag error = %v, want ErrUserTakeover", err)
	}
	if f.countFlag(mouseEventLeftDown) != 1 {
		t.Fatalf("button down sends = %d, want 1", f.countFlag(mouseEventLeftDown))
	}
	if f.countFlag(mouseEventLeftUp) != 1 {
		t.Fatalf("button up sends = %d, want 1 (takeover must release the button)", f.countFlag(mouseEventLeftUp))
	}
	if f.moves > 2 {
		t.Fatalf("moves after takeover = %d, want drag stopped promptly", f.moves)
	}
	// The release must happen after the down.
	seenDown := false
	releasedAfterDown := false
	for _, in := range f.sent {
		if in.Type != inputTypeMouse {
			continue
		}
		if in.Mi.Flags == mouseEventLeftDown {
			seenDown = true
		}
		if in.Mi.Flags == mouseEventLeftUp && seenDown {
			releasedAfterDown = true
		}
	}
	if !releasedAfterDown {
		t.Fatal("mouse up was not sent after mouse down")
	}
}

func TestDragTakeoverDuringPreGlideNeverPressesButton(t *testing.T) {
	f := &fakePointer{
		cursorX:  1000,
		cursorY:  1000,
		cursorOK: true,
		width:    1920,
		height:   1080,
	}
	f.onSleep = func(fp *fakePointer, count int) {
		if count == 1 {
			deviateFar(fp)
		}
	}
	err := dragBetweenWithOps(
		context.Background(), f.ops(),
		8000, 6000, 9000, 7000,
		mouseEventLeftDown, mouseEventLeftUp,
		120, 180,
	)
	if !errors.Is(err, desktop.ErrUserTakeover) {
		t.Fatalf("drag pre-glide error = %v, want ErrUserTakeover", err)
	}
	if f.countFlag(mouseEventLeftDown) != 0 || f.countFlag(mouseEventLeftUp) != 0 {
		t.Fatal("takeover during pre-glide must not press or release the mouse button")
	}
}

func TestDragNormalPathPressesAndReleases(t *testing.T) {
	f := &fakePointer{
		cursorX:  1000,
		cursorY:  1000,
		cursorOK: true,
		width:    1920,
		height:   1080,
	}
	err := dragBetweenWithOps(
		context.Background(), f.ops(),
		1000, 1000, 9000, 7000,
		mouseEventLeftDown, mouseEventLeftUp,
		120, 0,
	)
	if err != nil {
		t.Fatalf("drag normal path failed: %v", err)
	}
	if f.countFlag(mouseEventLeftDown) != 1 || f.countFlag(mouseEventLeftUp) != 1 {
		t.Fatalf("down=%d up=%d, want 1 each", f.countFlag(mouseEventLeftDown), f.countFlag(mouseEventLeftUp))
	}
	if f.cursorX != 9000 || f.cursorY != 7000 {
		t.Fatalf("cursor = (%d,%d), want drag end (9000,7000)", f.cursorX, f.cursorY)
	}
}

func TestDragFinalVerificationTakeoverReleasesButton(t *testing.T) {
	f := &fakePointer{
		cursorX:  1000,
		cursorY:  1000,
		cursorOK: true,
		width:    1920,
		height:   1080,
	}
	// duration 120ms -> 8 drag steps, each ends with a sleep; deviate on the
	// final verification sleep so the cursor moved just before mouse-up.
	f.onSleep = func(fp *fakePointer, count int) {
		if count == 8 {
			deviateFar(fp)
		}
	}
	err := dragBetweenWithOps(
		context.Background(), f.ops(),
		1000, 1000, 9000, 7000,
		mouseEventLeftDown, mouseEventLeftUp,
		120, 0,
	)
	if !errors.Is(err, desktop.ErrUserTakeover) {
		t.Fatalf("drag final verify error = %v, want ErrUserTakeover", err)
	}
	if f.countFlag(mouseEventLeftUp) != 1 {
		t.Fatalf("button up sends = %d, want 1", f.countFlag(mouseEventLeftUp))
	}
}
