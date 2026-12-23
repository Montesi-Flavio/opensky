package live

import (
	"context"
	"encoding/json"
	"image"
	"image/color"
	"strings"
	"sync"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/policy"
	"github.com/icodehq/icode-dive/sidecar/internal/store"
	"github.com/icodehq/icode-dive/sidecar/internal/tools"
)

// pageBridge is a browser page: a video that never stands still, and controls.
type pageBridge struct {
	*desktop.MockBridge
	mu       sync.Mutex
	captures int
	video    bool
	dialog   bool
	elements []desktop.Element
}

var videoArea = image.Rect(10, 60, 150, 150)

func (b *pageBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	res, err := b.MockBridge.Capture(ctx, req)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.captures++
	img := image.NewRGBA(image.Rect(0, 0, 320, 180))
	fill := func(r image.Rectangle, shade uint8) {
		for y := r.Min.Y; y < r.Max.Y; y++ {
			for x := r.Min.X; x < r.Max.X; x++ {
				img.Set(x, y, color.Gray{shade})
			}
		}
	}
	fill(img.Rect, 30)
	if b.video {
		fill(videoArea, uint8(60+b.captures*37%120))
	}
	if b.dialog {
		fill(image.Rect(180, 60, 310, 150), 220)
	}
	res.Image = img
	return res, err
}

func (b *pageBridge) ListElements(context.Context, desktop.WindowInfo, int) ([]desktop.Element, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]desktop.Element(nil), b.elements...), nil
}

func (b *pageBridge) change(f func()) {
	b.mu.Lock()
	f()
	b.mu.Unlock()
}

func control(role, name string, x, y int, focused bool) desktop.Element {
	return desktop.Element{Role: role, Name: name, Rect: desktop.Rect{X: x, Y: y, Width: 40, Height: 16}, Enabled: true, Focused: focused}
}

func newPage(t *testing.T) (*pageBridge, *ToolBridge, func(id, tool, input string) Event) {
	t.Helper()
	page := &pageBridge{MockBridge: desktop.NewMockBridge(), video: true, elements: []desktop.Element{
		control("textfield", "Cerca", 100, 10, true), control("button", "Altre azioni", 200, 30, false),
	}}
	bridge, events, state := newBridgeTestWithBridge(t, policy.ModeAuto, &fakeApprover{allow: true}, tools.ClickTool{}, &fakeLiveSession{}, page)
	bridge.deps.Tools = tools.NewRegistry(tools.ObserveTool{}, tools.ClickTool{}, tools.TypeTool{}, tools.PressTool{}, tools.ScrollTool{}, tools.OpenURLTool{})
	frames, err := store.NewFileFrameStore(store.FileFrameStoreOptions{Dir: t.TempDir()})
	if err != nil {
		t.Fatal(err)
	}
	bridge.env.Frames = frames
	call := func(id, tool, input string) Event {
		t.Helper()
		if tool != "" { // else it is queued already
			if err := bridge.Enqueue(Event{Type: EventToolCall, CallID: id, Name: tool, Arguments: json.RawMessage(input)}); err != nil {
				t.Fatal(err)
			}
		}
		got := waitBridgeEvent(t, events, func(ev Event) bool { return ev.Type == EventToolResult && ev.CallID == id })
		if tool == "observe" {
			state.MarkSent(*state.Snapshot())
		}
		return got
	}
	return page, bridge, call
}

func TestActionsOnAPageWithAVideo(t *testing.T) {
	const (
		open   = `{"url":"https://example.com"}`
		scroll = `{"target":{"point":{"x":250,"y":600}},"direction":"down","amount":3}`
		button = `{"target":{"element_id":"e2"}}`
		field  = `{"text":"ciao","target":{"element_id":"e1"}}`
		enter  = `{"keys":["return"]}`
	)
	dialog := func(b *pageBridge) { b.dialog = true }
	focusLost := func(b *pageBridge) {
		b.dialog = true
		b.elements[0].Focused = false
		b.elements = append(b.elements, control("button", "OK", 220, 120, true))
	}
	for name, tc := range map[string]struct {
		tool, input string
		change      func(*pageBridge)
		runs        bool
	}{
		"open_url":                    {"open_url", open, nil, true},
		"scroll over the video":       {"scroll", scroll, nil, true},
		"click a control":             {"click", button, nil, true},
		"type":                        {"type", field, nil, true},
		"enter":                       {"press", enter, nil, true},
		"click, something else too":   {"click", button, dialog, false},
		"enter, the focus stays":      {"press", enter, dialog, true},
		"enter, a dialog takes focus": {"press", enter, focusLost, false},
		"point on the video":          {"click", `{"target":{"point":{"x":250,"y":600}}}`, nil, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page, _, call := newPage(t)
			if seen := call("o", "observe", `{}`); !*seen.OK {
				t.Fatal(seen.Error)
			}
			if tc.change != nil {
				page.change(func() { tc.change(page) })
			}
			got := call("c", tc.tool, tc.input)
			if *got.OK != tc.runs || (len(page.Actions()) > 0) != tc.runs || (!tc.runs && !strings.Contains(got.Error, "stale")) {
				t.Fatalf("%d actions: %v %s", len(page.Actions()), *got.OK, got.Error)
			}
		})
	}
}

// The model chose e2 of the table it had. An action still running then gave a
// new table, where e2 was a bookmark, and that was clicked.
func TestElementIDsBelongToTheTableTheModelSaw(t *testing.T) {
	page, bridge, call := newPage(t)
	page.change(func() { page.video = false })
	call("o", "observe", `{}`)
	seen := page.elements[1]
	page.change(func() {
		page.elements = []desktop.Element{control("textfield", "Cerca", 100, 10, true), control("button", "Preferito", 20, 20, false), seen}
	})
	if err := bridge.EnqueueBatch([]Event{
		{Type: EventToolCall, CallID: "s", Name: "scroll", Arguments: json.RawMessage(`{"target":{"point":{"x":250,"y":600}},"direction":"down"}`)},
		{Type: EventToolCall, CallID: "c", Name: "click", Arguments: json.RawMessage(`{"target":{"element_id":"e2"}}`)},
	}); err != nil {
		t.Fatal(err)
	}
	if got := call("c", "", ""); !*got.OK || got.Target == nil || !strings.Contains(got.Target.Label, "Altre azioni") {
		t.Fatalf("clicked %+v: %s", got.Target, got.Error)
	}
	// Nothing changed on the screen, so the results left the new table out: the
	// ids are still those of the old one.
	if got := call("c1", "click", `{"target":{"element_id":"e2"}}`); !*got.OK || !strings.Contains(got.Target.Label, "Altre azioni") {
		t.Fatalf("clicked %+v: %s", got.Target, got.Error)
	}
	// Once the model is given the new table, its ids count.
	call("o2", "observe", `{}`)
	if got := call("c2", "click", `{"target":{"element_id":"e2"},"button":"right"}`); !*got.OK || !strings.Contains(got.Target.Label, "Preferito") {
		t.Fatalf("clicked %+v: %s", got.Target, got.Error)
	}
}

func TestSameButForMotion(t *testing.T) {
	thumb := func(cells ...[3]int) desktop.Thumbnail {
		gray := make([]byte, 64*36)
		for _, c := range cells {
			gray[c[1]*64+c[0]] = byte(c[2])
		}
		return desktop.Thumbnail{Width: 64, Height: 36, Gray: gray}
	}
	area := func(x, y, w, h, shade int) (cells [][3]int) {
		for i := 0; i < w*h; i++ {
			cells = append(cells, [3]int{x + i%w, y + i/w, shade})
		}
		return
	}
	video := func(shade int) [][3]int { return area(5, 5, 20, 12, shade) }
	popup := area(40, 10, 10, 10, 200)
	for name, tc := range map[string]struct {
		before, now, next desktop.Thumbnail
		want              bool
	}{
		"video":              {thumb(video(50)...), thumb(video(90)...), thumb(video(120)...), true},
		"video and popup":    {thumb(video(50)...), thumb(append(video(90), popup...)...), thumb(append(video(120), popup...)...), false},
		"popup, no movement": {thumb(), thumb(popup...), thumb(popup...), false},
		"everything moves":   {thumb(), thumb(area(0, 0, 64, 30, 90)...), thumb(area(0, 0, 64, 30, 50)...), false},
	} {
		if got := sameButForMotion(tc.before, []desktop.Thumbnail{tc.now, tc.next}); got != tc.want {
			t.Errorf("%s: %v", name, got)
		}
	}
}
