// Command dive-probe is the Phase 0 MyGo capability probe for iCode Dive.
//
// It is intentionally standalone: it does not touch the Electron desktop app,
// the sidecar protocol, or release packaging. Each subcommand prints a JSON
// result on stdout and exits non-zero when the probe fails.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	probeaudio "github.com/icodehq/icode-dive/desktop-go/internal/audio"
	"github.com/icodehq/icode-dive/desktop-go/internal/desktopui"
	"github.com/icodehq/icode-dive/desktop-go/internal/probe"
	"github.com/icodehq/icode-dive/desktop-go/internal/sidecarclient"
)

const defaultProbeDuration = 6 * time.Second

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		usage(stderr)
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	var (
		report *probe.Report
		err    error
	)
	switch args[0] {
	case "help", "-h", "--help":
		usage(stdout)
		return 0
	case "overlay":
		report, err = runOverlay(ctx, args[1:], stderr)
	case "bar":
		report, err = runBar(ctx, args[1:], stderr)
	case "host":
		report, err = runHost(ctx, args[1:], stderr, false, "host")
	case "all":
		report, err = runHost(ctx, args[1:], stderr, true, "all")
	case "audio":
		report, err = runAudio(ctx, args[1:], stderr)
	case "sidecar":
		report, err = runSidecar(ctx, args[1:], stderr)
	default:
		fmt.Fprintf(stderr, "unknown probe %q\n\n", args[0])
		usage(stderr)
		return 2
	}
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if report == nil {
		report = probe.New(args[0])
	}
	if err != nil {
		report.Fail(err)
	}
	if writeErr := report.Write(stdout); writeErr != nil {
		fmt.Fprintf(stderr, "write report: %v\n", writeErr)
		return 1
	}
	if !report.OK {
		return 1
	}
	return 0
}

func usage(w io.Writer) {
	fmt.Fprint(w, `iCode Dive MyGo Phase 0 probe

Usage:
  dive-probe overlay [--duration 6s] [--display all|primary|<id>] [--content-protection]
  dive-probe bar     [--duration 6s]
  dive-probe host    [--duration 6s] [--content-protection] [--secrets] [--tray] [--shortcut]
  dive-probe all     [same flags as host; also opens overlay windows on every display]
  dive-probe audio   [--duration 3s] [--device <id>] [--sample-rate 16000] [--channels 1] [--play]
  dive-probe sidecar --binary <sidecar-binary> [--bridge mock] [--data-dir <dir>]

Each probe writes one JSON report to stdout. Window probes open real native
windows and auto-quit after --duration so they can be checked by hand.
`)
}

func newFlagSet(name string, stderr io.Writer) *flag.FlagSet {
	fs := flag.NewFlagSet("dive-probe "+name, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func initApp() {
	mygo.App.SetName("iCode Dive Probe")
	mygo.App.SetVersion("phase0")
}

func displayInfo(d mygo.Display) map[string]any {
	return map[string]any{
		"id":          d.ID,
		"label":       d.Label,
		"x":           d.Bounds.X,
		"y":           d.Bounds.Y,
		"width":       d.Bounds.Width,
		"height":      d.Bounds.Height,
		"scaleFactor": d.ScaleFactor,
		"rotation":    d.Rotation,
		"primary":     d.Primary,
	}
}

func displayInfos(displays []mygo.Display) []map[string]any {
	out := make([]map[string]any, 0, len(displays))
	for _, d := range displays {
		out = append(out, displayInfo(d))
	}
	return out
}

func selectDisplays(displays []mygo.Display, selector string) ([]mygo.Display, error) {
	selector = strings.TrimSpace(selector)
	switch strings.ToLower(selector) {
	case "", "all":
		if len(displays) == 0 {
			return nil, errors.New("no displays reported")
		}
		return displays, nil
	case "primary":
		for _, d := range displays {
			if d.Primary {
				return []mygo.Display{d}, nil
			}
		}
		if len(displays) > 0 {
			return []mygo.Display{displays[0]}, nil
		}
		return nil, errors.New("no primary display reported")
	default:
		for _, d := range displays {
			if strconv.FormatInt(d.ID, 10) == selector || strings.EqualFold(d.Label, selector) {
				return []mygo.Display{d}, nil
			}
		}
		return nil, fmt.Errorf("display %q not found", selector)
	}
}

func scheduleQuit(duration time.Duration) *time.Timer {
	if duration <= 0 {
		duration = defaultProbeDuration
	}
	return time.AfterFunc(duration, func() { mygo.App.Quit() })
}

func runOverlay(ctx context.Context, args []string, stderr io.Writer) (*probe.Report, error) {
	fs := newFlagSet("overlay", stderr)
	duration := fs.Duration("duration", defaultProbeDuration, "how long to keep the probe windows open")
	displaySelector := fs.String("display", "all", "display: all, primary, id, or label")
	contentProtection := fs.Bool("content-protection", false, "exclude probe windows from screenshots/recordings")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	report := probe.New("overlay")
	report.Set("durationMs", duration.Milliseconds())
	report.Set("contentProtection", *contentProtection)

	initApp()
	var (
		quitTimer *time.Timer
		runErr    error
	)
	mygo.App.WhenReady(func() {
		displays, err := selectDisplays(mygo.Screen.Displays(), *displaySelector)
		if err != nil {
			runErr = err
			mygo.App.Quit()
			return
		}
		report.Set("allDisplays", displayInfos(mygo.Screen.Displays()))
		report.Set("targetDisplays", displayInfos(displays))
		windows := 0
		for _, d := range displays {
			id := strconv.FormatInt(d.ID, 10)
			if d.Label != "" {
				id += ":" + d.Label
			}
			opts := desktopui.OverlayWindowOptions(id, d.Bounds, *contentProtection)
			opts.Content = desktopui.OverlayView(id)
			win := mygo.NewWindow(opts)
			if *contentProtection {
				win.SetContentProtection(true)
			}
			windows++
		}
		report.Set("overlayWindows", windows)
		quitTimer = scheduleQuit(*duration)
	})
	stopCancel := context.AfterFunc(ctx, func() { mygo.App.Quit() })
	defer stopCancel()
	appErr := mygo.App.Run()
	if quitTimer != nil {
		quitTimer.Stop()
	}
	if appErr != nil {
		return report, appErr
	}
	if runErr != nil {
		return report, runErr
	}
	return report, nil
}

func runBar(ctx context.Context, args []string, stderr io.Writer) (*probe.Report, error) {
	fs := newFlagSet("bar", stderr)
	duration := fs.Duration("duration", defaultProbeDuration, "how long to keep the bar probe open")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	report := probe.New("bar")
	report.Set("durationMs", duration.Milliseconds())

	initApp()
	var (
		quitTimer *time.Timer
		runErr    error
	)
	mygo.App.WhenReady(func() {
		opts := desktopui.BarWindowOptions()
		var win *mygo.Window
		opts.Content = ui.View(func() { desktopui.RenderBarProbe(win) })
		win = mygo.NewWindow(opts)
		report.Set("window", map[string]any{
			"width":         opts.Width,
			"height":        opts.Height,
			"transparent":   opts.Transparent,
			"frameless":     opts.Frameless,
			"alwaysOnTop":   opts.AlwaysOnTop,
			"skipTaskbar":   opts.SkipTaskbar,
			"disableResize": opts.DisableResize,
		})
		report.Set("manualChecks", []string{
			"window is transparent and floating",
			"drag the blue dot to move the window",
			"hover text/buttons to see native tooltips",
			"click Click-through 3s: clicks pass through for 3 seconds, then input returns",
		})
		quitTimer = scheduleQuit(*duration)
	})
	stopCancel := context.AfterFunc(ctx, func() { mygo.App.Quit() })
	defer stopCancel()
	appErr := mygo.App.Run()
	if quitTimer != nil {
		quitTimer.Stop()
	}
	if appErr != nil {
		return report, appErr
	}
	if runErr != nil {
		return report, runErr
	}
	return report, nil
}

func runHost(ctx context.Context, args []string, stderr io.Writer, withOverlay bool, probeName string) (*probe.Report, error) {
	fs := newFlagSet(probeName, stderr)
	duration := fs.Duration("duration", defaultProbeDuration, "how long to keep the probe open")
	contentProtection := fs.Bool("content-protection", true, "enable content protection on probe windows")
	testSecrets := fs.Bool("secrets", false, "test OS credential store set/get/delete")
	enableTray := fs.Bool("tray", true, "create a tray icon with a menu")
	enableShortcut := fs.Bool("shortcut", true, "register the CmdOrCtrl+Shift+Space global shortcut")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	report := probe.New(probeName)
	report.Set("durationMs", duration.Milliseconds())
	report.Set("contentProtection", *contentProtection)

	initApp()
	var (
		quitTimer *time.Timer
		trayRef   *mygo.Tray
		winRef    atomic.Pointer[mygo.Window]
		shortcut  atomic.Int64
		runErr    error
	)
	mygo.App.WhenReady(func() {
		displays := mygo.Screen.Displays()
		cursor := mygo.Screen.CursorScreenPoint()
		report.Set("displays", displayInfos(displays))
		report.Set("cursor", map[string]int{"x": cursor.X, "y": cursor.Y})

		if *enableShortcut {
			err := mygo.GlobalShortcut.RegisterWith(
				"CmdOrCtrl+Shift+Space",
				mygo.GlobalShortcutOptions{
					ID:          "dive-probe-shortcut",
					Description: "iCode Dive MyGo probe shortcut",
				},
				func() {
					n := shortcut.Add(1)
					if win := winRef.Load(); win != nil {
						win.SetTitle(fmt.Sprintf("iCode Dive — MyGo Phase 0 Probe (shortcut %d)", n))
					}
				},
			)
			report.Set("shortcutRegistered", err == nil)
			if err != nil {
				report.Set("shortcutError", err.Error())
				runErr = fmt.Errorf("register global shortcut: %w", err)
			}
		}

		if *enableTray {
			icon, err := desktopui.ProbeIconPNG()
			if err != nil {
				runErr = fmt.Errorf("generate tray icon: %w", err)
				mygo.App.Quit()
				return
			}
			menu := mygo.NewMenu([]*mygo.MenuItem{
				{Label: "Quit probe", Click: func(*mygo.MenuItem, *mygo.Window) { mygo.App.Quit() }},
			})
			tray, err := mygo.NewTray(mygo.TrayOptions{
				ID:      "dive-probe",
				Icon:    icon,
				ToolTip: "iCode Dive MyGo probe",
				Menu:    menu,
			})
			report.Set("trayCreated", err == nil)
			if err != nil {
				report.Set("trayError", err.Error())
				runErr = fmt.Errorf("create tray: %w", err)
			} else {
				trayRef = tray
			}
		}

		if *testSecrets {
			service := mygo.Secrets.Service("dev.icode.dive.probe")
			setErr := service.Set("probe-key", []byte("probe-ok"))
			if setErr != nil {
				report.Set("secretsRoundTrip", false)
				report.Set("secretsError", setErr.Error())
				if runErr == nil {
					runErr = fmt.Errorf("secret store set: %w", setErr)
				}
			} else {
				value, getErr := service.Get("probe-key")
				delErr := service.Delete("probe-key")
				ok := getErr == nil && string(value) == "probe-ok" && delErr == nil
				report.Set("secretsRoundTrip", ok)
				if getErr != nil {
					report.Set("secretsGetError", getErr.Error())
				}
				if delErr != nil {
					report.Set("secretsDeleteError", delErr.Error())
				}
				if !ok && runErr == nil {
					runErr = errors.New("secret store round trip failed")
				}
			}
		}

		lines := []string{
			fmt.Sprintf("Platform: %s/%s · %s", runtime.GOOS, runtime.GOARCH, runtime.Version()),
			fmt.Sprintf("Displays: %d · Cursor: %d,%d", len(displays), cursor.X, cursor.Y),
			fmt.Sprintf("Content protection: %v", *contentProtection),
			fmt.Sprintf("Shortcut registered: %v", *enableShortcut && report.Details["shortcutError"] == nil),
			fmt.Sprintf("Tray created: %v", *enableTray && report.Details["trayError"] == nil),
		}
		if *testSecrets {
			lines = append(lines, fmt.Sprintf("Secret store round trip: %v", report.Details["secretsRoundTrip"]))
		}
		opts := desktopui.HostWindowOptions(*contentProtection)
		opts.Content = ui.View(func() {
			desktopui.RenderHostProbe("iCode Dive — MyGo Phase 0 Probe", lines)
		})
		win := mygo.NewWindow(opts)
		winRef.Store(win)
		if *contentProtection {
			win.SetContentProtection(true)
		}

		if withOverlay {
			windows := 0
			for _, d := range displays {
				id := strconv.FormatInt(d.ID, 10)
				if d.Label != "" {
					id += ":" + d.Label
				}
				overlayOpts := desktopui.OverlayWindowOptions(id, d.Bounds, *contentProtection)
				overlayOpts.Content = desktopui.OverlayView(id)
				overlayWin := mygo.NewWindow(overlayOpts)
				if *contentProtection {
					overlayWin.SetContentProtection(true)
				}
				windows++
			}
			report.Set("overlayWindows", windows)
		}
		quitTimer = scheduleQuit(*duration)
	})
	stopCancel := context.AfterFunc(ctx, func() { mygo.App.Quit() })
	defer stopCancel()
	appErr := mygo.App.Run()
	if quitTimer != nil {
		quitTimer.Stop()
	}
	report.Set("shortcutPresses", shortcut.Load())
	mygo.GlobalShortcut.UnregisterAll()
	if trayRef != nil {
		trayRef.Destroy()
	}
	if appErr != nil {
		return report, appErr
	}
	if runErr != nil {
		return report, runErr
	}
	return report, nil
}

func runAudio(ctx context.Context, args []string, stderr io.Writer) (*probe.Report, error) {
	fs := newFlagSet("audio", stderr)
	duration := fs.Duration("duration", 3*time.Second, "capture duration")
	device := fs.String("device", "", "capture device id (empty uses default microphone)")
	sampleRate := fs.Int("sample-rate", 16000, "capture sample rate")
	channels := fs.Int("channels", 1, "capture channels")
	play := fs.Bool("play", false, "play captured samples after recording")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	report := probe.New("audio")
	res, err := probeaudio.Probe(ctx, probeaudio.Options{
		DeviceID:   *device,
		Duration:   *duration,
		SampleRate: *sampleRate,
		Channels:   *channels,
		Play:       *play,
	})
	if err != nil {
		return report, err
	}
	report.Set("result", res)
	if res.PlaybackError != "" {
		return report, fmt.Errorf("playback: %s", res.PlaybackError)
	}
	return report, nil
}

func runSidecar(ctx context.Context, args []string, stderr io.Writer) (*probe.Report, error) {
	fs := newFlagSet("sidecar", stderr)
	binary := fs.String("binary", os.Getenv("ICODE_DIVE_SIDECAR_BIN"), "path to the existing icode-dive sidecar binary")
	bridge := fs.String("bridge", "mock", "desktop bridge passed to sidecar")
	dataDir := fs.String("data-dir", "", "probe data directory (empty creates a temporary directory)")
	callTimeout := fs.Duration("call-timeout", 5*time.Second, "timeout per JSON-RPC call")
	if err := fs.Parse(args); err != nil {
		return nil, err
	}
	report := probe.New("sidecar")
	if strings.TrimSpace(*binary) == "" {
		return report, errors.New("--binary (or ICODE_DIVE_SIDECAR_BIN) is required")
	}
	res, err := sidecarclient.Probe(ctx, sidecarclient.ProbeOptions{
		Binary:      *binary,
		Bridge:      *bridge,
		DataDir:     *dataDir,
		Stderr:      stderr,
		CallTimeout: *callTimeout,
	})
	if err != nil {
		return report, err
	}
	report.Set("result", res)
	return report, nil
}
