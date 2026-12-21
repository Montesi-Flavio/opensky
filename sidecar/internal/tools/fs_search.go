package tools

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// fsSearchSkip lists folder names that never hold what the user means and are
// expensive, private to the system or inaccessible to walk.
var fsSearchSkip = map[string]bool{
	"$recycle.bin":              true,
	"$windows.~bt":              true,
	"$windows.~ws":              true,
	"system volume information": true,
	"windowsapps":               true,
	"node_modules":              true,
	"__pycache__":               true,
}

// fsSearchOptions describes a bounded search by file or folder name.
type fsSearchOptions struct {
	// Match reports whether a name matches and how well: 0 is best; ok false
	// rejects the entry.
	Match func(name string, isDir bool) (rank int, ok bool)
	// Roots are walked breadth-first in order; duplicates are skipped.
	Roots []string
	// MaxDepth is how many folder levels below a root are entered (1 = only
	// the root's own entries).
	MaxDepth int
	// SkipDir, when set, can veto entering a folder in addition to fsSearchSkip
	// and hidden (dot) folders.
	SkipDir    func(path, name string) bool
	Limit      int
	MaxEntries int
}

type fsMatch struct {
	Path    string
	IsDir   bool
	Size    int64
	ModTime time.Time
	rank    int
	depth   int
}

// fsSearchResult reports the matches and whether the search stopped early.
type fsSearchResult struct {
	Matches   []fsMatch
	Truncated bool
}

// searchFS walks the roots breadth-first, so shallow matches are found first
// and a deep tree cannot exhaust the budget before nearer folders are seen.
// It stops at ctx's deadline or after MaxEntries entries.
func searchFS(ctx context.Context, opts fsSearchOptions) fsSearchResult {
	var result fsSearchResult
	if opts.Match == nil || opts.Limit <= 0 {
		return result
	}
	type dirItem struct {
		path  string
		depth int
	}
	seen := map[string]bool{}    // folders already walked
	matched := map[string]bool{} // paths already reported
	budget := opts.MaxEntries
	if budget <= 0 {
		budget = 100000
	}
	for _, root := range opts.Roots {
		root = filepath.Clean(root)
		if root == "." || !filepath.IsAbs(root) || seen[strings.ToLower(root)] {
			continue
		}
		seen[strings.ToLower(root)] = true
		queue := []dirItem{{path: root, depth: 1}}
		for len(queue) > 0 {
			if ctx.Err() != nil || budget <= 0 {
				result.Truncated = true
				break
			}
			item := queue[0]
			queue = queue[1:]
			entries, err := os.ReadDir(item.path)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				budget--
				if budget <= 0 {
					result.Truncated = true
					break
				}
				name := entry.Name()
				full := filepath.Join(item.path, name)
				isDir := entry.IsDir()
				key := strings.ToLower(full)
				if rank, ok := opts.Match(name, isDir); ok && !matched[key] {
					matched[key] = true
					m := fsMatch{Path: full, IsDir: isDir, rank: rank, depth: item.depth}
					if info, err := entry.Info(); err == nil {
						if !isDir {
							m.Size = info.Size()
						}
						m.ModTime = info.ModTime()
					}
					result.Matches = append(result.Matches, m)
				}
				if isDir && !seen[key] && item.depth < opts.MaxDepth && enterableDir(full, name, opts.SkipDir) {
					seen[key] = true
					queue = append(queue, dirItem{path: full, depth: item.depth + 1})
				}
			}
		}
	}
	sort.SliceStable(result.Matches, func(i, j int) bool {
		a, b := result.Matches[i], result.Matches[j]
		if a.rank != b.rank {
			return a.rank < b.rank
		}
		if a.depth != b.depth {
			return a.depth < b.depth
		}
		return len(a.Path) < len(b.Path)
	})
	if len(result.Matches) > opts.Limit {
		result.Matches = result.Matches[:opts.Limit]
		result.Truncated = true
	}
	return result
}

func enterableDir(path, name string, skip func(path, name string) bool) bool {
	if strings.HasPrefix(name, ".") || fsSearchSkip[strings.ToLower(name)] {
		return false
	}
	// Junctions and symlinks (for example the legacy "My Documents" links in a
	// Windows profile) would revisit folders or loop.
	if info, err := os.Lstat(path); err != nil || info.Mode()&os.ModeSymlink != 0 || info.Mode()&os.ModeIrregular != 0 {
		return false
	}
	return skip == nil || !skip(path, name)
}

// nameMatcher builds a Match func from a user query. A query with * or ? is a
// case-insensitive glob on the whole name; otherwise the name, reduced to
// letters and digits, must contain the query reduced the same way, so
// "rust desk" matches "RustDesk-1.4.exe". Ranks: 0 exact, 1 prefix, 2 contains.
func nameMatcher(query string) func(name string, isDir bool) (int, bool) {
	query = strings.TrimSpace(query)
	if strings.ContainsAny(query, "*?") {
		pattern := strings.ToLower(query)
		return func(name string, _ bool) (int, bool) {
			ok, err := filepath.Match(pattern, strings.ToLower(name))
			return 0, err == nil && ok
		}
	}
	want := normalizeExecutableName(query)
	wantStem := normalizeExecutableName(strings.TrimSuffix(query, filepath.Ext(query)))
	if len(want) < 2 {
		return nil
	}
	return func(name string, isDir bool) (int, bool) {
		full := normalizeExecutableName(name)
		stem := full
		if !isDir {
			stem = normalizeExecutableName(strings.TrimSuffix(name, filepath.Ext(name)))
		}
		// The query's extension-less stem only stands for files: a folder
		// "Tool" is not what "tool.exe" asks for.
		fileStem := ""
		if !isDir {
			fileStem = wantStem
		}
		switch {
		case full == want || stem == want || (fileStem != "" && stem == fileStem):
			return 0, true
		case strings.HasPrefix(full, want) || (fileStem != "" && strings.HasPrefix(stem, fileStem)):
			return 1, true
		case strings.Contains(full, want):
			return 2, true
		}
		return 0, false
	}
}
