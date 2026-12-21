package desktopui

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// OverlayWindowOptions configures the Phase 0 click-through, non-focusing
// transparent overlay window for one display.
func OverlayWindowOptions(displayID string, bounds mygo.Rectangle, contentProtection bool) mygo.WindowOptions {
	width, height := bounds.Width, bounds.Height
	if width <= 0 {
		width = 1280
	}
	if height <= 0 {
		height = 720
	}
	position := &mygo.Point{X: bounds.X, Y: bounds.Y}
	return mygo.WindowOptions{
		Title:             "iCode Dive Overlay Probe " + displayID,
		Width:             width,
		Height:            height,
		Position:          position,
		Frameless:         true,
		Transparent:       true,
		DisableShadow:     true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		DisableResize:     true,
		DisableFocus:      true,
		IgnoreMouseEvents: true,
		Panel:             true,
		ContentProtection: contentProtection,
	}
}

// OverlayView returns the native UI content for the overlay probe.
func OverlayView(displayID string) *ui.Content {
	return ui.View(func() { RenderOverlayProbe(displayID) })
}

func RenderOverlayProbe(displayID string) {
	ctx := ui.Current()
	ApplyTransparentRoot(ctx)
	root := s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Background(s.Transparent),
	)
	ui.Box().Style(root).Draw(func(p *ui.Painter, r ui.Rect) {
		DrawOverlayProbe(p, r, displayID)
	})
}

// DrawOverlayProbe paints a transparent-canvas probe with a border, crosshair
// and target marker. It is exported so view tests can inspect the same pixels.
func DrawOverlayProbe(p *ui.Painter, r ui.Rect, displayID string) {
	if p == nil || r.W <= 0 || r.H <= 0 {
		return
	}
	accent := s.RGB(56, 189, 248)
	border := s.RGBA(56, 189, 248, 0.85)
	inset := float32(4)
	x0, y0 := r.X+inset, r.Y+inset
	x1, y1 := r.X+r.W-inset, r.Y+r.H-inset
	p.Line(x0, y0, x1, y0, 2, border)
	p.Line(x0, y1, x1, y1, 2, border)
	p.Line(x0, y0, x0, y1, 2, border)
	p.Line(x1, y0, x1, y1, 2, border)

	cx, cy := r.X+r.W/2, r.Y+r.H/2
	p.Fill(ui.Rect{X: cx - 14, Y: cy - 14, W: 28, H: 28}, s.RGBA(56, 189, 248, 0.22), 14)
	p.Fill(ui.Rect{X: cx - 4, Y: cy - 4, W: 8, H: 8}, accent, 4)
	p.Line(cx-28, cy, cx+28, cy, 2, border)
	p.Line(cx, cy-28, cx, cy+28, 2, border)

	label := "Overlay probe"
	if displayID != "" {
		label = "Overlay probe · " + displayID
	}
	layout := p.ShapeText(label, s.FontSize(12), 0)
	p.Text(layout, r.X+16, r.Y+28, accent)
}
