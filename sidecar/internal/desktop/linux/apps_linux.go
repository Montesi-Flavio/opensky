//go:build linux

package linux

import (
	"bufio"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// launchAppName resolves a display name against installed XDG desktop entries
// (and then PATH) and starts it without a shell.
func launchAppName(name string, args []string) error {
	if exe, argv, ok := findDesktopApp(name); ok {
		argv = append(argv, args...)
		return launchDetached(exe, argv...)
	}
	if path, err := exec.LookPath(name); err == nil {
		return launchDetached(path, args...)
	}
	return fmt.Errorf("desktop: application %q not found in desktop entries or PATH", name)
}

func findDesktopApp(name string) (string, []string, bool) {
	want := strings.ToLower(strings.TrimSpace(name))
	if want == "" {
		return "", nil, false
	}
	var partial [][]string
	for _, dir := range applicationDirs() {
		entries, err := os.ReadDir(dir)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() || !strings.HasSuffix(strings.ToLower(entry.Name()), ".desktop") {
				continue
			}
			path := filepath.Join(dir, entry.Name())
			nameValue, execValue, ok := readDesktopEntry(path)
			if !ok {
				continue
			}
			argv, ok := splitDesktopExec(execValue)
			if !ok || len(argv) == 0 {
				continue
			}
			exe, rest := normalizeExecArgv(argv)
			if exe == "" {
				continue
			}
			base := strings.TrimSuffix(entry.Name(), ".desktop")
			lowerName := strings.ToLower(nameValue)
			switch {
			case lowerName == want || strings.EqualFold(base, want):
				return exe, rest, true
			case strings.Contains(lowerName, want) || strings.Contains(strings.ToLower(base), want):
				partial = append(partial, append([]string{exe}, rest...))
			}
		}
	}
	if len(partial) == 1 && len(partial[0]) > 0 {
		return partial[0][0], partial[0][1:], true
	}
	return "", nil, false
}
func applicationDirs() []string {
	var dirs []string
	home, _ := os.UserHomeDir()
	dataHome := strings.TrimSpace(os.Getenv("XDG_DATA_HOME"))
	if dataHome == "" && home != "" {
		dataHome = filepath.Join(home, ".local", "share")
	}
	if dataHome != "" {
		dirs = append(dirs, filepath.Join(dataHome, "applications"))
	}
	dataDirs := strings.TrimSpace(os.Getenv("XDG_DATA_DIRS"))
	if dataDirs == "" {
		dataDirs = "/usr/local/share:/usr/share"
	}
	for _, d := range filepath.SplitList(dataDirs) {
		if strings.TrimSpace(d) != "" {
			dirs = append(dirs, filepath.Join(d, "applications"))
		}
	}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "share", "flatpak", "exports", "share", "applications"))
	}
	dirs = append(dirs, "/var/lib/flatpak/exports/share/applications")
	return dirs
}

func readDesktopEntry(path string) (name, execValue string, ok bool) {
	f, err := os.Open(path)
	if err != nil {
		return "", "", false
	}
	defer f.Close()
	inDesktop := false
	var names []string
	var noDisplay, hidden bool
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if strings.HasPrefix(line, "[") {
			inDesktop = line == "[Desktop Entry]"
			continue
		}
		if !inDesktop || line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, found := strings.Cut(line, "=")
		if !found {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch {
		case key == "Name":
			names = append([]string{value}, names...)
		case strings.HasPrefix(key, "Name["):
			names = append(names, value)
		case key == "Exec":
			execValue = value
		case key == "NoDisplay":
			noDisplay = strings.EqualFold(value, "true")
		case key == "Hidden":
			hidden = strings.EqualFold(value, "true")
		}
	}
	if noDisplay || hidden || execValue == "" || len(names) == 0 {
		return "", "", false
	}
	return names[0], execValue, true
}

func splitDesktopExec(value string) ([]string, bool) {
	var args []string
	var cur strings.Builder
	var quote rune
	started := false
	escaped := false
	for _, r := range value {
		if escaped {
			cur.WriteRune(r)
			started = true
			escaped = false
			continue
		}
		if r == '\\' {
			escaped = true
			continue
		}
		if quote != 0 {
			if r == quote {
				quote = 0
			} else {
				cur.WriteRune(r)
			}
			started = true
			continue
		}
		if r == '"' || r == '\'' {
			quote = r
			started = true
			continue
		}
		if r == ' ' || r == '\t' || r == '\n' {
			if started {
				args = append(args, cur.String())
				cur.Reset()
				started = false
			}
			continue
		}
		cur.WriteRune(r)
		started = true
	}
	if quote != 0 {
		return nil, false
	}
	if started {
		args = append(args, cur.String())
	}
	var out []string
	for _, arg := range args {
		switch arg {
		case "%f", "%F", "%u", "%U", "%d", "%D", "%n", "%N", "%i", "%c", "%k", "%v", "%m":
			continue
		}
		arg = strings.ReplaceAll(arg, "%%", "%")
		out = append(out, arg)
	}
	return out, len(out) > 0
}

func normalizeExecArgv(argv []string) (string, []string) {
	if len(argv) == 0 {
		return "", nil
	}
	if filepath.Base(argv[0]) == "env" {
		i := 1
		for i < len(argv) && strings.Contains(argv[i], "=") && !strings.HasPrefix(argv[i], "-") {
			i++
		}
		if i < len(argv) {
			argv = argv[i:]
		}
	}
	exe := argv[0]
	if !filepath.IsAbs(exe) && !strings.ContainsRune(exe, os.PathSeparator) {
		if resolved, err := exec.LookPath(exe); err == nil {
			exe = resolved
		}
	}
	return exe, argv[1:]
}
