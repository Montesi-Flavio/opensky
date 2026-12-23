package live

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

// canvasBridge is a sheet of paper: a drag leaves a stroke on it.
type canvasBridge struct {
	*desktop.MockBridge
	blot  bool // once a stroke is drawn and seen, something else changes the screen
	seen  atomic.Int32
	mu    sync.Mutex
	sheet *image.Gray
}

func newCanvasBridge() *canvasBridge {
	sheet := image.NewGray(image.Rect(0, 0, 800, 600))
	for i := range sheet.Pix {
		sheet.Pix[i] = 255
	}
	return &canvasBridge{MockBridge: desktop.NewMockBridge(), sheet: sheet}
}

func (b *canvasBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	res, err := b.MockBridge.Capture(ctx, req)
	b.mu.Lock()
	defer b.mu.Unlock()
	copied := *b.sheet
	copied.Pix = append([]byte(nil), b.sheet.Pix...)
	if b.blot && len(b.Actions()) > 0 && b.seen.Add(1) > 1 {
		for i := 0; i < len(copied.Pix)/4; i++ {
			copied.Pix[i] = 0
		}
	}
	res.Image = &copied
	return res, err
}

func (b *canvasBridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	if action.Type == "drag" {
		b.mu.Lock()
		points := desktop.DragScreenPath(action, func(x, y int) (int, int) { return x * 799 / 1000, y * 599 / 1000 })
		for i := 1; i < len(points); i++ {
			from, to := points[i-1], points[i]
			for step := 0; step <= 400; step++ {
				x, y := from.X+(to.X-from.X)*step/400, from.Y+(to.Y-from.Y)*step/400
				for d := 0; d < 9; d++ {
					b.sheet.SetGray(x+d%3-1, y+d/3-1, color.Gray{})
				}
			}
		}
		b.mu.Unlock()
	}
	return b.MockBridge.Execute(ctx, action)
}

const (
	walls = `{"from":{"point":{"x":300,"y":500}},"to":{"point":{"x":300,"y":500}},"path":[{"x":300,"y":800},{"x":700,"y":800},{"x":700,"y":500}]}`
	line  = `{"from":{"point":{"x":300,"y":500}},"to":{"point":{"x":700,"y":500}}}`
	roof  = `{"from":{"point":{"x":300,"y":500}},"to":{"point":{"x":700,"y":500}},"path":[{"x":500,"y":300}]}`
)

// The strokes of a drawing touch: each one starts where another has just
// changed the screen. Any other drag must find what the model saw.
func TestStrokesThatTouchAreDrawnTogether(t *testing.T) {
	act := func(second string) []Event {
		return []Event{{Type: EventToolCall, CallID: "last", Name: "act",
			Arguments: json.RawMessage(`{"steps":[{"tool":"drag","input":` + walls + `},{"tool":"drag","input":` + second + `}]}`)}}
	}
	together := func(second string) []Event {
		return []Event{
			{Type: EventToolCall, CallID: "first", Name: "drag", Arguments: json.RawMessage(walls)},
			{Type: EventToolCall, CallID: "last", Name: "drag", Arguments: json.RawMessage(second)},
		}
	}
	for name, tc := range map[string]struct {
		batch []Event
		blot  bool
		drawn int
	}{
		"in one act":               {act(roof), false, 2},
		"sent together":            {together(roof), false, 2},
		"drag without a path, act": {act(line), false, 1},
		"drag without a path":      {together(line), false, 1},
		"other change, act":        {act(roof), true, 1},
		"other change":             {together(roof), true, 1},
	} {
		t.Run(name, func(t *testing.T) {
			sheet := newCanvasBridge()
			sheet.blot = tc.blot
			bridge, events, state := newBridgeTestWithBridge(t, policy.ModeAuto, &fakeApprover{allow: true}, tools.DragTool{}, &fakeLiveSession{}, sheet)
			bridge.deps.Tools = tools.NewRegistry(tools.DragTool{}, tools.ActTool{})
			frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: t.TempDir()})
			if err != nil {
				t.Fatal(err)
			}
			bridge.env.Frames = frames
			seen, err := bridge.captureFresh(context.Background())
			if err != nil {
				t.Fatal(err)
			}
			state.MarkSent(seen)
			if err := bridge.EnqueueBatch(tc.batch); err != nil {
				t.Fatal(err)
			}
			got := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == "last" })
			if len(sheet.Actions()) != tc.drawn || *got.OK != (tc.drawn == 2) || (!*got.OK && !strings.Contains(got.Error, "stale")) {
				t.Fatalf("%d strokes drawn, want %d: %s", len(sheet.Actions()), tc.drawn, got.Error)
			}
		})
	}
}
