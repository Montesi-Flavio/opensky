package tools

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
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

func (OpenAppTool) Description() string {
	return "Open an application by name (for example Safari, Notepad, Firefox) or by absolute executable path. Prefer name for installed apps."
}

func (OpenAppTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"name": map[string]any{
				"type":        "string",
				"maxLength":   80,
				"description": "Installed application name (best effort; resolved by the platform).",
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
	if rawName != "" {
		if err := validateOpenAppName(rawName); err != nil {
			return ToolResult{OK: false, Error: err.Error()}
		}
		description := fmt.Sprintf("Opened application %s.", rawName)
		report := ActionReport{Text: rawName}
		return executeAndObserveWithDelay(ctx, openEnv, desktop.Action{
			Type:       "open_app",
			Text:       rawName,
			Args:       args,
			NameLookup: true,
		}, description, openActionSettle(env), &report)
	}
	if !filepath.IsAbs(rawPath) {
		return ToolResult{OK: false, Error: "path must be absolute"}
	}
	info, err := os.Stat(rawPath)
	if err != nil {
		return ToolResult{OK: false, Error: fmt.Sprintf("path is not accessible: %v", err)}
	}
	if err := validateOpenAppPath(rawPath, info); err != nil {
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
