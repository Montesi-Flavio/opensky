package desktop

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"
)

const (
	pointerFinalVerifyDelay = 6 * time.Millisecond
	pointerRecheckDelay     = 10 * time.Millisecond
)

// PointerDriver is the small platform-specific surface needed by the shared
// eased pointer motion and user-takeover detection. Coordinates are native
// screen pixels/points for the bridge (Windows physical pixels, macOS Quartz
// points, Linux X11 root pixels).
type PointerDriver interface {
	Position() (x int, y int, ok bool)
	MoveTo(x int, y int) error
	DragTo(button string, x int, y int) error
	ButtonDown(button string, x int, y int) error
	ButtonUp(button string, x int, y int) error
}

func easeOutCubic(t float64) float64 {
	return 1 - math.Pow(1-t, 3)
}

func easeInOutCubic(t float64) float64 {
	if t < 0.5 {
		return 4 * t * t * t
	}
	return 1 - math.Pow(-2*t+2, 3)/2
}

func sleepPointerContext(ctx context.Context, delay time.Duration) error {
	if delay <= 0 {
		return ctx.Err()
	}
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

func checkPointerDeviation(driver PointerDriver, expectedX, expectedY int) error {
	actualX, actualY, ok := driver.Position()
	if !ok {
		return nil
	}
	if PointerTakeover(actualX, actualY, expectedX, expectedY) {
		return fmt.Errorf("%w: pointer moved away from the intended path (actual %d,%d expected %d,%d)", ErrUserTakeover, actualX, actualY, expectedX, expectedY)
	}
	return nil
}

// VerifyPointer checks that the real cursor still matches the expected
// position. On first mismatch it waits briefly and rechecks once so transient
// OS cursor lag does not cancel an action, while a real user move persists.
func VerifyPointer(ctx context.Context, driver PointerDriver, expectedX, expectedY int) error {
	err := checkPointerDeviation(driver, expectedX, expectedY)
	if err == nil {
		return nil
	}
	if !errors.Is(err, ErrUserTakeover) {
		return err
	}
	if sleepErr := sleepPointerContext(ctx, pointerRecheckDelay); sleepErr != nil {
		return sleepErr
	}
	return checkPointerDeviation(driver, expectedX, expectedY)
}

// GlidePointer moves the pointer along an ease-out-cubic path to the target and
// verifies each step, including the final position. Deviations return
// ErrUserTakeover.
func GlidePointer(ctx context.Context, driver PointerDriver, targetX, targetY int, duration time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if duration <= 0 {
		return driver.MoveTo(targetX, targetY)
	}
	startX, startY, ok := driver.Position()
	if !ok || (startX == targetX && startY == targetY) {
		return driver.MoveTo(targetX, targetY)
	}
	steps := int(duration / (16 * time.Millisecond))
	if steps < 4 {
		steps = 4
	}
	if steps > 30 {
		steps = 30
	}
	stepDelay := duration / time.Duration(steps)
	for i := 1; i <= steps; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		fraction := easeOutCubic(float64(i) / float64(steps))
		x := startX + int(math.Round(float64(targetX-startX)*fraction))
		y := startY + int(math.Round(float64(targetY-startY)*fraction))
		if err := driver.MoveTo(x, y); err != nil {
			return err
		}
		if i < steps {
			if err := sleepPointerContext(ctx, stepDelay); err != nil {
				return err
			}
			if err := VerifyPointer(ctx, driver, x, y); err != nil {
				return err
			}
		}
	}
	if err := driver.MoveTo(targetX, targetY); err != nil {
		return err
	}
	if err := sleepPointerContext(ctx, pointerFinalVerifyDelay); err != nil {
		return err
	}
	return VerifyPointer(ctx, driver, targetX, targetY)
}

// DragPointer optionally glides to the drag start, presses the button, moves
// along an ease-in-out-cubic path, verifies each step and releases the button.
// Any takeover releases the held button before returning ErrUserTakeover.
func DragPointer(ctx context.Context, driver PointerDriver, startX, startY, endX, endY int, button string, durationMs, glideMs int) error {
	return DragPointerPath(ctx, driver, []ScreenPoint{{X: startX, Y: startY}, {X: endX, Y: endY}}, button, durationMs, glideMs)
}

// ScreenPoint is one native screen point of a drag path (see PointerDriver).
type ScreenPoint struct {
	X int
	Y int
}

// MaxDragPathPoints bounds a drag path (start, waypoints and end together).
const MaxDragPathPoints = 202

// DragPointerPath is DragPointer along a polyline: it presses the button at
// the first point, passes through every following point in order and releases
// at the last one. A two-point path keeps the eased straight drag; longer paths
// (freehand strokes in drawing apps) move at constant speed so curves keep
// their shape. Every step is verified like DragPointer.
func DragPointerPath(ctx context.Context, driver PointerDriver, points []ScreenPoint, button string, durationMs, glideMs int) error {
	duration := durationMs
	if duration == 0 {
		duration = 400
	}
	if duration < 50 || duration > 5000 {
		return fmt.Errorf("desktop: invalid drag duration %d", durationMs)
	}
	if glideMs < 0 || glideMs > 2000 {
		return fmt.Errorf("desktop: invalid drag glide %d", glideMs)
	}
	if len(points) < 2 {
		return errors.New("desktop: a drag needs at least two points")
	}
	if len(points) > MaxDragPathPoints {
		return fmt.Errorf("desktop: a drag path has at most %d points", MaxDragPathPoints)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	start, end := points[0], points[len(points)-1]
	if glideMs > 0 {
		if err := GlidePointer(ctx, driver, start.X, start.Y, time.Duration(glideMs)*time.Millisecond); err != nil {
			return err
		}
	} else if err := driver.MoveTo(start.X, start.Y); err != nil {
		return err
	}
	if err := driver.ButtonDown(button, start.X, start.Y); err != nil {
		return err
	}
	buttonDown := true
	defer func() {
		if buttonDown {
			releaseX, releaseY := end.X, end.Y
			if px, py, ok := driver.Position(); ok {
				releaseX, releaseY = px, py
			}
			_ = driver.ButtonUp(button, releaseX, releaseY)
		}
	}()
	var samples []ScreenPoint
	if len(points) == 2 {
		samples = easedDragSamples(start, end, duration)
	} else {
		samples = polylineDragSamples(points, duration)
	}
	stepDelay := time.Duration(duration) * time.Millisecond / time.Duration(len(samples))
	for i, sample := range samples {
		if err := ctx.Err(); err != nil {
			return err
		}
		if err := driver.DragTo(button, sample.X, sample.Y); err != nil {
			return err
		}
		wait := stepDelay
		if i == len(samples)-1 {
			wait = pointerFinalVerifyDelay
		}
		if err := sleepPointerContext(ctx, wait); err != nil {
			return err
		}
		if err := VerifyPointer(ctx, driver, sample.X, sample.Y); err != nil {
			return err
		}
	}
	if err := driver.ButtonUp(button, end.X, end.Y); err != nil {
		return err
	}
	buttonDown = false
	return nil
}

func easedDragSamples(start, end ScreenPoint, duration int) []ScreenPoint {
	steps := duration / 30
	if steps < 8 {
		steps = 8
	}
	if steps > 40 {
		steps = 40
	}
	samples := make([]ScreenPoint, 0, steps)
	for i := 1; i <= steps; i++ {
		fraction := easeInOutCubic(float64(i) / float64(steps))
		samples = append(samples, ScreenPoint{
			X: start.X + int(math.Round(float64(end.X-start.X)*fraction)),
			Y: start.Y + int(math.Round(float64(end.Y-start.Y)*fraction)),
		})
	}
	return samples
}

// polylineDragSamples spreads the steps over the path by length (constant
// speed) and always lands exactly on every waypoint, so corners stay sharp.
func polylineDragSamples(points []ScreenPoint, duration int) []ScreenPoint {
	segments := len(points) - 1
	lengths := make([]float64, segments)
	total := 0.0
	for i := 0; i < segments; i++ {
		lengths[i] = math.Hypot(float64(points[i+1].X-points[i].X), float64(points[i+1].Y-points[i].Y))
		total += lengths[i]
	}
	budget := duration / 12
	if budget < 8 {
		budget = 8
	}
	if budget > 400 {
		budget = 400
	}
	samples := make([]ScreenPoint, 0, budget+segments)
	for i := 0; i < segments; i++ {
		steps := 1
		if total > 0 {
			steps = int(math.Round(float64(budget) * lengths[i] / total))
		}
		// Keep moves short (about 12 px) so apps that join pointer moves with
		// straight lines still draw a smooth curve.
		if byLength := int(math.Ceil(lengths[i] / 12)); byLength > steps {
			steps = byLength
		}
		if steps < 1 {
			steps = 1
		}
		from, to := points[i], points[i+1]
		for k := 1; k <= steps; k++ {
			fraction := float64(k) / float64(steps)
			samples = append(samples, ScreenPoint{
				X: from.X + int(math.Round(float64(to.X-from.X)*fraction)),
				Y: from.Y + int(math.Round(float64(to.Y-from.Y)*fraction)),
			})
		}
	}
	return samples
}
