package tools

import (
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

// sheetBridge has a drawing sheet off the center of its window, as Paint does.
type sheetBridge struct {
	*desktop.MockBridge
	sheet desktop.DrawingSheet
	err   error
}

func (b *sheetBridge) FindDrawingSheet(context.Context, desktop.WindowInfo) (desktop.DrawingSheet, error) {
	return b.sheet, b.err
}

func sheetEnv(t *testing.T) (ToolEnv, *sheetBridge, desktop.Rect) {
	t.Helper()
	bridge := &sheetBridge{MockBridge: desktop.NewMockBridge()}
	env := newTestEnv(t, bridge)
	seen := (ObserveTool{}).Execute(context.Background(), model.ToolCall{Name: "observe", Input: json.RawMessage(`{}`)}, env)
	if !seen.OK {
		t.Fatalf("observe: %+v", seen)
	}
	w := seen.Window.Rect
	bridge.sheet = desktop.DrawingSheet{
		Rect:     desktop.Rect{X: w.X + w.Width/5, Y: w.Y + w.Height/4, Width: w.Width * 3 / 5, Height: w.Height * 3 / 5},
		Freehand: true,
		Brush:    desktop.Rect{X: w.X + 10, Y: w.Y + 10, Width: 30, Height: 30},
	}
	return env, bridge, w
}

func draw(env ToolEnv, input string) ToolResult {
	return (DrawTool{}).Execute(context.Background(), model.ToolCall{Name: "draw", Input: json.RawMessage(input)}, env)
}

// drawnBox is the box around the drags, in screen pixels.
func drawnBox(actions []desktop.Action, w desktop.Rect) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, a := range actions {
		if a.Type != "drag" {
			continue
		}
		for _, p := range desktop.DragScreenPath(a, func(x, y int) (int, int) { return desktop.WindowToScreen(w, x, y) }) {
			x0, x1 = math.Min(x0, float64(p.X)), math.Max(x1, float64(p.X))
			y0, y1 = math.Min(y0, float64(p.Y)), math.Max(y1, float64(p.Y))
		}
	}
	return
}

const house = `[{"kind":"rectangle","points":[{"x":0,"y":40},{"x":100,"y":120}]},{"points":[{"x":0,"y":40},{"x":50,"y":0},{"x":100,"y":40}]}]`

func TestDrawPlacesTheFigureOnTheSheet(t *testing.T) {
	// Wherever the model puts it, and whatever unit it uses.
	moved := `[{"kind":"rectangle","points":[{"x":600,"y":700},{"x":1600,"y":1500}]},{"points":[{"x":600,"y":700},{"x":1100,"y":300},{"x":1600,"y":700}]}]`
	for name, tc := range map[string]struct {
		input string
		at    [2]float64 // fraction of the free space before the figure
	}{
		"center":       {`{"strokes":` + house + `}`, [2]float64{.5, .5}},
		"other units":  {`{"strokes":` + moved + `}`, [2]float64{.5, .5}},
		"bottom right": {`{"strokes":` + house + `,"position":"bottom_right","size":30}`, [2]float64{1, 1}},
	} {
		t.Run(name, func(t *testing.T) {
			env, bridge, w := sheetEnv(t)
			result := draw(env, tc.input)
			if !result.OK || len(bridge.Actions()) != 2 {
				t.Fatalf("%d actions: %+v", len(bridge.Actions()), result)
			}
			x0, y0, x1, y1 := drawnBox(bridge.Actions(), w)
			s := bridge.sheet.Rect
			near := func(what string, got, want float64) {
				if math.Abs(got-want) > 5 {
					t.Errorf("%s = %.0f, want %.0f", what, got, want)
				}
			}
			near("proportions", (x1-x0)*1.2, y1-y0)
			marginX, marginY := float64(s.Width)*drawMarginFraction, float64(s.Height)*drawMarginFraction
			near("left", x0, float64(s.X)+marginX+(float64(s.Width)-2*marginX-(x1-x0))*tc.at[0])
			near("top", y0, float64(s.Y)+marginY+(float64(s.Height)-2*marginY-(y1-y0))*tc.at[1])
			if result.TargetROI == nil || !strings.Contains(result.Text, "Drew 2 strokes") {
				t.Errorf("result: %+v", result)
			}
		})
	}
}

func TestDrawAddsToTheLastFigure(t *testing.T) {
	env, bridge, w := sheetEnv(t)
	door := `{"strokes":[{"kind":"rectangle","points":[{"x":40,"y":80},{"x":60,"y":120}]}],"add":true}`
	if result := draw(env, door); result.OK || !strings.Contains(result.Error, "no earlier figure") || len(bridge.Actions()) != 0 {
		t.Fatalf("added to nothing: %+v", result)
	}
	if result := draw(env, `{"strokes":`+house+`}`); !result.OK {
		t.Fatal(result.Error)
	}
	x0, _, x1, y1 := drawnBox(bridge.Actions(), w)
	if result := draw(env, door); !result.OK {
		t.Fatal(result.Error)
	}
	dx0, _, dx1, dy1 := drawnBox(bridge.Actions()[2:], w)
	if math.Abs((dx0+dx1)-(x0+x1)) > 6 || math.Abs(dy1-y1) > 3 || math.Abs((dx1-dx0)*5-(x1-x0)) > 15 {
		t.Fatalf("the door is at %.0f-%.0f, bottom %.0f; the house at %.0f-%.0f, bottom %.0f", dx0, dx1, dy1, x0, x1, y1)
	}
	if result := draw(env, `{"strokes":[{"points":[{"x":0,"y":0},{"x":900,"y":0}]}],"add":true}`); result.OK || !strings.Contains(result.Error, "leave the sheet") || len(bridge.Actions()) != 3 {
		t.Fatalf("drew outside the sheet: %+v", result)
	}
	bridge.sheet.Rect.Width -= 10
	if result := draw(env, door); result.OK {
		t.Fatal("added to a figure on a sheet that moved")
	}
}

func TestDrawBesideTheDrawing(t *testing.T) {
	env, bridge, w := sheetEnv(t)
	cat := func(side string) string {
		return `{"strokes":[{"kind":"ellipse","points":[{"x":0,"y":0},{"x":40,"y":40}]},{"kind":"ellipse","points":[{"x":-10,"y":40},{"x":50,"y":120}]}],"beside":"` + side + `"}`
	}
	if result := draw(env, cat("right")); result.OK || !strings.Contains(result.Error, "not drawn anything") || len(bridge.Actions()) != 0 {
		t.Fatalf("beside nothing: %+v", result)
	}
	if result := draw(env, `{"strokes":`+house+`,"depth":50}`); !result.OK {
		t.Fatal(result.Error)
	}
	hx0, hy0, hx1, hy1 := drawnBox(bridge.Actions(), w)
	s := bridge.sheet.Rect
	for _, side := range []string{"right", "left"} {
		before := len(bridge.Actions())
		if result := draw(env, cat(side)); !result.OK || !strings.Contains(result.Text, "to the "+side) {
			t.Fatalf("%s: %+v", side, result)
		}
		x0, y0, x1, y1 := drawnBox(bridge.Actions()[before:], w)
		if x0 < float64(s.X) || x1 > float64(s.X+s.Width) || (side == "right" && x0 <= hx1) || (side == "left" && x1 >= hx0) {
			t.Errorf("%s: at %.0f-%.0f, the house at %.0f-%.0f, the sheet %+v", side, x0, x1, hx0, hx1, s)
		}
		if math.Abs(y1-hy1) > 2 || y1-y0 > (hy1-hy0)*.5+2 || math.Abs((y1-y0)-2*(x1-x0)) > 4 {
			t.Errorf("%s: y %.0f-%.0f, width %.0f, the house y %.0f-%.0f", side, y0, y1, x1-x0, hy0, hy1)
		}
	}
	// A third one does not go over the others.
	before := len(bridge.Actions())
	if result := draw(env, cat("right")); result.OK {
		x0, _, _, _ := drawnBox(bridge.Actions()[before:], w)
		if _, _, taken, _ := drawnBox(bridge.Actions()[:before], w); x0 <= taken {
			t.Errorf("drawn over the others: %.0f, taken up to %.0f", x0, taken)
		}
	} else if !strings.Contains(result.Error, "no room") {
		t.Error(result.Error)
	}

	env, bridge, w = sheetEnv(t)
	if result := draw(env, `{"strokes":`+house+`,"position":"right"}`); !result.OK {
		t.Fatal(result.Error)
	}
	if result := draw(env, cat("right")); !result.OK || !strings.Contains(result.Text, "to the left") {
		t.Errorf("no room on the right: %+v", result)
	}
}

// Normalized points are 2 or 3 pixels apart in a wide window, enough to see
// steps in a slope.
func TestDrawFollowsPixels(t *testing.T) {
	env, bridge, _ := sheetEnv(t)
	if result := draw(env, `{"strokes":[{"kind":"ellipse","points":[{"x":0,"y":0},{"x":10,"y":10}]}],"size":20}`); !result.OK {
		t.Fatal(result.Error)
	}
	points := desktop.DragScreenPath(bridge.Actions()[0], func(int, int) (int, int) { return 0, 0 })
	x0, y0, x1, y1 := math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, p := range points {
		x0, x1 = math.Min(x0, float64(p.X)), math.Max(x1, float64(p.X))
		y0, y1 = math.Min(y0, float64(p.Y)), math.Max(y1, float64(p.Y))
	}
	for _, p := range points {
		if off := math.Hypot(float64(p.X)-(x0+x1)/2, float64(p.Y)-(y0+y1)/2) - (x1-x0)/2; math.Abs(off) > 1.3 {
			t.Errorf("%v is %.1f px off the circle", p, off)
		}
	}
}

func TestDrawWithDepth(t *testing.T) {
	shapes := func(strokes ...drawStroke) [][]drawPoint {
		figure, err := drawFigure(strokes)
		if err != nil {
			t.Fatal(err)
		}
		return figure
	}
	box := func(kind string, points ...drawPoint) drawStroke { return drawStroke{Kind: kind, Points: points} }
	wall := box("rectangle", drawPoint{0, 40}, drawPoint{100, 120})
	roof := box("line", drawPoint{0, 40}, drawPoint{50, 0}, drawPoint{100, 40})
	door := box("rectangle", drawPoint{40, 80}, drawPoint{60, 120})
	for name, tc := range map[string]struct {
		figure [][]drawPoint
		edges  int
	}{
		"box":           {shapes(wall), 4},                                                 // three corners, one outline
		"cylinder":      {shapes(box("ellipse", drawPoint{0, 0}, drawPoint{100, 100})), 3}, // two sides, one outline
		"house":         {shapes(wall, roof, door), 5},                                     // three corners, side and roof
		"line, no body": {shapes(box("line", drawPoint{0, 0}, drawPoint{100, 0})), 0},
	} {
		edges := solidEdges(tc.figure, 40)
		if len(edges) != tc.edges {
			t.Errorf("%s: %d edges, want %d: %v", name, len(edges), tc.edges, edges)
		}
		for _, edge := range edges {
			for _, p := range edge[1 : len(edge)-1] {
				for _, shape := range tc.figure {
					if len(shape) > 2 && wellInside(shape, p, 2) {
						t.Errorf("%s: an edge crosses the front at %v", name, p)
					}
				}
			}
		}
	}

	// The solid is centered as a whole, or keeps the front already drawn.
	env, bridge, w := sheetEnv(t)
	if result := draw(env, `{"strokes":`+house+`,"depth":60}`); !result.OK {
		t.Fatal(result.Error)
	}
	x0, _, x1, _ := drawnBox(bridge.Actions(), w)
	if s := bridge.sheet.Rect; math.Abs((x0+x1)/2-float64(s.X+s.Width/2)) > 5 {
		t.Errorf("solid at %.0f-%.0f on %+v", x0, x1, s)
	}
	env, bridge, w = sheetEnv(t)
	if result := draw(env, `{"strokes":`+house+`}`); !result.OK {
		t.Fatal(result.Error)
	}
	front := bridge.Actions()
	if result := draw(env, `{"strokes":`+house+`,"add":true,"depth":2000}`); !result.OK {
		t.Fatal(result.Error)
	}
	fx, _, _, fy := drawnBox(front, w)
	ax, _, ax1, ay := drawnBox(bridge.Actions()[len(front):], w)
	if math.Abs(fx-ax) > 3 || math.Abs(fy-ay) > 3 || ax1 > float64(bridge.sheet.Rect.X+bridge.sheet.Rect.Width) {
		t.Errorf("the front moved from %.0f,%.0f to %.0f,%.0f, right %.0f", fx, fy, ax, ay, ax1)
	}
	if result := draw(env, `{"strokes":[{"points":[{"x":0,"y":0},{"x":9,"y":0}]}],"depth":5}`); result.OK || !strings.Contains(result.Error, "encloses a shape") {
		t.Errorf("depth of a line: %+v", result)
	}
}

func TestDrawPicksTheBrush(t *testing.T) {
	env, bridge, _ := sheetEnv(t)
	bridge.sheet.Freehand = false
	if result := draw(env, `{"strokes":`+house+`}`); !result.OK {
		t.Fatal(result.Error)
	}
	if actions := bridge.Actions(); len(actions) != 3 || actions[0].Type != "click" {
		t.Fatalf("actions: %+v", actions)
	}
}

func TestDrawRefusesWhatItCannotDraw(t *testing.T) {
	many := strings.TrimSuffix(strings.Repeat(`{"points":[{"x":0,"y":0},{"x":1,"y":1}]},`, maxDrawStrokes+1), ",")
	for input, want := range map[string]string{
		`{"strokes":[]}`:                                                                        "strokes must hold",
		`{"strokes":[` + many + `]}`:                                                            "strokes must hold",
		`{"strokes":[{"points":[{"x":1,"y":1}]}]}`:                                              "must hold 2",
		`{"strokes":[{"points":[{"x":1,"y":1},{"x":1,"y":1}]}]}`:                                "single point",
		`{"strokes":[{"points":[{"x":1,"y":1},{"x":1e9,"y":1}]}]}`:                              "out of range",
		`{"strokes":[{"kind":"ellipse","points":[{"x":1,"y":1},{"x":2,"y":2},{"x":3,"y":3}]}]}`: "exactly two points",
		`{"strokes":[{"points":[{"x":1,"y":1},{"x":2,"y":2}]}],"position":"nowhere"}`:           "unknown position",
	} {
		env, bridge, _ := sheetEnv(t)
		if result := draw(env, input); result.OK || !strings.Contains(result.Error, want) || len(bridge.Actions()) != 0 {
			t.Errorf("%.80s: %+v", input, result)
		}
	}
	env, bridge, _ := sheetEnv(t)
	bridge.err = desktop.ErrNoDrawingSheet
	if result := draw(env, `{"strokes":`+house+`}`); result.OK || !strings.Contains(result.Error, "no drawing sheet") {
		t.Errorf("no sheet: %+v", result)
	}
}

func TestDrawCurvesFitInADrag(t *testing.T) {
	points := make([]drawPoint, maxDrawPoints)
	for i := range points {
		points[i] = drawPoint{float64(i), float64(i % 7)}
	}
	for _, stroke := range []drawStroke{{Kind: "curve", Points: points}, {Kind: "line", Points: points}, {Kind: "ellipse", Points: points[:2]}, {Kind: "curve", Points: points[:2]}} {
		figure, err := drawFigure([]drawStroke{stroke})
		if err != nil || len(figure[0]) > desktop.MaxDragPathPoints || figure[0][len(figure[0])-1] == (drawPoint{}) {
			t.Errorf("%s: %d points, %v", stroke.Kind, len(figure[0]), err)
		}
	}
}

func TestDragMustStayOnTheSheet(t *testing.T) {
	env, bridge, _ := sheetEnv(t)
	drag := func(input string) ToolResult {
		return (DragTool{}).Execute(context.Background(), model.ToolCall{Name: "drag", Input: json.RawMessage(input)}, env)
	}
	// What the model tried: centered, it said.
	if result := drag(`{"from":{"point":{"x":600,"y":700}},"to":{"point":{"x":1000,"y":1000}}}`); result.OK || !strings.Contains(result.Error, "use draw") || len(bridge.Actions()) != 0 {
		t.Fatalf("left the sheet: %+v", result)
	}
	if result := drag(`{"from":{"point":{"x":400,"y":400}},"to":{"point":{"x":600,"y":600}}}`); !result.OK {
		t.Fatalf("inside the sheet: %+v", result)
	}
	if result := drag(`{"from":{"point":{"x":900,"y":900}},"to":{"point":{"x":950,"y":950}}}`); !result.OK {
		t.Fatalf("not on the sheet: %+v", result)
	}
}
