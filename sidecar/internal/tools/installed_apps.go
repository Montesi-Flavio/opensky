package tools

import (
	"context"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
)

const (
	installedAppsDepth      = 4
	installedAppsMaxEntries = 20000
	appDirectoryTimeout     = 3 * time.Second
	appWindowWait           = 4 * time.Second
	appWindowReuseWait      = 1500 * time.Millisecond
	appWindowPoll           = 100 * time.Millisecond
	maxCloseApps            = 5
	// minAppSimilarity is the edit-distance similarity under which a
	// shortcut name is not even offered as a close match.
	minAppSimilarity = 0.6
)

// installedApp is a launchable app of the Start menu or the desktop.
type installedApp struct {
	Name string // display name, as the user sees it
	Path string // the .lnk, .url or .appref-ms file, or the bridge's launch id
	norm string
	// alias is another name the app answers to, if any.
	alias string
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
			norm := normalizeAppName(display)
			if seen[norm] || !isAppName(norm) {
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

func isAppName(norm string) bool {
	return norm != "" && !strings.HasPrefix(norm, "uninstall") && !strings.HasPrefix(norm, "disinstalla")
}

// normalizeAppName ignores case, spaces and punctuation, except the signs that
// tell apps apart: Notepad++ is not Notepad.
func normalizeAppName(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r > 127 || r == '+' || r == '#' {
			b.WriteRune(r)
		}
	}
	return strings.ReplaceAll(b.String(), "plusplus", "++")
}

// addListedApps adds the platform's own list of apps, which also has those
// without a shortcut, such as Store apps ("Blocco note").
func addListedApps(ctx context.Context, bridge desktop.Bridge, apps []installedApp) []installedApp {
	directory, ok := bridge.(desktop.AppDirectory)
	if !ok {
		return apps
	}
	ctx, cancel := context.WithTimeout(ctx, appDirectoryTimeout)
	defer cancel()
	listed, err := directory.ListApps(ctx)
	if err != nil {
		return apps
	}
	seen := map[string]bool{}
	for _, app := range apps {
		seen[app.norm] = true
	}
	for _, app := range listed {
		norm := normalizeAppName(app.Name)
		if seen[norm] || !isAppName(norm) {
			continue
		}
		seen[norm] = true
		apps = append(apps, installedApp{Name: app.Name, Path: app.Launch, norm: norm, alias: packageAlias(app.Launch)})
	}
	return apps
}

// packageAlias is the English name inside a Store app's id, whatever language
// Windows shows its name in: "notepad" for Microsoft.WindowsNotepad_8wek…!App.
func packageAlias(launch string) string {
	id := launch[strings.LastIndexByte(launch, '\\')+1:]
	family, _, ok := strings.Cut(id, "!")
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(family, "_")
	alias := normalizeAppName(name[strings.LastIndexByte(name, '.')+1:])
	for _, prefix := range []string{"microsoft", "windows"} {
		if rest := strings.TrimPrefix(alias, prefix); rest != "" {
			alias = rest
		}
	}
	return alias
}

// systemApps are the names of Windows programs in the languages people mix: an
// English Windows lists "File Explorer", its user says "Esplora file".
var systemApps = [][]string{
	{"fileexplorer", "windowsexplorer", "explorer", "esplorafile", "esplorarisorse"},
	{"settings", "windowssettings", "impostazioni", "impostazionidiwindows", "immersivecontrolpanel"},
	{"controlpanel", "pannellodicontrollo"},
	{"taskmanager", "gestioneattività"},
	{"calculator", "calcolatrice"},
	{"notepad", "blocconote"},
	{"snippingtool", "strumentodicattura"},
	{"commandprompt", "promptdeicomandi", "cmd"},
}

// systemAppNames returns every name of the Windows program that norm names.
func systemAppNames(norm string) []string {
	for _, names := range systemApps {
		if slices.Contains(names, norm) {
			return names
		}
	}
	return nil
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
	q := strings.TrimSpace(query)
	if strings.EqualFold(filepath.Ext(q), ".exe") {
		q = q[:len(q)-len(".exe")]
	}
	q = normalizeAppName(q)
	if len(q) < 2 {
		return appMatch{}
	}
	var containing []installedApp
	for i, app := range apps {
		if app.norm == q {
			return appMatch{Launch: &apps[i]}
		}
		// Notepad++ is close to "Notepad", not a longer name for it.
		if len(q) >= 3 && strings.Contains(app.norm, q) && strings.TrimRight(app.norm, "+#") != q {
			containing = append(containing, app)
		}
	}
	for i, app := range apps {
		if app.alias == q {
			return appMatch{Launch: &apps[i]}
		}
	}
	if names := systemAppNames(q); names != nil {
		for i, app := range apps {
			if slices.Contains(names, app.norm) || slices.Contains(names, app.alias) {
				return appMatch{Launch: &apps[i]}
			}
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
