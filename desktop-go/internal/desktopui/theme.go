package desktopui

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// ApplyTransparentRoot clears MyGo's default opaque theme and root background so
// transparent windows emit true Alpha=0 pixels where nothing is drawn.
func ApplyTransparentRoot(ctx *ui.Context) {
	if ctx == nil {
		return
	}
	light := *ui.LightTheme()
	dark := *ui.DarkTheme()
	light.Background = s.Transparent
	dark.Background = s.Transparent
	ctx.SetThemes(&light, &dark)
	ctx.Root().Style(s.Background(s.Transparent))
}
