package tools

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
)

const maxOpenAppArgs = 10

type OpenURLTool struct{}

type openURLInput struct {
	URL string `json:"url"`
}

func (OpenURLTool) Name() string {
	return "open_url"
}

func (OpenURLTool) Description() string {
	return "Open an http or https URL in the default browser. Also for a web search the user asks for: open the search page with their words in the query, for example https://www.google.com/search?q=..."
}

func (OpenURLTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"url": map[string]any{"type": "string"},
		},
		"required":             []string{"url"},
		"additionalProperties": false,
	}
}

func (OpenURLTool) Idempotent() bool {
	return false
}

func (OpenURLTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in openURLInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	rawURL := strings.TrimSpace(in.URL)
	if rawURL == "" {
		return ToolResult{OK: false, Error: "url is required"}
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Host == "" {
		return ToolResult{OK: false, Error: "invalid url"}
	}
	scheme := strings.ToLower(parsed.Scheme)
	if scheme != "http" && scheme != "https" {
		return ToolResult{OK: false, Error: "only http and https URLs are allowed"}
	}
	description := fmt.Sprintf("Opened URL %s.", rawURL)
	report := ActionReport{Text: rawURL}
	return executeAndObserveWithDelay(ctx, openObservationEnv(env), desktop.Action{
		Type: "open_url",
		Text: rawURL,
	}, description, openActionSettle(env), &report)
}

type OpenAppTool struct{}

type openAppInput struct {
	Path string   `json:"path,omitempty"`
	Name string   `json:"name,omitempty"`
	Args []string `json:"args,omitempty"`
	// NewWindow starts the app even if it is already open.
	NewWindow bool `json:"new_window,omitempty"`
}

func (OpenAppTool) Name() string {
	return "open_app"
}

const openAppDescription = "Open an application. Prefer name: the app's name as it appears to the user (on Windows, as the Start menu or the desktop shows it, for example \"DGPresenze\" or \"Google Chrome\"; say it as the user did, do not translate it: \"Blocco note\", not \"Notepad\"; on macOS and Linux, its app name, for example Safari or Firefox). Use path only for the absolute path of an existing executable. On Windows, if the app is already open its window is brought to the front instead of opening it again; set new_window only when the user asks for another window. On Windows a name that matches no app exactly is not opened: the error lists the closest app names, so call open_app again with the exact one the user means, or ask the user. Never guess a path, and never press Enter in the Start menu search unless the app itself is the selected result: otherwise Windows searches the web."

func (OpenAppTool) Description() string {
	return openAppDescription
}

func (t OpenAppTool) DescriptionWithOptions(opts DefinitionOptions) string {
	if !opts.FileSearch {
		return t.Description()
	}
	return openAppDescription + " If neither the name nor the path is known, use find_files first."
}

func (t OpenAppTool) InputSchemaWithOptions(DefinitionOptions) map[string]any {
	return t.InputSchema()
}

func (OpenAppTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{
				"type":        "string",
				"maxLength":   80,
				"description": "Installed application name, as the user sees it (Start menu or desktop shortcut name on Windows).",
			},
			"path": map[string]any{"type": "string"},
			"args": map[string]any{
				"type":     "array",
				"maxItems": maxOpenAppArgs,
				"items":    map[string]any{"type": "string"},
			},
			"new_window": map[string]any{
				"type":        "boolean",
				"description": "Open another window or instance although the app is already open. Only when the user asks for one.",
			},
		},
		"additionalProperties": false,
	}
}

func (OpenAppTool) Idempotent() bool {
	return false
}

func (OpenAppTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in openAppInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	rawPath := strings.TrimSpace(in.Path)
	rawName := strings.TrimSpace(in.Name)
	if rawPath == "" && rawName == "" {
		return ToolResult{OK: false, Error: "name or path is required"}
	}
	if rawPath != "" && rawName != "" {
		return ToolResult{OK: false, Error: "provide either name or path, not both"}
	}
	if len(in.Args) > maxOpenAppArgs {
		return ToolResult{OK: false, Error: fmt.Sprintf("at most %d args are allowed", maxOpenAppArgs)}
	}
	args := append([]string(nil), in.Args...)
	openEnv := openObservationEnv(env)
	hint := func(message string) string {
		if !env.DefinitionOptions.FileSearch {
			return message + ". Do not guess another path: ask the user for the app's exact name or path."
		}
		return withExecutableSuggestions(ctx, message, rawPath)
	}
	if rawName != "" {
		if err := validateOpenAppName(rawName); err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}
		if len(installedAppRootsFunc()) == 0 {
			// No shortcut folders on this platform: let the bridge
			// resolve the name (macOS LaunchServices, Linux desktop entries).
			description := fmt.Sprintf("Opened application %s.", rawName)
			report := ActionReport{Text: rawName}
			return executeAndObserveWithDelay(ctx, openEnv, desktop.Action{
				Type:       "open_app",
				Text:       rawName,
				Args:       args,
				NameLookup: true,
			}, description, openActionSettle(env), &report)
		}
		rawPath = rawName
	}
	if !filepath.IsAbs(rawPath) {
		target, errText := resolveInstalledApp(ctx, env.Desktop, rawPath)
		if target == nil {
			if errText == "" {
				return ToolResult{OK: false, Error: hint("path must be absolute or the name of an installed app")}
			}
			if env.DefinitionOptions.FileSearch {
				errText += " You can also look for its executable with find_files."
			}
			return ToolResult{OK: false, Error: errText}
		}
		if !in.NewWindow && len(args) == 0 {
			if result, open := showOpenApp(ctx, openEnv, *target); open {
				return result
			}
		}
		description := fmt.Sprintf("Opened application %s.", target.Name)
		report := ActionReport{Text: target.Name}
		return openAndShow(ctx, openEnv, *target, desktop.Action{
			Type: "open_app",
			Text: target.Path,
			Args: args,
		}, description, openActionSettle(env), &report)
	}
	info, err := os.Stat(rawPath)
	if err != nil {
		return ToolResult{OK: false, Error: hint(fmt.Sprintf("path is not accessible: %v", err))}
	}
	if err := validateOpenAppPath(rawPath, info); err != nil {
		if info.IsDir() {
			return ToolResult{OK: false, Error: hint(err.Error())}
		}
		return ToolResult{OK: false, Error: err.Error()}
	}
	if !in.NewWindow && len(args) == 0 {
		if result, open := showOpenApp(ctx, openEnv, installedApp{Name: filepath.Base(rawPath), Path: rawPath}); open {
			return result
		}
	}
	description := fmt.Sprintf("Opened application %s.", filepath.Base(rawPath))
	report := ActionReport{Text: filepath.Base(rawPath)}
	return openAndShow(ctx, openEnv, installedApp{Name: filepath.Base(rawPath), Path: rawPath}, desktop.Action{
		Type: "open_app",
		Text: rawPath,
		Args: args,
	}, description, openActionSettle(env), &report)
}

// openAndShow starts an app, waits for its window and brings it to the front:
// Windows can leave the window of an app started by a background process behind
// the current one, which looks as if nothing had opened.
func openAndShow(ctx context.Context, env ToolEnv, app installedApp, action desktop.Action, description string, settle time.Duration, report *ActionReport) ToolResult {
	directory, ok := env.Desktop.(desktop.AppDirectory)
	if !ok {
		return executeAndObserveWithDelay(ctx, env, action, description, settle, report)
	}
	appWindows := func() []desktop.WindowInfo {
		lookup, cancel := context.WithTimeout(ctx, appDirectoryTimeout)
		defer cancel()
		windows, err := directory.AppWindows(lookup, desktop.InstalledApp{Name: app.Name, Launch: app.Path})
		if err != nil {
			return nil
		}
		return windows
	}
	existing := map[string]bool{}
	for _, window := range appWindows() {
		existing[window.ID] = true
	}
	var opened *desktop.WindowInfo
	env.afterExecute = func(ctx context.Context) {
		if settle <= 0 {
			return
		}
		opened = waitForAppWindow(ctx, appWindows, existing)
		if opened == nil {
			return
		}
		if active, err := env.Desktop.ActiveWindow(ctx); err != nil || active.ID != opened.ID {
			_ = env.Desktop.FocusWindow(ctx, opened.ID)
		}
	}
	result := executeAndObserveWithDelay(ctx, env, action, description, settle, report)
	if !result.OK || opened == nil || result.Window == nil {
		return result
	}
	if result.Window.ID != opened.ID && result.Window.ProcessID != opened.ProcessID {
		result.Text += fmt.Sprintf(" The app is open, but its window %q (%s) is behind the current one: call focus_window, do not open it again.", opened.Title, opened.ID)
	} else {
		result.Text += fmt.Sprintf(" Its window %q is in front.", result.Window.Title)
		result.Verdict = &verify.Verdict{
			Kind: verify.VerdictConfirmed, Source: "window",
			Reason: "the application's window is open and in front", Confidence: 0.95,
		}
	}
	return result
}

// waitForAppWindow returns the app's first window that was not there before. An
// app that was already open may reuse its window, so that one counts, too, if
// no other appears for a while. It returns nil if the app shows no window.
func waitForAppWindow(ctx context.Context, appWindows func() []desktop.WindowInfo, existing map[string]bool) *desktop.WindowInfo {
	wait := appWindowWait
	if len(existing) > 0 {
		wait = appWindowReuseWait
	}
	started := time.Now()
	for {
		windows := appWindows()
		for i := range windows {
			if !existing[windows[i].ID] {
				return &windows[i]
			}
		}
		if time.Since(started) >= wait {
			if len(windows) > 0 {
				return &windows[0]
			}
			return nil
		}
		if sleepContext(ctx, appWindowPoll) != nil {
			return nil
		}
	}
}

// showOpenApp brings an app that is already open to the front. It reports false
// when the app has no window or the platform cannot tell.
func showOpenApp(ctx context.Context, env ToolEnv, app installedApp) (ToolResult, bool) {
	directory, ok := env.Desktop.(desktop.AppDirectory)
	if !ok {
		return ToolResult{}, false
	}
	lookup, cancel := context.WithTimeout(ctx, appDirectoryTimeout)
	windows, err := directory.AppWindows(lookup, desktop.InstalledApp{Name: app.Name, Launch: app.Path})
	cancel()
	if err != nil || len(windows) == 0 {
		return ToolResult{}, false
	}
	// A minimized window takes a moment to restore.
	result := focusAndObserve(ctx, env, windows[0].ID, min(env.SettleDelay, 400*time.Millisecond))
	if !result.OK {
		// The window closed meanwhile.
		return ToolResult{}, false
	}
	if result.Window == nil || (result.Window.ID != windows[0].ID && result.Window.ProcessID != windows[0].ProcessID) {
		return ToolResult{
			OK: false, Status: StatusFailed, Windows: windows,
			Error: fmt.Sprintf("%s is already open in window %s (%q) but could not be brought to the front. Do not open it again: call focus_window, or ask the user to switch to it.", app.Name, windows[0].ID, windows[0].Title),
		}, true
	}
	text := fmt.Sprintf("%s was already open; nothing was started. Its window %q is now in front.", app.Name, windows[0].Title)
	if len(windows) > 1 {
		text += fmt.Sprintf(" It has %d windows; use focus_window for another one.", len(windows))
		result.Windows = windows
	}
	if result.Frame != nil {
		text += fmt.Sprintf(" Observed frame %s.", result.Frame.ID)
	}
	result.Text = text
	// An unchanged screen is fine here: the window may have been in front.
	result.Verdict = &verify.Verdict{
		Kind: verify.VerdictConfirmed, Source: "window",
		Reason: "the application was already open and its window is in front", Confidence: 0.95,
	}
	return result, true
}

// installedAppRootsFunc lists the shortcut folders; tests replace it.
var installedAppRootsFunc = installedAppRoots

// resolveInstalledApp looks name up among the Start menu and desktop
// shortcuts and the platform's list of apps. It returns the app to launch, or nil and the error for the
// model: the closest names when nothing matches, or "" when there are no
// shortcut folders on this platform.
func resolveInstalledApp(ctx context.Context, bridge desktop.Bridge, name string) (*installedApp, string) {
	roots := installedAppRootsFunc()
	if len(roots) == 0 {
		return nil, ""
	}
	match := matchInstalledApp(name, addListedApps(ctx, bridge, listInstalledApps(roots)))
	if match.Launch != nil {
		return match.Launch, ""
	}
	// A system program named by its file name ("notepad", "calc.exe")
	// found on PATH.
	if !strings.ContainsAny(name, ` /\`) {
		exe := name
		if !strings.EqualFold(filepath.Ext(exe), ".exe") {
			exe += ".exe"
		}
		if found, err := exec.LookPath(exe); err == nil {
			if abs, err := filepath.Abs(found); err == nil {
				return &installedApp{Name: strings.TrimSuffix(filepath.Base(abs), filepath.Ext(abs)), Path: abs}, ""
			}
		}
	}
	if len(match.Close) == 0 {
		return nil, fmt.Sprintf("no app named %q is in the Start menu or on the desktop. If it is a Windows program, try once more with its name in the other language (\"File Explorer\" for \"Esplora file\"); otherwise ask the user for the app's exact name or path. Do not search the web for it.", name)
	}
	names := make([]string, len(match.Close))
	for i, app := range match.Close {
		names[i] = fmt.Sprintf("%q", app.Name)
	}
	return nil, fmt.Sprintf("no app is named exactly %q. Closest installed apps: %s. If one of them is what the user asked for (speech recognition often mishears names), call open_app with that exact name; otherwise ask the user. Do not search the web for it.", name, strings.Join(names, ", "))
}

func validateOpenAppName(name string) error {
	if strings.TrimSpace(name) == "" {
		return errors.New("name is required")
	}
	if len([]rune(name)) > 80 {
		return errors.New("name must be at most 80 characters")
	}
	if strings.HasPrefix(name, "-") || strings.ContainsAny(name, "/\\\x00\r\n\t") {
		return errors.New("invalid application name")
	}
	return nil
}

func openObservationEnv(env ToolEnv) ToolEnv {
	if env.SettleDelay > 0 && env.SettleMax < 2500*time.Millisecond {
		env.SettleMax = 2500 * time.Millisecond
	}
	return env
}

func openActionSettle(env ToolEnv) time.Duration {
	if env.SettleDelay <= 0 {
		return 0
	}
	settle := 800 * time.Millisecond
	if env.SettleDelay > settle {
		settle = env.SettleDelay
	}
	return settle
}

func validateOpenAppPath(rawPath string, info os.FileInfo) error {
	switch runtime.GOOS {
	case "windows":
		if !strings.EqualFold(filepath.Ext(rawPath), ".exe") {
			return errors.New("only .exe files are allowed")
		}
		if info.IsDir() {
			return errors.New("path must be an executable file")
		}
		return nil
	case "darwin":
		if info.IsDir() {
			if strings.HasSuffix(strings.ToLower(filepath.Clean(rawPath)), ".app") {
				return nil
			}
			return errors.New("only .app bundles or executable files are allowed")
		}
	}
	if info.IsDir() || info.Mode()&0o111 == 0 {
		return errors.New("path must be an executable file")
	}
	return nil
}
