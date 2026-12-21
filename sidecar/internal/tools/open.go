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
	return executeAndObserveWithDelay(ctx, env, desktop.Action{
		Type: "open_url",
		Text: rawURL,
	}, description, openActionSettle(env), &report)
}

type OpenAppTool struct{}

type openAppInput struct {
	Path string   `json:"path"`
	Args []string `json:"args"`
}

func (OpenAppTool) Name() string {
	return "open_app"
}

func (OpenAppTool) Description() string {
	return "Open an existing executable by absolute path. If the exact path is unknown, open the program from the Start menu or ask the user for it; never guess a path."
}

func (t OpenAppTool) DescriptionWithOptions(opts DefinitionOptions) string {
	if !opts.FileSearch {
		return t.Description()
	}
	return "Open an existing executable by absolute path. If the exact path is unknown, use find_files first; a failed call also lists matching executables found in the named folder and in the usual install, Desktop and Downloads folders. Never guess a path."
}

func (t OpenAppTool) InputSchemaWithOptions(DefinitionOptions) map[string]any {
	return t.InputSchema()
}

func (OpenAppTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"path": map[string]any{"type": "string"},
			"args": map[string]any{
				"type":     "array",
				"maxItems": maxOpenAppArgs,
				"items":    map[string]any{"type": "string"},
			},
		},
		"required":             []string{"path"},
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
	if rawPath == "" {
		return ToolResult{OK: false, Error: "path is required"}
	}
	hint := func(message string) string {
		if !env.DefinitionOptions.FileSearch {
			return message + ". Do not guess another path: open the program from the Start menu (press Win, type its name, press Enter) or ask the user for the exact path."
		}
		return withExecutableSuggestions(ctx, message, rawPath)
	}
	if !filepath.IsAbs(rawPath) {
		return ToolResult{OK: false, Error: hint("path must be absolute")}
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
	if len(in.Args) > maxOpenAppArgs {
		return ToolResult{OK: false, Error: fmt.Sprintf("at most %d args are allowed", maxOpenAppArgs)}
	}
	args := append([]string(nil), in.Args...)
	description := fmt.Sprintf("Opened application %s.", filepath.Base(rawPath))
	report := ActionReport{Text: filepath.Base(rawPath)}
	return executeAndObserveWithDelay(ctx, env, desktop.Action{
		Type: "open_app",
		Text: rawPath,
		Args: args,
	}, description, openActionSettle(env), &report)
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
