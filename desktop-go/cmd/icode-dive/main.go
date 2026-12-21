// Command icode-dive is the Phase 1 Go host skeleton for the MyGo migration.
//
// --smoke runs the host core headlessly against a sidecar child process and
// prints a JSON result. The default mode opens a minimal native status window
// around the same host core; full window/console UI migration follows in later
// phases.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"time"

	"github.com/egoist/mygo"
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"

	"github.com/icodehq/icode-dive/desktop-go/internal/app"
	"github.com/icodehq/icode-dive/desktop-go/internal/desktopui"
	"github.com/icodehq/icode-dive/desktop-go/internal/sidecarclient"
)

const hostVersion = "phase1"

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	fs := flag.NewFlagSet("icode-dive", flag.ContinueOnError)
	fs.SetOutput(stderr)
	smoke := fs.Bool("smoke", false, "run host/sidecar smoke test headlessly and print JSON")
	userDataDir := fs.String("user-data-dir", "", "override the Electron-compatible userData directory")
	sidecarPath := fs.String("sidecar", "", "path to the icode-dive-sidecar binary")
	pingTimeout := fs.Duration("ping-timeout", 10*time.Second, "timeout waiting for sidecar ping")
	if err := fs.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return 0
		}
		return 2
	}

	env := append([]string(nil), os.Environ()...)
	envMap := app.EnvMap(env)
	overrideDir := strings.TrimSpace(*userDataDir)
	if *smoke && overrideDir == "" {
		dir, err := os.MkdirTemp("", "icode-dive-host-smoke-")
		if err != nil {
			fmt.Fprintf(stderr, "create smoke userData directory: %v\n", err)
			return 1
		}
		defer os.RemoveAll(dir)
		overrideDir = dir
	}
	if overrideDir != "" {
		envMap["ICODE_DIVE_USER_DATA_DIR"] = overrideDir
	}
	paths, err := app.ResolvePaths(app.PathOptions{GOOS: runtime.GOOS, Env: envMap})
	if err != nil {
		fmt.Fprintf(stderr, "resolve paths: %v\n", err)
		return 1
	}

	binary := strings.TrimSpace(*sidecarPath)
	if binary == "" {
		cwd, _ := os.Getwd()
		binary = app.ResolveSidecarBinary(app.SidecarBinaryOptions{
			GOOS:   runtime.GOOS,
			Env:    envMap,
			AppDir: cwd,
		})
	}
	if *smoke {
		if _, ok := envMap["ICODE_DIVE_BRIDGE"]; !ok {
			env = append(env, "ICODE_DIVE_BRIDGE=mock")
		}
		return runSmoke(paths, binary, env, *pingTimeout, stdout, stderr)
	}
	return runGUI(paths, binary, env, *pingTimeout, stderr)
}

type smokeResult struct {
	OK                   bool                      `json:"ok"`
	Error                string                    `json:"error,omitempty"`
	UserDataDir          string                    `json:"userDataDir"`
	DataDir              string                    `json:"dataDir"`
	SidecarBinary        string                    `json:"sidecarBinary"`
	Status               sidecarclient.Status      `json:"status"`
	Config               *sidecarclient.ConfigView `json:"config,omitempty"`
	ActiveWindow         json.RawMessage           `json:"activeWindow,omitempty"`
	Settings             app.SettingsSnapshot      `json:"settings"`
	LegacyElectronSecret bool                      `json:"legacyElectronSecret"`
}

func runSmoke(paths app.Paths, sidecarBinary string, env []string, pingTimeout time.Duration, stdout, stderr io.Writer) int {
	result := smokeResult{
		UserDataDir:   paths.UserDataDir,
		DataDir:       paths.DataDir,
		SidecarBinary: sidecarBinary,
	}
	legacy, legacyErr := app.HasLegacyElectronSecret(paths.SecretsFile)
	if legacyErr == nil {
		result.LegacyElectronSecret = legacy
	}
	host, err := app.NewHost(app.HostOptions{
		Paths:         paths,
		SidecarBinary: sidecarBinary,
		Env:           env,
		Secrets:       &app.MemorySecretStore{},
	})
	if err != nil {
		result.Error = err.Error()
		return writeSmokeResult(stdout, stderr, result)
	}

	ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
	defer cancel()
	if err := host.StartAndWait(ctx, pingTimeout); err != nil {
		result.Error = err.Error()
		result.Status = host.Supervisor().Status()
		_ = host.Shutdown()
		return writeSmokeResult(stdout, stderr, result)
	}
	result.Status = host.Supervisor().Status()
	result.Config = host.Supervisor().Configuration()
	if raw, err := host.Supervisor().QueryActiveWindow(ctx); err != nil {
		result.Error = "window.active: " + err.Error()
	} else {
		result.ActiveWindow = raw
	}
	result.Settings = host.Snapshot()
	if shutdownErr := host.Shutdown(); shutdownErr != nil && result.Error == "" {
		result.Error = "shutdown: " + shutdownErr.Error()
	}
	result.OK = result.Error == ""
	return writeSmokeResult(stdout, stderr, result)
}

func writeSmokeResult(stdout, stderr io.Writer, result smokeResult) int {
	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	if err := enc.Encode(result); err != nil {
		fmt.Fprintf(stderr, "write smoke result: %v\n", err)
		return 1
	}
	if !result.OK {
		return 1
	}
	return 0
}

func runGUI(paths app.Paths, sidecarBinary string, env []string, pingTimeout time.Duration, stderr io.Writer) int {
	legacySecret, _ := app.HasLegacyElectronSecret(paths.SecretsFile)

	var (
		statusSig *ui.Signal[string]
		configSig *ui.Signal[string]
		viewCtx   atomic.Pointer[ui.Context]
		started   atomic.Bool
	)

	statusText := func(status sidecarclient.Status) string {
		if status.Alive {
			return fmt.Sprintf("Sidecar: running (pid %d)", status.PID)
		}
		if strings.TrimSpace(status.Message) != "" {
			return "Sidecar: " + status.Message
		}
		return "Sidecar: stopped"
	}
	configText := func(cfg *sidecarclient.ConfigView) string {
		if cfg == nil {
			return "Config: unavailable"
		}
		return fmt.Sprintf("Policy: %s · Bridge: %s · Sidecar %s", cfg.Policy, cfg.Bridge, cfg.Version)
	}
	updateStatus := func(status sidecarclient.Status) {
		text := statusText(status)
		if ctx := viewCtx.Load(); ctx != nil && statusSig != nil {
			ctx.Post(func() { statusSig.Set(text) })
		}
	}
	updateConfig := func(cfg *sidecarclient.ConfigView) {
		text := configText(cfg)
		if ctx := viewCtx.Load(); ctx != nil && configSig != nil {
			ctx.Post(func() { configSig.Set(text) })
		}
	}

	host, err := app.NewHost(app.HostOptions{
		Paths:           paths,
		SidecarBinary:   sidecarBinary,
		Env:             env,
		LogWriter:       stderr,
		OnStatus:        updateStatus,
		OnConfigChanged: updateConfig,
	})
	if err != nil {
		fmt.Fprintf(stderr, "create host: %v\n", err)
		return 1
	}

	mygo.App.SetName("iCode Dive")
	mygo.App.SetVersion(hostVersion)
	mygo.App.WhenReady(func() {
		statusSig = ui.NewSignal(statusText(host.Supervisor().Status()))
		configSig = ui.NewSignal(configText(host.Supervisor().Configuration()))

		opts := desktopui.HostWindowOptions(host.Settings().Current().ContentProtection)
		opts.Title = "iCode Dive — Go host skeleton"
		opts.Width = 600
		opts.Height = 280
		opts.Content = ui.View(func() {
			ctx := ui.Current()
			viewCtx.Store(ctx)
			ui.Column().Style(s.Of(
				s.Width(s.Fill),
				s.Height(s.Fill),
				s.Padding(18),
				s.Gap(8),
			)).Children(func() {
				ui.Text("iCode Dive — Go host skeleton").Style(s.Of(s.FontSize(16)))
				ui.Text(statusSig).Style(s.Of(s.FontSize(13)))
				ui.Text(configSig).Style(s.Of(s.FontSize(12)))
				ui.Text("User data: " + paths.UserDataDir).Style(s.Of(s.FontSize(11)))
				ui.Text("Sidecar: " + sidecarBinary).Style(s.Of(s.FontSize(11)))
				if legacySecret {
					ui.Text("Legacy Electron API key detected — re-entry or migration needed.").Style(s.Of(s.FontSize(11)))
				}
			})
		})
		win := mygo.NewWindow(opts)
		if host.Settings().Current().ContentProtection {
			win.SetContentProtection(true)
		}
		win.OnReadyToShow(func() {
			if !started.CompareAndSwap(false, true) {
				return
			}
			if err := host.Start(); err != nil {
				if ctx := viewCtx.Load(); ctx != nil {
					ctx.Post(func() { statusSig.Set("Sidecar: failed to start: " + err.Error()) })
				}
				return
			}
			go func() {
				ctx, cancel := context.WithTimeout(context.Background(), pingTimeout)
				defer cancel()
				if err := host.Supervisor().WaitForPing(ctx, pingTimeout); err != nil {
					if c := viewCtx.Load(); c != nil {
						c.Post(func() { configSig.Set("Sidecar did not become ready: " + err.Error()) })
					}
					return
				}
				if err := host.RefreshConfig(ctx); err != nil {
					if c := viewCtx.Load(); c != nil {
						c.Post(func() { configSig.Set("Config error: " + err.Error()) })
					}
				}
			}()
		})
	})
	appErr := mygo.App.Run()
	shutdownErr := host.Shutdown()
	if appErr != nil {
		fmt.Fprintf(stderr, "desktop app: %v\n", appErr)
		return 1
	}
	if shutdownErr != nil {
		fmt.Fprintf(stderr, "shutdown sidecar: %v\n", shutdownErr)
		return 1
	}
	return 0
}
