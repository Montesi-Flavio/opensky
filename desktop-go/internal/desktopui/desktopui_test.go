package desktopui

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func TestOverlayWindowOptions(t *testing.T) {
	bounds := mygo.Rectangle{X: -1920, Y: 0, Width: 1920, Height: 1080}
	opts := OverlayWindowOptions("left", bounds, true)
	if !opts.Transparent || !opts.IgnoreMouseEvents || !opts.DisableFocus || !opts.AlwaysOnTop {
		t.Fatalf("overlay must be transparent, click-through, non-focusing and always-on-top: %+v", opts)
	}
	if !opts.Frameless || !opts.SkipTaskbar || !opts.DisableResize || !opts.ContentProtection {
		t.Fatalf("overlay options missing frameless/skip-taskbar/no-resize/content-protection: %+v", opts)
	}
	if opts.Position == nil || opts.Position.X != bounds.X || opts.Position.Y != bounds.Y {
		t.Fatalf("overlay position = %+v, want %+v", opts.Position, bounds)
	}
	if opts.Width != bounds.Width || opts.Height != bounds.Height {
		t.Fatalf("overlay size = %dx%d, want %dx%d", opts.Width, opts.Height, bounds.Width, bounds.Height)
	}
}

func TestOverlayProbeKeepsTransparentPixels(t *testing.T) {
	tt := ui.NewTester(func() { RenderOverlayProbe("test-display") }, 320, 180)
	defer tt.Close()
	img := tt.Image()
	for _, pt := range [][2]int{{1, 1}, {2, 2}, {318, 178}, {160, 12}} {
		if c := img.RGBAAt(pt[0], pt[1]); c.A != 0 {
			t.Fatalf("pixel %v is not transparent: %+v", pt, c)
		}
	}
	if c := img.RGBAAt(160, 90); c.A == 0 {
		t.Fatal("overlay center marker was not painted")
	}
}

func TestBarWindowOptions(t *testing.T) {
	opts := BarWindowOptions()
	if !opts.Transparent || !opts.Frameless || !opts.AlwaysOnTop || !opts.SkipTaskbar || !opts.DisableResize {
		t.Fatalf("bar options missing transparent/frameless/always-on-top flags: %+v", opts)
	}
	if opts.Width <= 0 || opts.Height <= 0 {
		t.Fatalf("bar size = %dx%d", opts.Width, opts.Height)
	}
}

func TestProbeIconPNG(t *testing.T) {
	data, err := ProbeIconPNG()
	if err != nil {
		t.Fatalf("ProbeIconPNG: %v", err)
	}
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("decode icon: %v", err)
	}
	if img.Bounds().Dx() != 32 || img.Bounds().Dy() != 32 {
		t.Fatalf("icon size = %v", img.Bounds())
	}
}
