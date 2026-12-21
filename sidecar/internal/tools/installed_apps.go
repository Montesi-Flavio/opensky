package tools

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
)

const (
	installedAppsDepth      = 4
	installedAppsMaxEntries = 20000
	maxCloseApps            = 5
	// minAppSimilarity is the edit-distance similarity under which a
	// shortcut name is not even offered as a close match.
	minAppSimilarity = 0.6
)

// installedApp is a launchable shortcut of the Start menu or the desktop.
type installedApp struct {
	Name string // display name, as the user sees it
	Path string // the .lnk, .url or .appref-ms file
	norm string
}

var shortcutExtensions = map[string]bool{".lnk": true, ".url": true, ".appref-ms": true}

// shortcutSuffix is what Windows appends to a copied shortcut's name in
// common UI languages ("App - Shortcut", "App - Collegamento (2)").
var shortcutSuffix = regexp.MustCompile(`(?i)\s+-\s+(shortcut|collegamento|acceso directo|verknüpfung|raccourci|快捷方式)(\s*\(\d+\))?$`)

// installedAppRoots are the folders whose shortcuts the user can launch:
// their Start menu and desktop, then the ones shared by all users.
func installedAppRoots() []string {
	if runtime.GOOS != "windows" {
		return nil
	}
	var roots []string
	if dir := os.Getenv("APPDATA"); dir != "" {
		roots = append(roots, filepath.Join(dir, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, "Desktop"))
	}
	if dir := os.Getenv("ProgramData"); dir != "" {
		roots = append(roots, filepath.Join(dir, "Microsoft", "Windows", "Start Menu", "Programs"))
	}
	if dir := os.Getenv("PUBLIC"); dir != "" {
		roots = append(roots, filepath.Join(dir, "Desktop"))
	}
	return roots
}

// listInstalledApps reads the shortcuts under roots, one per name: the
// first root wins when the same app appears on the desktop and in Start.
func listInstalledApps(roots []string) []installedApp {
	seen := map[string]bool{}
	var apps []installedApp
	budget := installedAppsMaxEntries
	var walk func(dir string, depth int)
	walk = func(dir string, depth int) {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return
		}
		for _, entry := range entries {
			if budget--; budget <= 0 {
				return
			}
			name := entry.Name()
			full := filepath.Join(dir, name)
			if entry.IsDir() {
				if depth < installedAppsDepth && !strings.HasPrefix(name, ".") {
					walk(full, depth+1)
				}
				continue
			}
			ext := strings.ToLower(filepath.Ext(name))
			if !shortcutExtensions[ext] {
				continue
			}
			display := strings.TrimSpace(shortcutSuffix.ReplaceAllString(strings.TrimSuffix(name, filepath.Ext(name)), ""))
			norm := normalizeExecutableName(display)
			if norm == "" || seen[norm] || strings.HasPrefix(norm, "uninstall") || strings.HasPrefix(norm, "disinstalla") {
				continue
			}
			seen[norm] = true
			apps = append(apps, installedApp{Name: display, Path: full, norm: norm})
		}
	}
	for _, root := range roots {
		walk(root, 1)
	}
	return apps
}

// appMatch is the outcome of looking an app name up among the shortcuts.
type appMatch struct {
	// Launch is set when one shortcut matches the name: its exact name, or the
	// only name containing the requested one.
	Launch *installedApp
	// Close lists the nearest names when none matches: for a name misheard
	// by speech recognition ("DigiPresenza" for "DGPresenze").
	Close []installedApp
}

func matchInstalledApp(query string, apps []installedApp) appMatch {
	q := normalizeExecutableName(strings.TrimSuffix(strings.TrimSpace(query), filepath.Ext(query)))
	if len(q) < 2 {
		return appMatch{}
	}
	var containing []installedApp
	for i, app := range apps {
		if app.norm == q {
			return appMatch{Launch: &apps[i]}
		}
		if len(q) >= 3 && strings.Contains(app.norm, q) {
			containing = append(containing, app)
		}
	}
	if len(containing) == 1 {
		return appMatch{Launch: &containing[0]}
	}
	type scored struct {
		app   installedApp
		score float64
	}
	var near []scored
	for _, app := range apps {
		s := similarity(q, app.norm)
		if strings.Contains(app.norm, q) {
			s = max(s, 0.9)
		}
		if s >= minAppSimilarity {
			near = append(near, scored{app, s})
		}
	}
	sort.SliceStable(near, func(i, j int) bool { return near[i].score > near[j].score })
	var out appMatch
	for i := 0; i < len(near) && i < maxCloseApps; i++ {
		out.Close = append(out.Close, near[i].app)
	}
	return out
}

// similarity is 1 minus the edit distance over the longer length.
func similarity(a, b string) float64 {
	ra, rb := []rune(a), []rune(b)
	longest := max(len(ra), len(rb))
	if longest == 0 {
		return 1
	}
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if ra[i-1] == rb[j-1] {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return 1 - float64(prev[len(rb)])/float64(longest)
}
