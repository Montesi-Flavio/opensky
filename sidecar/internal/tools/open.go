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
	return "Open an http or https URL in the default browser."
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
}

func (OpenAppTool) Name() string {
	return "open_app"
}

const openAppDescription = "Open an application. Prefer name: the app's name as it appears to the user (on Windows, as its shortcut is named in the Start menu or on the desktop, for example \"DGPresenze\" or \"Google Chrome\"; on macOS and Linux, its app name, for example Safari or Firefox). Use path only for the absolute path of an existing executable. On Windows a name that matches no shortcut exactly is not opened: the error lists the closest app names, so call open_app again with the exact one the user means, or ask the user. Never guess a path, and never press Enter in the Start menu search unless the app itself is the selected result: otherwise Windows searches the web."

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
		target, errText := resolveInstalledApp(rawPath)
		if target == nil {
			if errText == "" {
				return ToolResult{OK: false, Error: hint("path must be absolute or the name of an installed app")}
			}
			if env.DefinitionOptions.FileSearch {
				errText += " You can also look for its executable with find_files."
			}
			return ToolResult{OK: false, Error: errText}
		}
		description := fmt.Sprintf("Opened application %s.", target.Name)
		report := ActionReport{Text: target.Name}
		return executeAndObserveWithDelay(ctx, openEnv, desktop.Action{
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
	description := fmt.Sprintf("Opened application %s.", filepath.Base(rawPath))
	report := ActionReport{Text: filepath.Base(rawPath)}
	return executeAndObserveWithDelay(ctx, openEnv, desktop.Action{
		Type: "open_app",
		Text: rawPath,
		Args: args,
	}, description, openActionSettle(env), &report)
}

// installedAppRootsFunc lists the shortcut folders; tests replace it.
var installedAppRootsFunc = installedAppRoots

// resolveInstalledApp looks name up among the Start menu and desktop
// shortcuts. It returns the app to launch, or nil and the error for the
// model: the closest names when nothing matches, or "" when there are no
// shortcut folders on this platform.
func resolveInstalledApp(name string) (*installedApp, string) {
	roots := installedAppRootsFunc()
	if len(roots) == 0 {
		return nil, ""
	}
	match := matchInstalledApp(name, listInstalledApps(roots))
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
		return nil, fmt.Sprintf("no app named %q is in the Start menu or on the desktop. Ask the user for the app's exact name or path; do not search the web for it.", name)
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
