package desktopui

import (
	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// HostWindowOptions configures the regular host probe window.
func HostWindowOptions(contentProtection bool) mygo.WindowOptions {
	return mygo.WindowOptions{
		Title:             "iCode Dive — MyGo Phase 0 Probe",
		Width:             480,
		Height:            300,
		MinWidth:          360,
		MinHeight:         220,
		ContentProtection: contentProtection,
	}
}

// RenderHostProbe draws a simple native UI view with probe facts.
func RenderHostProbe(title string, lines []string) {
	ui.Column().Style(s.Of(
		s.Width(s.Fill),
		s.Height(s.Fill),
		s.Padding(18),
		s.Gap(8),
	)).Children(func() {
		ui.Text(title).Style(s.Of(s.FontSize(16)))
		for _, line := range lines {
			ui.Text(line).Style(s.Of(s.FontSize(12)))
		}
	})
}
