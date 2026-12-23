package tools

import (
	"context"
	"errors"
	"fmt"
	"math"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	maxDrawStrokes     = 40
	maxDrawPoints      = 100
	maxDrawCoordinate  = 10000
	defaultDrawSize    = 70
	defaultBesideSize  = 50
	minDrawSize        = 5
	maxDrawSize        = 100
	drawEllipsePoints  = 40
	drawCurvePoints    = 8
	drawMarginFraction = 0.05
)

// drawPositions are where a figure can go: the fraction of the free space left
// and above it.
var drawPositions = map[string][2]float64{
	"center": {0.5, 0.5}, "top": {0.5, 0}, "bottom": {0.5, 1}, "left": {0, 0.5}, "right": {1, 0.5},
	"top_left": {0, 0}, "top_right": {1, 0}, "bottom_left": {0, 1}, "bottom_right": {1, 1},
}

// DrawTool draws a whole figure on the sheet of a paint app. The model gives
// the shape in coordinates of its own; the sheet is found through accessibility
// and the figure is scaled and placed on it here, because a model that works
// in frame coordinates does not know where the sheet is.
type DrawTool struct{}

type drawPoint struct{ X, Y float64 }

type drawStroke struct {
	Kind   string      `json:"kind"`
	Points []drawPoint `json:"points"`
}

type drawInput struct {
	Strokes  []drawStroke `json:"strokes"`
	Position string       `json:"position"`
	Size     *float64     `json:"size"`
	Add      bool         `json:"add"`
	Beside   string       `json:"beside"`
	Depth    float64      `json:"depth"`
}

// drawFrame maps the coordinates of a figure to screen pixels.
type drawFrame struct {
	windowID       string
	sheet          desktop.Rect
	scale, dx, dy  float64
	windowPosition desktop.Rect
	drawn          desktop.Rect // the box around all that is drawn there
}

func (f drawFrame) pixel(p drawPoint) (int, int) {
	return int(math.Round(p.X*f.scale + f.dx)), int(math.Round(p.Y*f.scale + f.dy))
}

// holds reports whether all the lines are on the sheet.
func (f drawFrame) holds(lines [][]drawPoint) bool {
	for _, line := range lines {
		for _, p := range line {
			x, y := f.pixel(p)
			if !rectHasCenter(f.sheet, desktop.Rect{X: x, Y: y}) {
				return false
			}
		}
	}
	return true
}

func (DrawTool) Name() string { return "draw" }

func (DrawTool) Description() string {
	return "Draw a figure freehand on the sheet of the paint app in front (Paint on Windows), with the brush and the current color. Always use this, not drag or the app's shape tools, when the user asks you to draw something. Give all the strokes of the figure in one call, in coordinates of your own (x to the right, y down, the same unit on both axes): only shape and proportions matter, because the figure is scaled and placed on the sheet for you, in the center unless position says otherwise. Example, a house: rectangle (0,40)-(100,120), line (0,40) (50,0) (100,40), rectangle (40,80)-(60,120). For a 3D figure draw only its front, seen straight on, and set depth (in the same unit, for example 60 for that house): the sides are worked out for you, never draw them yourself. To add details to the figure you drew last, set add and keep using the same coordinates; to turn it into 3D, repeat all its strokes with add and depth. To draw another subject next to it (a cat beside the house), do not use add: set beside and give the new subject in fresh coordinates; it is sized and put on free ground next to the drawing. Make every subject recognizable, with its typical parts closed, in proportion and touching each other: a sitting cat has a round head, two triangular ears, eyes, nose, whiskers, an oval body, paws and a curved tail, 12 strokes or more; a few loose lines are not a cat. Use depth for buildings and objects, not for animals or people. The brush is picked for you; click a color before drawing if the user wants one."
}

func (DrawTool) InputSchema() map[string]any {
	positions := []string{"center", "top", "bottom", "left", "right", "top_left", "top_right", "bottom_left", "bottom_right"}
	number := func() map[string]any {
		return map[string]any{"type": "number", "minimum": -maxDrawCoordinate, "maximum": maxDrawCoordinate}
	}
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"strokes": map[string]any{
				"type":     "array",
				"minItems": 1,
				"maxItems": maxDrawStrokes,
				"items": map[string]any{
					"type": "object",
					"properties": map[string]any{
						"kind": map[string]any{
							"type":        "string",
							"enum":        []string{"line", "curve", "rectangle", "ellipse"},
							"description": "line joins the points with straight segments (default), curve with a smooth line; rectangle and ellipse take two opposite corners of their box. A circle is an ellipse in a square box.",
						},
						"points": map[string]any{
							"type":     "array",
							"minItems": 2,
							"maxItems": maxDrawPoints,
							"items": map[string]any{
								"type":                 "object",
								"properties":           map[string]any{"x": number(), "y": number()},
								"required":             []string{"x", "y"},
								"additionalProperties": false,
							},
						},
					},
					"required":             []string{"points"},
					"additionalProperties": false,
				},
			},
			"position": map[string]any{"type": "string", "enum": positions, "description": "Where on the sheet; default center."},
			"size":     map[string]any{"type": "integer", "minimum": minDrawSize, "maximum": maxDrawSize, "description": "Percent of the sheet the figure may fill; default 70."},
			"depth":    map[string]any{"type": "number", "minimum": 0, "maximum": maxDrawCoordinate, "description": "Draw the figure as a solid this deep, seen from the upper right; default 0, flat."},
			"add":      map[string]any{"type": "boolean", "description": "Add to the figure drawn last, in its coordinates. position and size are ignored."},
			"beside":   map[string]any{"type": "string", "enum": []string{"left", "right"}, "description": "Draw a new subject on this side of what is drawn already, standing on the same ground. size is then the percent of the height of that drawing; default 50."},
		},
		"required":             []string{"strokes"},
		"additionalProperties": false,
	}
}

func (DrawTool) Idempotent() bool { return false }

func (DrawTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in drawInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	figure, err := drawFigure(in.Strokes)
	if err != nil {
		return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
	}
	window, err := validateActiveObservation(ctx, env)
	if err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	sheet, err := findDrawingSheet(ctx, env, window)
	if errors.Is(err, desktop.ErrNoDrawingSheet) {
		return ToolResult{OK: false, Status: StatusRejected, Error: "no drawing sheet found in the window in front; draw works in Paint. In another drawing app use drag with a path, one per stroke"}
	}
	if err != nil {
		return ToolResult{OK: false, Error: fmt.Sprintf("find the drawing sheet: %v", err)}
	}

	var frame drawFrame
	last := env.State.drawing()
	if last != nil && (last.windowID != window.ID || last.windowPosition != window.Rect || last.sheet != sheet.Rect) {
		last = nil
	}
	if in.Beside != "" {
		in.Add = false
		if in.Beside != "left" && in.Beside != "right" {
			return ToolResult{OK: false, Status: StatusRejected, Error: fmt.Sprintf("unknown side %q", in.Beside)}
		}
		if last == nil {
			return ToolResult{OK: false, Status: StatusRejected, Error: "you have not drawn anything on this sheet to stay beside; without beside, choose position and size so that the figure falls on a blank part of the sheet"}
		}
	}
	if in.Add {
		if last == nil {
			return ToolResult{OK: false, Status: StatusRejected, Error: "there is no earlier figure on this sheet to add to; draw the whole figure without add"}
		}
		frame = *last
	}
	if in.Depth > 0 {
		edges := solidEdges(figure, in.Depth)
		if in.Add {
			// The front is where it is: the depth takes the room there is.
			for i := 0; i < 12 && !frame.holds(edges); i++ {
				in.Depth /= 2
				edges = solidEdges(figure, in.Depth)
			}
		}
		if len(edges) == 0 {
			return ToolResult{OK: false, Status: StatusRejected, Error: "nothing was drawn: depth needs at least one stroke that encloses a shape"}
		}
		figure = append(figure, edges...)
	}
	if in.Beside != "" {
		frame, in.Beside, err = placeBeside(figure, in, *last)
	} else if !in.Add {
		frame, err = placeFigure(figure, in, sheet.Rect)
	}
	if err != nil {
		return ToolResult{OK: false, Status: StatusRejected, Error: err.Error()}
	}
	frame.windowID, frame.windowPosition = window.ID, window.Rect

	for i, line := range figure {
		if len(line) > desktop.MaxDragPathPoints {
			figure[i] = thinned(line)
		}
	}
	paths := make([][]desktop.ScreenPoint, len(figure))
	bounds := desktop.Rect{}
	for i, stroke := range figure {
		for _, point := range stroke {
			x, y := frame.pixel(point)
			if !frame.holds([][]drawPoint{{point}}) {
				return ToolResult{OK: false, Status: StatusRejected, Error: fmt.Sprintf("nothing was drawn: stroke %d would leave the sheet. Use the coordinates of the figure you drew last, or draw everything again without add", i+1)}
			}
			bounds = *unionROI(rectOrNil(bounds), &desktop.Rect{X: x, Y: y, Width: 1, Height: 1})
			pixel := desktop.ScreenPoint{X: x, Y: y}
			if n := len(paths[i]); n == 0 || paths[i][n-1] != pixel {
				paths[i] = append(paths[i], pixel)
			}
		}
		if len(paths[i]) == 1 { // too small to see: a dot
			paths[i] = append(paths[i], paths[i][0])
		}
	}

	frame.drawn = bounds
	if in.Add || in.Beside != "" {
		frame.drawn = *unionROI(&last.drawn, &bounds)
	}

	// Only the last stroke needs a settled frame and the element table.
	quick := env
	quick.SettleMax, quick.ScreenHidden = 0, true
	if !sheet.Freehand && sheet.Brush.Width > 0 {
		// The upper part of the button picks the brush, the lower one opens a menu.
		x, y := boundsCenterNormalized(desktop.Rect{X: sheet.Brush.X, Y: sheet.Brush.Y, Width: sheet.Brush.Width, Height: sheet.Brush.Height * 2 / 3}, window.Rect)
		result := executeAndObserveReported(ctx, quick, desktop.Action{
			Type: "click", NormX: x, NormY: y, Button: "left", Count: 1, DurationMs: PointerGlideDurationMs,
		}, "Picked the brush.", ActionReport{
			Name: "click", Target: &ActionPoint{X: x, Y: y}, Button: "left", Count: 1, DurationMs: PointerGlideDurationMs,
		})
		if !result.OK {
			result.Error = "nothing was drawn: picking the brush failed: " + result.Error
			return result
		}
	}
	env.State.setDrawing(&frame)

	var result ToolResult
	for i, path := range paths {
		stroke := quick
		if i == len(paths)-1 {
			stroke = env
		}
		result = drawPath(ctx, stroke, path, window.Rect)
		if !result.OK {
			result.Error = fmt.Sprintf("only %d of %d strokes were drawn: %s", i, len(paths), result.Error)
			return result
		}
	}
	where := "in the center of the sheet"
	switch {
	case in.Add:
		where = "on the figure drawn before"
	case in.Beside != "":
		where = "to the " + in.Beside + " of what was there"
	case in.Position != "" && in.Position != "center":
		where = "at the " + in.Position + " of the sheet"
	}
	x0, y0, x1, y1 := figureBox(figure)
	result.Text = fmt.Sprintf("Drew %d strokes %s. In your coordinates they span x %.0f to %.0f and y %.0f to %.0f.", len(paths), where, x0, x1, y0, y1)
	if result.Frame != nil {
		result.Text += fmt.Sprintf(" Observed frame %s.", result.Frame.ID)
	}
	result.TargetROI = expandBounds(bounds, 12, window.Rect)
	return result
}

// drawPath draws one stroke. The mouse follows the pixels; the normalized
// points are for what reports and checks the action.
func drawPath(ctx context.Context, env ToolEnv, pixels []desktop.ScreenPoint, window desktop.Rect) ToolResult {
	path := make([]desktop.NormPoint, len(pixels))
	for i, p := range pixels {
		path[i].X, path[i].Y = boundsCenterNormalized(desktop.Rect{X: p.X, Y: p.Y, Width: 1, Height: 1}, window)
	}
	from, to := path[0], path[len(path)-1]
	between := path[1 : len(path)-1]
	reported := make([]ActionPoint, len(between))
	for i, point := range between {
		reported[i] = ActionPoint{X: point.X, Y: point.Y}
	}
	duration := min(max(defaultDragDurationMs, dragPathMsPerPoint*len(path)/2), maxDragDurationMs)
	return executeAndObserveReported(ctx, env, desktop.Action{
		Type: "drag", NormX: from.X, NormY: from.Y, ToNormX: to.X, ToNormY: to.Y, Path: between, Pixels: pixels,
		Button: "left", DurationMs: duration, GlideMs: PointerGlideDurationMs,
	}, "Drew a stroke.", ActionReport{
		Name: "drag", Target: &ActionPoint{X: from.X, Y: from.Y}, To: &ActionPoint{X: to.X, Y: to.Y}, Path: reported,
		Button: "left", DurationMs: duration, GlideMs: PointerGlideDurationMs,
	})
}

func findDrawingSheet(ctx context.Context, env ToolEnv, window desktop.WindowInfo) (desktop.DrawingSheet, error) {
	locator, ok := env.Desktop.(desktop.SheetLocator)
	if !ok {
		return desktop.DrawingSheet{}, desktop.ErrNoDrawingSheet
	}
	return locator.FindDrawingSheet(ctx, window)
}

// checkStaysOnSheet refuses a drag that starts on the drawing sheet and leaves
// it: the model guessed where the sheet is.
func checkStaysOnSheet(ctx context.Context, env ToolEnv, points []desktop.NormPoint) error {
	if env.State == nil {
		return nil
	}
	window, _ := env.State.Observation()
	if window == nil {
		return nil
	}
	sheet, err := findDrawingSheet(ctx, env, *window)
	if err != nil {
		return nil
	}
	x0, y0 := boundsCenterNormalized(desktop.Rect{X: sheet.Rect.X, Y: sheet.Rect.Y, Width: 1, Height: 1}, window.Rect)
	x1, y1 := boundsCenterNormalized(desktop.Rect{X: sheet.Rect.X + sheet.Rect.Width - 1, Y: sheet.Rect.Y + sheet.Rect.Height - 1, Width: 1, Height: 1}, window.Rect)
	on := func(p desktop.NormPoint) bool { return p.X >= x0 && p.X <= x1 && p.Y >= y0 && p.Y <= y1 }
	if !on(points[0]) {
		return nil
	}
	for _, point := range points[1:] {
		if !on(point) {
			return fmt.Errorf("nothing was drawn: that drag leaves the drawing sheet, which spans x %d-%d and y %d-%d of the frame, with its center at (%d, %d). To draw a figure use draw, which places it on the sheet for you", x0, x1, y0, y1, (x0+x1)/2, (y0+y1)/2)
		}
	}
	return nil
}

// drawFigure turns the strokes of a call into polylines.
func drawFigure(strokes []drawStroke) ([][]drawPoint, error) {
	if len(strokes) == 0 || len(strokes) > maxDrawStrokes {
		return nil, fmt.Errorf("strokes must hold 1 to %d strokes", maxDrawStrokes)
	}
	figure := make([][]drawPoint, len(strokes))
	for i, stroke := range strokes {
		points := stroke.Points
		if len(points) < 2 || len(points) > maxDrawPoints {
			return nil, fmt.Errorf("strokes[%d] must hold 2 to %d points", i, maxDrawPoints)
		}
		for _, p := range points {
			if math.IsNaN(p.X) || math.IsNaN(p.Y) || math.Abs(p.X) > maxDrawCoordinate || math.Abs(p.Y) > maxDrawCoordinate {
				return nil, fmt.Errorf("strokes[%d] has a coordinate out of range", i)
			}
		}
		if (stroke.Kind == "rectangle" || stroke.Kind == "ellipse") && len(points) != 2 {
			return nil, fmt.Errorf("strokes[%d]: %s takes exactly two points, opposite corners of its box", i, stroke.Kind)
		}
		a, b := points[0], points[1]
		switch stroke.Kind {
		case "", "line":
			figure[i] = points
		case "rectangle":
			figure[i] = []drawPoint{a, {b.X, a.Y}, b, {a.X, b.Y}, a}
		case "ellipse":
			for k := 0; k <= drawEllipsePoints; k++ {
				sin, cos := math.Sincos(2 * math.Pi * float64(k) / drawEllipsePoints)
				figure[i] = append(figure[i], drawPoint{(a.X+b.X)/2 + (b.X-a.X)/2*sin, (a.Y+b.Y)/2 - (b.Y-a.Y)/2*cos})
			}
		case "curve":
			figure[i] = smoothCurve(points)
		default:
			return nil, fmt.Errorf("strokes[%d]: unknown kind %q", i, stroke.Kind)
		}
	}
	return figure, nil
}

// smoothCurve passes a Catmull-Rom spline through the points.
func smoothCurve(points []drawPoint) []drawPoint {
	steps := max(1, min(drawCurvePoints, (desktop.MaxDragPathPoints-1)/(len(points)-1)))
	at := func(i int) drawPoint { return points[min(max(i, 0), len(points)-1)] }
	out := []drawPoint{points[0]}
	for i := 0; i < len(points)-1; i++ {
		a, b, c, d := at(i-1), at(i), at(i+1), at(i+2)
		for k := 1; k <= steps; k++ {
			t := float64(k) / float64(steps)
			blend := func(a, b, c, d float64) float64 {
				return 0.5 * (2*b + (c-a)*t + (2*a-5*b+4*c-d)*t*t + (3*b-a-3*c+d)*t*t*t)
			}
			out = append(out, drawPoint{blend(a.X, b.X, c.X, d.X), blend(a.Y, b.Y, c.Y, d.Y)})
		}
	}
	return out
}

// thinned drops points of a line too long for one drag, keeping its ends.
func thinned(line []drawPoint) []drawPoint {
	out := make([]drawPoint, desktop.MaxDragPathPoints)
	for i := range out {
		out[i] = line[i*(len(line)-1)/(len(out)-1)]
	}
	return out
}

// placeFigure scales the figure to the sheet, keeping its proportions.
func placeFigure(figure [][]drawPoint, in drawInput, sheet desktop.Rect) (drawFrame, error) {
	x0, y0, x1, y1 := figureBox(figure)
	width, height := x1-x0, y1-y0
	if width <= 0 && height <= 0 {
		return drawFrame{}, errors.New("the figure is a single point")
	}
	at, ok := drawPositions[in.Position]
	if in.Position == "" {
		at, ok = drawPositions["center"], true
	}
	if !ok {
		return drawFrame{}, fmt.Errorf("unknown position %q", in.Position)
	}
	size := float64(defaultDrawSize)
	if in.Size != nil {
		size = math.Min(math.Max(*in.Size, minDrawSize), maxDrawSize)
	}
	// Strokes must stay off the edge, where the app has its resize handles.
	marginX, marginY := float64(sheet.Width)*drawMarginFraction, float64(sheet.Height)*drawMarginFraction
	roomX, roomY := float64(sheet.Width)-2*marginX, float64(sheet.Height)-2*marginY
	scale := math.Inf(1)
	if width > 0 {
		scale = roomX * size / 100 / width
	}
	if height > 0 {
		scale = math.Min(scale, roomY*size/100/height)
	}
	return drawFrame{
		sheet: sheet,
		scale: scale,
		dx:    float64(sheet.X) + marginX + (roomX-width*scale)*at[0] - x0*scale,
		dy:    float64(sheet.Y) + marginY + (roomY-height*scale)*at[1] - y0*scale,
	}, nil
}

// placeBeside puts the figure next to what is drawn already, on the same
// ground. It takes the other side when the one asked for has much less room,
// and returns the side it took.
func placeBeside(figure [][]drawPoint, in drawInput, last drawFrame) (drawFrame, string, error) {
	x0, y0, x1, y1 := figureBox(figure)
	width, height := x1-x0, y1-y0
	if width <= 0 && height <= 0 {
		return drawFrame{}, "", errors.New("the figure is a single point")
	}
	size := float64(defaultBesideSize)
	if in.Size != nil {
		size = math.Min(math.Max(*in.Size, minDrawSize), maxDrawSize)
	}
	sheet, drawn := last.sheet, last.drawn
	marginX, marginY := float64(sheet.Width)*drawMarginFraction, float64(sheet.Height)*drawMarginFraction
	gap := marginX / 2
	left, right := float64(drawn.X)-gap, float64(drawn.X+drawn.Width-1)+gap
	ground := float64(drawn.Y + drawn.Height - 1)
	tall := math.Min(math.Max(float64(drawn.Height)*size/100, marginY), ground-float64(sheet.Y))
	fit := func(room float64) float64 {
		scale := math.Max(room, 0) / math.Max(width, 1e-9)
		if height > 0 {
			scale = math.Min(scale, tall/height)
		}
		return scale
	}
	leftScale, rightScale := fit(left-float64(sheet.X)-marginX), fit(float64(sheet.X+sheet.Width)-marginX-right)
	side, scale, other := "right", rightScale, leftScale
	if in.Beside == "left" {
		side, scale, other = "left", leftScale, rightScale
	}
	if scale < other/2 {
		scale = other
		side = map[string]string{"left": "right", "right": "left"}[side]
	}
	if math.Max(width, height)*scale < marginY {
		return drawFrame{}, "", errors.New("nothing was drawn: there is no room beside the drawing. Tell the user, or draw everything again smaller on a new sheet")
	}
	dx := right - x0*scale
	if side == "left" {
		dx = left - x1*scale
	}
	return drawFrame{sheet: sheet, scale: scale, dx: dx, dy: ground - y1*scale}, side, nil
}

func figureBox(figure [][]drawPoint) (x0, y0, x1, y1 float64) {
	x0, y0, x1, y1 = math.Inf(1), math.Inf(1), math.Inf(-1), math.Inf(-1)
	for _, stroke := range figure {
		for _, p := range stroke {
			x0, x1 = math.Min(x0, p.X), math.Max(x1, p.X)
			y0, y1 = math.Min(y0, p.Y), math.Max(y1, p.Y)
		}
	}
	return
}

func rectOrNil(r desktop.Rect) *desktop.Rect {
	if r.Width <= 0 {
		return nil
	}
	return &r
}
