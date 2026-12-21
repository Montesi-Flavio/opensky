package tools

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const (
	maxOpenAppSuggestions = 5
	openAppSearchDepth    = 3
	openAppSearchEntries  = 40000
	openAppSearchTimeout  = 2 * time.Second
)

// openAppSearchSkip lists directory names that never hold a program the user
// means and are expensive or inaccessible to walk.
var openAppSearchSkip = map[string]bool{
	"$recycle.bin":              true,
	"node_modules":              true,
	"windowsapps":               true,
	"system volume information": true,
}

// suggestExecutables looks for executables whose name matches the file name
// in want, so that a failed open_app can tell the model which real paths
// exist instead of leaving it to guess. It searches the nearest existing
// folder of want (itself or its parent, never a drive root)
// and the usual install, Desktop and Downloads folders. Only Windows .exe
// files are suggested; elsewhere it returns nil.
func suggestExecutables(ctx context.Context, want string) []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	roots := []string{}
	if dir := nearestSearchableDir(want); dir != "" {
		roots = append(roots, dir)
	}
	roots = append(roots, defaultExecutableRoots()...)
	ctx, cancel := context.WithTimeout(ctx, openAppSearchTimeout)
	defer cancel()
	return findExecutables(ctx, executableStem(want), roots, ".exe", maxOpenAppSuggestions)
}

func defaultExecutableRoots() []string {
	var roots []string
	for _, env := range []string{"ProgramFiles", "ProgramFiles(x86)", "ProgramW6432"} {
		if dir := os.Getenv(env); dir != "" {
			roots = append(roots, dir)
		}
	}
	if dir := os.Getenv("LOCALAPPDATA"); dir != "" {
		roots = append(roots, filepath.Join(dir, "Programs"))
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" {
		roots = append(roots, filepath.Join(home, "Desktop"), filepath.Join(home, "Downloads"))
	}
	return roots
}

// nearestSearchableDir returns want itself when it is a folder, otherwise its
// parent folder when that exists. It does not climb further, so a wrong guess
// never widens the search to a whole profile or drive, and drive roots are
// refused.
func nearestSearchableDir(want string) string {
	if !filepath.IsAbs(want) {
		return ""
	}
	dir := filepath.Clean(want)
	if info, err := os.Stat(dir); err != nil || !info.IsDir() {
		dir = filepath.Dir(dir)
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return ""
		}
	}
	if filepath.Dir(dir) == dir {
		return ""
	}
	return dir
}

// executableStem reduces a path or program name to the letters and digits of
// its file name without extension: `C:\x\Rust Desk.exe` becomes "rustdesk".
func executableStem(want string) string {
	base := filepath.Base(strings.TrimSpace(want))
	if ext := filepath.Ext(base); strings.EqualFold(ext, ".exe") {
		base = strings.TrimSuffix(base, ext)
	}
	return normalizeExecutableName(base)
}

func normalizeExecutableName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 {
			b.WriteRune(r)
		}
	}
	return b.String()
}

type executableMatch struct {
	path string
	rank int
}

// findExecutables walks roots up to openAppSearchDepth levels and returns at
// most limit files with extension ext whose normalized name contains stem:
// exact names first, then prefixes, then other matches, shorter paths first.
func findExecutables(ctx context.Context, stem string, roots []string, ext string, limit int) []string {
	if len(stem) < 2 || limit <= 0 {
		return nil
	}
	seen := map[string]bool{}
	visitedRoots := map[string]bool{}
	var matches []executableMatch
	budget := openAppSearchEntries
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		if budget <= 0 || ctx.Err() != nil {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			budget--
			if budget <= 0 || ctx.Err() != nil {
				return
			}
			name := entry.Name()
			full := filepath.Join(dir, name)
			if entry.IsDir() {
				if depth < openAppSearchDepth && !strings.HasPrefix(name, ".") && !openAppSearchSkip[strings.ToLower(name)] {
					walk(full, depth+1)
				}
				continue
			}
			if !strings.EqualFold(filepath.Ext(name), ext) {
				continue
			}
			fileStem := normalizeExecutableName(strings.TrimSuffix(name, filepath.Ext(name)))
			if strings.HasPrefix(fileStem, "unins") || !strings.Contains(fileStem, stem) {
				continue
			}
			key := strings.ToLower(full)
			if seen[key] {
				continue
			}
			seen[key] = true
			rank := 2
			switch {
			case fileStem == stem:
				rank = 0
			case strings.HasPrefix(fileStem, stem):
				rank = 1
			}
			matches = append(matches, executableMatch{path: full, rank: rank})
		}
	}
	for _, root := range roots {
		root = filepath.Clean(root)
		key := strings.ToLower(root)
		if root == "." || visitedRoots[key] {
			continue
		}
		visitedRoots[key] = true
		walk(root, 1)
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if matches[i].rank != matches[j].rank {
			return matches[i].rank < matches[j].rank
		}
		return len(matches[i].path) < len(matches[j].path)
	})
	if len(matches) > limit {
		matches = matches[:limit]
	}
	out := make([]string, len(matches))
	for i, m := range matches {
		out[i] = m.path
	}
	return out
}

// withExecutableSuggestions appends to a failed open_app error the matching
// executables found for want, or tells the model how to proceed without them.
func withExecutableSuggestions(ctx context.Context, message, want string) string {
	if runtime.GOOS != "windows" {
		return message
	}
	found := suggestExecutables(ctx, want)
	if len(found) == 0 {
		return message + `. No matching .exe was found in the given folder, Program Files, AppData\Local\Programs, Desktop or Downloads. Open it from the Start menu (press Win, type the program name, press Enter) or ask the user where it is.`
	}
	return message + ". Matching executables found: " + strings.Join(found, "; ") + ". Retry open_app with the absolute path of the one the user means."
}
