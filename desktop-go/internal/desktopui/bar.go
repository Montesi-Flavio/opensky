package desktopui

import (
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// BarWindowOptions configures the floating transparent Dive Bar probe window.
func BarWindowOptions() mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:             "iCode Dive Bar Probe",
		Width:             320,
		Height:            48,
		UseContentSize:    true,
		Frameless:         true,
		Transparent:       true,
		DisableShadow:     true,
		AlwaysOnTop:       true,
		SkipTaskbar:       true,
		DisableResize:     true,
		DisableMinimize:   true,
		DisableMaximize:   true,
		DisableFullScreen: true,
	}
}

// RenderBarProbe draws the bar probe. The drag handle uses MyGo native
// DragWindow, the tooltip uses the native UI tooltip layer, and the button
// temporarily switches the window to click-through and restores it after 3s.
func RenderBarProbe(win *mygo.Window) {
	ctx := ui.Current()
	ApplyTransparentRoot(ctx)

	var clickThrough atomic.Bool
	root := s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(4),
		s.Background(s.Transparent),
	)
	pill := s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Align(s.Center),
		s.Gap(8),
		s.Padding(s.Pad(0, 10)),
		s.Radius(24),
		s.Background(s.RGBA(17, 24, 39, 0.94)),
		s.BorderWidth(1),
		s.BorderColor(s.RGBA(255, 255, 255, 0.16)),
	)
	dot := s.Of(
		s.Width(16),
		s.Height(16),
		s.Radius(8),
		s.Background(s.RGB(56, 189, 248)),
	)
	labelStyle := s.Of(
		s.FontSize(13),
		s.TextColor(s.RGB(255, 255, 255)),
		s.NoShrink(true),
	)

	ui.Box().Style(root).Children(func() {
		ui.Row().Style(pill).Children(func() {
			ui.Box().Style(dot).DragWindow().Tooltip("Drag the bar probe")
			ui.Text("Dive Bar probe").Style(labelStyle).Tooltip("Hover tooltip from MyGo native UI")
			ui.Button("Click-through 3s").
				Style(s.FontSize(11)).
				Tooltip("Ignore mouse events for 3 seconds, then restore click input").
				OnClick(func() {
					if win == nil || !clickThrough.CompareAndSwap(false, true) {
						return
					}
					win.SetIgnoreMouseEvents(true)
					time.AfterFunc(3*time.Second, func() {
						win.SetIgnoreMouseEvents(false)
						clickThrough.Store(false)
					})
				})
		})
	})
}
