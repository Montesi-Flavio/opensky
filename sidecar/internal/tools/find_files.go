package tools

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

const (
	findFilesDefaultResults = 20
	findFilesMaxResults     = 50
	findFilesMaxEntries     = 300000
	findFilesTimeout        = 6 * time.Second
	findFilesHomeDepth      = 6
	findFilesAppsDepth      = 3
	findFilesFolderDepth    = 6
	findFilesMaxQueryLen    = 200
)

// FindFilesTool searches file and folder names on the local disks. It never
// reads file contents: it returns only matching paths with size and date.
type FindFilesTool struct{}

type findFilesInput struct {
	Query      string `json:"query"`
	Folder     string `json:"folder"`
	Type       string `json:"type"`
	MaxResults int    `json:"max_results"`
}

// FindFilesToolName is the tool's name; sessions drop it unless the user
// enabled file search.
const FindFilesToolName = "find_files"

func (FindFilesTool) Name() string {
	return FindFilesToolName
}

func (FindFilesTool) Description() string {
	return "Search the local disks for files or folders by name (never by content) and return their absolute paths, sizes and dates. " +
		"Use it to find a program before open_app, or a document or folder the user mentions, instead of guessing a path. " +
		"query is part of the name (\"rustdesk\", \"fattura marzo\") or a glob such as \"*.pdf\". " +
		"Without folder it searches the user's profile (Desktop, Documents, Downloads, ...) and the program install folders; " +
		"with folder (an absolute path such as \"D:\\\\\" or a folder the user named) it searches only there. " +
		"Hidden folders and AppData are skipped unless folder points inside them."
}

func (FindFilesTool) InputSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"query": map[string]any{
				"type":      "string",
				"minLength": 2,
				"maxLength": findFilesMaxQueryLen,
			},
			"folder": map[string]any{"type": "string"},
			"type": map[string]any{
				"type": "string",
				"enum": []string{"any", "file", "folder"},
			},
			"max_results": map[string]any{
				"type":    "integer",
				"minimum": 1,
				"maximum": findFilesMaxResults,
			},
		},
		"required":             []string{"query"},
		"additionalProperties": false,
	}
}

func (FindFilesTool) Idempotent() bool {
	return true
}

func (FindFilesTool) Execute(ctx context.Context, call model.ToolCall, env ToolEnv) ToolResult {
	var in findFilesInput
	if err := decodeInput(call, &in); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	query := strings.TrimSpace(in.Query)
	if len(query) > findFilesMaxQueryLen {
		return ToolResult{OK: false, Error: fmt.Sprintf("query must be at most %d characters", findFilesMaxQueryLen)}
	}
	if strings.ContainsAny(query, `/\`) {
		return ToolResult{OK: false, Error: "query is a name, not a path: put the folder in folder"}
	}
	match := nameMatcher(query)
	if match == nil {
		return ToolResult{OK: false, Error: "query must contain at least 2 letters or digits"}
	}
	kind := strings.ToLower(strings.TrimSpace(in.Type))
	switch kind {
	case "", "any":
	case "file", "folder":
		inner := match
		wantDir := kind == "folder"
		match = func(name string, isDir bool) (int, bool) {
			if isDir != wantDir {
				return 0, false
			}
			return inner(name, isDir)
		}
	default:
		return ToolResult{OK: false, Error: "type must be any, file or folder"}
	}
	limit := in.MaxResults
	if limit <= 0 {
		limit = findFilesDefaultResults
	}
	if limit > findFilesMaxResults {
		limit = findFilesMaxResults
	}

	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, findFilesTimeout)
	defer cancel()
	var result fsSearchResult
	var searched []string
	folder := strings.TrimSpace(in.Folder)
	if folder != "" {
		folder = expandFolder(folder)
		if !filepath.IsAbs(folder) {
			return ToolResult{OK: false, Error: "folder must be an absolute path"}
		}
		info, err := os.Stat(folder)
		if err != nil {
			return ToolResult{OK: false, Error: fmt.Sprintf("folder is not accessible: %v", err)}
		}
		if !info.IsDir() {
			return ToolResult{OK: false, Error: "folder is a file, not a folder"}
		}
		searched = []string{folder}
		result = searchFS(ctx, fsSearchOptions{
			Match: match, Roots: searched, MaxDepth: findFilesFolderDepth,
			Limit: limit, MaxEntries: findFilesMaxEntries,
		})
	} else {
		home, apps := defaultSearchRoots()
		searched = append(append([]string{}, home...), apps...)
		result = searchFS(ctx, fsSearchOptions{
			Match: match, Roots: home, MaxDepth: findFilesHomeDepth, SkipDir: skipProfileDir,
			Limit: limit, MaxEntries: findFilesMaxEntries,
		})
		if ctx.Err() == nil {
			more := searchFS(ctx, fsSearchOptions{
				Match: match, Roots: apps, MaxDepth: findFilesAppsDepth,
				Limit: limit, MaxEntries: findFilesMaxEntries,
			})
			result = mergeSearchResults(result, more, limit)
		}
	}
	if err := parent.Err(); err != nil {
		return ToolResult{OK: false, Error: err.Error()}
	}
	// The search's own timeout is not an error: report what was found so far.
	return ToolResult{OK: true, Text: formatFindFiles(query, searched, result, ctx.Err() != nil)}
}

func mergeSearchResults(a, b fsSearchResult, limit int) fsSearchResult {
	out := fsSearchResult{Truncated: a.Truncated || b.Truncated}
	seen := map[string]bool{}
	// Keep each list's own ordering but let better-ranked matches of b go first.
	for rank := 0; rank <= 2; rank++ {
		for _, list := range [][]fsMatch{a.Matches, b.Matches} {
			for _, m := range list {
				key := strings.ToLower(m.Path)
				if m.rank != rank || seen[key] {
					continue
				}
				seen[key] = true
				out.Matches = append(out.Matches, m)
			}
		}
	}
	if len(out.Matches) > limit {
		out.Matches = out.Matches[:limit]
		out.Truncated = true
	}
	return out
}

// expandFolder accepts "D:" for a drive and "~" for the home folder.
func expandFolder(folder string) string {
	if runtime.GOOS == "windows" && len(folder) == 2 && folder[1] == ':' {
		return folder + `\`
	}
	if folder == "~" || strings.HasPrefix(folder, "~/") || strings.HasPrefix(folder, `~\`) {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, folder[1:])
		}
	}
	return filepath.Clean(folder)
}

// defaultSearchRoots returns the user's profile and the program install
// folders of this platform.
func defaultSearchRoots() (home, apps []string) {
	if dir, err := os.UserHomeDir(); err == nil && dir != "" {
		home = append(home, dir)
	}
	switch runtime.GOOS {
	case "windows":
		for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
			if dir := os.Getenv(env); dir != "" {
				apps = append(apps, dir)
			}
		}
		if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
			apps = append(apps, filepath.Join(dir, "Programs"))
		}
	case "darwin":
		apps = append(apps, "/Applications")
	default:
		apps = append(apps, "/opt", "/usr/share/applications")
	}
	return home, apps
}

// skipProfileDir keeps a default search out of application data in the
// user's profile: it is large and holds app state, not the user's files.
func skipProfileDir(path, name string) bool {
	lower := strings.ToLower(name)
	switch runtime.GOOS {
	case "windows":
		return lower == "appdata"
	case "darwin":
		home, _ := os.UserHomeDir()
		return lower == "library" && filepath.Dir(path) == home
	}
	return false
}

func formatFindFiles(query string, searched []string, result fsSearchResult, timedOut bool) string {
	var b strings.Builder
	if len(result.Matches) == 0 {
		fmt.Fprintf(&b, "No file or folder matching %q was found in: %s.", query, strings.Join(searched, "; "))
		if timedOut {
			b.WriteString(" The search stopped at its time limit; try a more specific folder.")
		} else {
			b.WriteString(" Try another spelling, a shorter part of the name, or ask the user which folder or drive it is in.")
		}
		return b.String()
	}
	fmt.Fprintf(&b, "%d match(es) for %q:\n", len(result.Matches), query)
	for _, m := range result.Matches {
		kind := "file"
		size := ""
		if m.IsDir {
			kind = "folder"
		} else {
			size = " " + humanSize(m.Size)
		}
		date := ""
		if !m.ModTime.IsZero() {
			date = " " + m.ModTime.Format("2006-01-02")
		}
		fmt.Fprintf(&b, "- %s %s%s%s\n", kind, m.Path, size, date)
	}
	if result.Truncated {
		b.WriteString("More may exist: narrow the query or pass folder.\n")
	}
	b.WriteString("Use the exact path from this list; to start a program pass its .exe path to open_app.")
	return b.String()
}

func humanSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for v := n / unit; v >= unit; v /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %cB", float64(n)/float64(div), "KMGTPE"[exp])
}
