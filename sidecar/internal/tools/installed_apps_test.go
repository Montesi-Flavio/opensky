package tools

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func shortcutRoots(t *testing.T) []string {
	t.Helper()
	start, desk := t.TempDir(), t.TempDir()
	writeTestFile(t, filepath.Join(start, "DGPresenze.lnk"))
	writeTestFile(t, filepath.Join(start, "Google Chrome.lnk"))
	writeTestFile(t, filepath.Join(start, "Accessories", "Paint.lnk"))
	writeTestFile(t, filepath.Join(start, "Tool", "Uninstall Tool.lnk"))
	writeTestFile(t, filepath.Join(start, "readme.txt"))
	writeTestFile(t, filepath.Join(desk, "DGPresenze.lnk"))
	writeTestFile(t, filepath.Join(desk, "DGCPresenze - Shortcut.lnk"))
	writeTestFile(t, filepath.Join(desk, "Portale - Collegamento (2).url"))
	return []string{start, desk}
}

func TestListInstalledApps(t *testing.T) {
	roots := shortcutRoots(t)
	apps := listInstalledApps(roots)
	var names []string
	for _, app := range apps {
		names = append(names, app.Name)
	}
	got := strings.Join(names, "|")
	for _, want := range []string{"DGPresenze", "Google Chrome", "Paint", "DGCPresenze", "Portale"} {
		if !strings.Contains("|"+got+"|", "|"+want+"|") {
			t.Errorf("missing %q in %q", want, got)
		}
	}
	if strings.Contains(got, "Uninstall") || strings.Contains(got, "readme") || strings.Count(got, "DGPresenze") != 1 {
		t.Fatalf("unexpected apps %q", got)
	}
	for _, app := range apps {
		if app.Name == "DGPresenze" && filepath.Dir(app.Path) != roots[0] {
			t.Fatalf("the Start menu shortcut must win: %s", app.Path)
		}
	}
}

func TestMatchInstalledApp(t *testing.T) {
	apps := listInstalledApps(shortcutRoots(t))
	if m := matchInstalledApp("dg presenze", apps); m.Launch == nil || m.Launch.Name != "DGPresenze" {
		t.Fatalf("exact: %+v", m)
	}
	if m := matchInstalledApp("Chrome", apps); m.Launch == nil || m.Launch.Name != "Google Chrome" {
		t.Fatalf("single containing name: %+v", m)
	}
	m := matchInstalledApp("DigiPresenza", apps)
	if m.Launch != nil || len(m.Close) == 0 || m.Close[0].Name != "DGPresenze" {
		t.Fatalf("misheard name must not launch but suggest DGPresenze first: %+v", m)
	}
	if m := matchInstalledApp("Presenze", apps); m.Launch != nil || len(m.Close) < 2 {
		t.Fatalf("a part of two names is ambiguous: %+v", m)
	}
	if m := matchInstalledApp("Photoshop", apps); m.Launch != nil || len(m.Close) != 0 {
		t.Fatalf("unrelated: %+v", m)
	}
}

func TestSimilarity(t *testing.T) {
	if s := similarity("digipresenza", "dgpresenze"); s < 0.7 || s > 0.8 {
		t.Fatalf("similarity = %v", s)
	}
	if similarity("abc", "abc") != 1 || similarity("", "") != 1 || similarity("abc", "xyz") != 0 {
		t.Fatal("similarity bounds")
	}
}

func TestOpenAppByName(t *testing.T) {
	roots := shortcutRoots(t)
	old := installedAppRootsFunc
	installedAppRootsFunc = func() []string { return roots }
	defer func() { installedAppRootsFunc = old }()

	env, bridge := observedEnv(t)
	call := func(path string) ToolResult {
		raw, _ := json.Marshal(map[string]string{"path": path})
		return (OpenAppTool{}).Execute(context.Background(), model.ToolCall{Name: "open_app", Input: raw}, env)
	}
	res := call("DigiPresenza")
	if res.OK || !strings.Contains(res.Error, `"DGPresenze"`) || !strings.Contains(res.Error, "Do not search the web") {
		t.Fatalf("misheard name: ok=%v err=%q", res.OK, res.Error)
	}
	if len(bridge.Actions()) != 0 {
		t.Fatalf("a misheard name launched something: %+v", bridge.Actions())
	}
	if res = call("DGPresenze"); !res.OK {
		t.Fatalf("exact name: %q", res.Error)
	}
	actions := bridge.Actions()
	if len(actions) == 0 || actions[len(actions)-1].Type != "open_app" || actions[len(actions)-1].Text != filepath.Join(roots[0], "DGPresenze.lnk") {
		t.Fatalf("launched %+v", actions)
	}
	// The name field takes the same shortcut lookup as a bare path.
	named := (OpenAppTool{}).Execute(context.Background(), model.ToolCall{Name: "open_app", Input: json.RawMessage(`{"name":"DigiPresenza"}`)}, env)
	if named.OK || !strings.Contains(named.Error, `"DGPresenze"`) {
		t.Fatalf("misheard name field: ok=%v err=%q", named.OK, named.Error)
	}
	if named = (OpenAppTool{}).Execute(context.Background(), model.ToolCall{Name: "open_app", Input: json.RawMessage(`{"name":"DGPresenze"}`)}, env); !named.OK {
		t.Fatalf("exact name field: %q", named.Error)
	}
	actions = bridge.Actions()
	if last := actions[len(actions)-1]; last.NameLookup || last.Text != filepath.Join(roots[0], "DGPresenze.lnk") {
		t.Fatalf("name field launched %+v", last)
	}
}

func TestResolveInstalledAppFallsBackToPath(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "divetool.exe")
	writeTestFile(t, exe)
	t.Setenv("PATH", dir)
	t.Setenv("PATHEXT", ".EXE")
	old := installedAppRootsFunc
	installedAppRootsFunc = func() []string { return []string{t.TempDir()} }
	defer func() { installedAppRootsFunc = old }()
	if runtime.GOOS != "windows" {
		t.Skip("PATH executables need the .exe extension only on Windows")
	}
	app, msg := resolveInstalledApp("divetool")
	if app == nil || app.Path != exe {
		t.Fatalf("app=%+v msg=%q", app, msg)
	}
	if app, _ := resolveInstalledApp(`sub\divetool`); app != nil {
		t.Fatal("a name with a path separator must not use PATH")
	}
}
