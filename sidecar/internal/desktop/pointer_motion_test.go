package desktop

import (
	"context"
	"errors"
	"testing"
	"time"
)

type fakePointerDriver struct {
	x, y                 int
	ok                   bool
	posCalls             int
	moves                int
	dragMoves            int
	deviateAfterMoves    int
	deviateAfterDragMove int
	downCalls            int
	upCalls              int
	button               string
	releaseX             int
	releaseY             int
}

func (f *fakePointerDriver) Position() (int, int, bool) {
	f.posCalls++
	if !f.ok {
		return 0, 0, false
	}
	if f.deviateAfterMoves > 0 && f.moves >= f.deviateAfterMoves {
		return f.x + 100, f.y + 100, true
	}
	if f.deviateAfterDragMove > 0 && f.dragMoves >= f.deviateAfterDragMove {
		return f.x + 100, f.y + 100, true
	}
	return f.x, f.y, true
}

func (f *fakePointerDriver) MoveTo(x, y int) error {
	f.moves++
	f.x, f.y = x, y
	return nil
}

func (f *fakePointerDriver) DragTo(_ string, x, y int) error {
	f.dragMoves++
	f.x, f.y = x, y
	return nil
}

func (f *fakePointerDriver) ButtonDown(button string, x, y int) error {
	f.downCalls++
	f.button = button
	f.x, f.y = x, y
	return nil
}

func (f *fakePointerDriver) ButtonUp(button string, x, y int) error {
	f.upCalls++
	f.button = button
	f.releaseX, f.releaseY = x, y
	return nil
}

func TestPointerEasingEndpointsAndMonotonicity(t *testing.T) {
	if got := easeOutCubic(0); got != 0 {
		t.Fatalf("easeOutCubic(0) = %v, want 0", got)
	}
	if got := easeOutCubic(1); got != 1 {
		t.Fatalf("easeOutCubic(1) = %v, want 1", got)
	}
	if got := easeInOutCubic(0); got != 0 {
		t.Fatalf("easeInOutCubic(0) = %v, want 0", got)
	}
	if got := easeInOutCubic(0.5); got != 0.5 {
		t.Fatalf("easeInOutCubic(0.5) = %v, want 0.5", got)
	}
	if got := easeInOutCubic(1); got != 1 {
		t.Fatalf("easeInOutCubic(1) = %v, want 1", got)
	}
	prevOut := -1.0
	prevInOut := -1.0
	for i := 0; i <= 20; i++ {
		x := float64(i) / 20
		out := easeOutCubic(x)
		inOut := easeInOutCubic(x)
		if out < prevOut || out < 0 || out > 1 {
			t.Fatalf("easeOutCubic(%v) not monotonic in [0,1]: %v after %v", x, out, prevOut)
		}
		if inOut < prevInOut || inOut < 0 || inOut > 1 {
			t.Fatalf("easeInOutCubic(%v) not monotonic in [0,1]: %v after %v", x, inOut, prevInOut)
		}
		prevOut = out
		prevInOut = inOut
	}
}

func TestGlidePointerNormalAndTakeover(t *testing.T) {
	normal := &fakePointerDriver{x: 100, y: 100, ok: true}
	if err := GlidePointer(context.Background(), normal, 1000, 800, 20*time.Millisecond); err != nil {
		t.Fatalf("normal glide failed: %v", err)
	}
	if normal.x != 1000 || normal.y != 800 {
		t.Fatalf("cursor = (%d,%d), want target (1000,800)", normal.x, normal.y)
	}
	if normal.moves < 4 {
		t.Fatalf("moves = %d, want at least 4 eased steps", normal.moves)
	}

	hijacked := &fakePointerDriver{x: 100, y: 100, ok: true, deviateAfterMoves: 1}
	err := GlidePointer(context.Background(), hijacked, 1000, 800, 20*time.Millisecond)
	if !errors.Is(err, ErrUserTakeover) {
		t.Fatalf("glide error = %v, want ErrUserTakeover", err)
	}
	if hijacked.moves != 1 {
		t.Fatalf("moves after takeover = %d, want 1", hijacked.moves)
	}
}

func TestGlidePointerWithoutCursorInfoSkipsTakeover(t *testing.T) {
	driver := &fakePointerDriver{ok: false}
	if err := GlidePointer(context.Background(), driver, 1000, 800, 20*time.Millisecond); err != nil {
		t.Fatalf("glide without cursor info failed: %v", err)
	}
	if driver.moves != 1 || driver.x != 1000 || driver.y != 800 {
		t.Fatalf("expected direct move to target, got moves=%d cursor=(%d,%d)", driver.moves, driver.x, driver.y)
	}
}

func TestDragPointerNormalPath(t *testing.T) {
	driver := &fakePointerDriver{x: 100, y: 100, ok: true}
	if err := DragPointer(context.Background(), driver, 100, 100, 900, 700, "left", 60, 0); err != nil {
		t.Fatalf("normal drag failed: %v", err)
	}
	if driver.downCalls != 1 || driver.upCalls != 1 || driver.button != "left" {
		t.Fatalf("down=%d up=%d button=%q", driver.downCalls, driver.upCalls, driver.button)
	}
	if driver.x != 900 || driver.y != 700 {
		t.Fatalf("cursor = (%d,%d), want end (900,700)", driver.x, driver.y)
	}
	if driver.releaseX != 900 || driver.releaseY != 700 {
		t.Fatalf("release at (%d,%d), want end (900,700)", driver.releaseX, driver.releaseY)
	}
}

func TestDragPointerReleasesButtonOnTakeover(t *testing.T) {
	driver := &fakePointerDriver{x: 100, y: 100, ok: true, deviateAfterDragMove: 1}
	err := DragPointer(context.Background(), driver, 100, 100, 900, 700, "left", 60, 0)
	if !errors.Is(err, ErrUserTakeover) {
		t.Fatalf("drag error = %v, want ErrUserTakeover", err)
	}
	if driver.downCalls != 1 || driver.upCalls != 1 {
		t.Fatalf("down=%d up=%d, want 1 each (takeover must release the button)", driver.downCalls, driver.upCalls)
	}
	if driver.dragMoves > 1 {
		t.Fatalf("drag moves after takeover = %d, want 1", driver.dragMoves)
	}
}

func TestDragPointerTakeoverDuringPreGlideNeverPressesButton(t *testing.T) {
	driver := &fakePointerDriver{x: 100, y: 100, ok: true, deviateAfterMoves: 1}
	err := DragPointer(context.Background(), driver, 800, 600, 900, 700, "left", 60, 20)
	if !errors.Is(err, ErrUserTakeover) {
		t.Fatalf("pre-glide error = %v, want ErrUserTakeover", err)
	}
	if driver.downCalls != 0 || driver.upCalls != 0 {
		t.Fatal("takeover during pre-glide must not press or release the button")
	}
}

func TestDragPointerFinalVerificationTakeoverReleasesButton(t *testing.T) {
	// duration 60ms -> 8 drag steps; deviate when the final step is verified.
	driver := &fakePointerDriver{x: 100, y: 100, ok: true, deviateAfterDragMove: 8}
	err := DragPointer(context.Background(), driver, 100, 100, 900, 700, "left", 60, 0)
	if !errors.Is(err, ErrUserTakeover) {
		t.Fatalf("final verify error = %v, want ErrUserTakeover", err)
	}
	if driver.downCalls != 1 || driver.upCalls != 1 {
		t.Fatalf("down=%d up=%d, want 1 each", driver.downCalls, driver.upCalls)
	}
}

type recordingPointerDriver struct {
	*fakePointerDriver
	visited []ScreenPoint
}

func (r *recordingPointerDriver) DragTo(button string, x, y int) error {
	r.visited = append(r.visited, ScreenPoint{X: x, Y: y})
	return r.fakePointerDriver.DragTo(button, x, y)
}

func TestDragPointerPathVisitsEveryWaypointInOrder(t *testing.T) {
	driver := &recordingPointerDriver{fakePointerDriver: &fakePointerDriver{x: 100, y: 100, ok: true}}
	path := []ScreenPoint{{100, 100}, {300, 100}, {300, 300}, {100, 300}, {100, 100}}
	if err := DragPointerPath(context.Background(), driver, path, "left", 200, 0); err != nil {
		t.Fatalf("path drag failed: %v", err)
	}
	if driver.downCalls != 1 || driver.upCalls != 1 || driver.releaseX != 100 || driver.releaseY != 100 {
		t.Fatalf("down=%d up=%d release=(%d,%d)", driver.downCalls, driver.upCalls, driver.releaseX, driver.releaseY)
	}
	next := 1
	prev := path[0]
	for _, point := range driver.visited {
		if dx, dy := point.X-prev.X, point.Y-prev.Y; dx*dx+dy*dy > 13*13 {
			t.Fatalf("step from %v to %v is longer than 13 px", prev, point)
		}
		if next < len(path) && point == path[next] {
			next++
		}
		prev = point
	}
	if next != len(path) {
		t.Fatalf("visited %d of %d waypoints in order: %v", next, len(path), driver.visited)
	}
}

func TestDragPointerPathReleasesButtonOnTakeover(t *testing.T) {
	driver := &fakePointerDriver{x: 100, y: 100, ok: true, deviateAfterDragMove: 5}
	path := []ScreenPoint{{100, 100}, {500, 100}, {500, 500}}
	err := DragPointerPath(context.Background(), driver, path, "left", 200, 0)
	if !errors.Is(err, ErrUserTakeover) {
		t.Fatalf("err = %v, want ErrUserTakeover", err)
	}
	if driver.downCalls != 1 || driver.upCalls != 1 {
		t.Fatalf("down=%d up=%d, want the held button released", driver.downCalls, driver.upCalls)
	}
}

func TestDragPointerPathRejectsBadPaths(t *testing.T) {
	driver := &fakePointerDriver{ok: true}
	if err := DragPointerPath(context.Background(), driver, []ScreenPoint{{1, 1}}, "left", 200, 0); err == nil {
		t.Fatal("single-point path should fail")
	}
	long := make([]ScreenPoint, MaxDragPathPoints+1)
	if err := DragPointerPath(context.Background(), driver, long, "left", 200, 0); err == nil {
		t.Fatal("over-long path should fail")
	}
	if driver.downCalls != 0 {
		t.Fatal("a rejected path must not press the button")
	}
}
