package tools

import (
	"context"
	"encoding/json"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/icodehq/icode-dive/sidecar/internal/desktop"
	"github.com/icodehq/icode-dive/sidecar/internal/model"
	"github.com/icodehq/icode-dive/sidecar/internal/verify"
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
	app, msg := resolveInstalledApp(context.Background(), nil, "divetool")
	if app == nil || app.Path != exe {
		t.Fatalf("app=%+v msg=%q", app, msg)
	}
	if app, _ := resolveInstalledApp(context.Background(), nil, `sub\divetool`); app != nil {
		t.Fatal("a name with a path separator must not use PATH")
	}
}

// appBridge is a desktop that knows its apps and their windows.
type appBridge struct {
	*desktop.MockBridge
	apps    []desktop.InstalledApp
	windows map[string][]desktop.WindowInfo // by launch id
	focused []string
	// opens are the windows that starting an app shows; active is in front.
	opens  map[string]desktop.WindowInfo
	active string
	stuck  bool // no window can be brought to the front
}

func (b *appBridge) Execute(ctx context.Context, action desktop.Action) (desktop.ActionResult, error) {
	if window, ok := b.opens[action.Text]; ok && action.Type == "open_app" {
		b.windows[action.Text] = append(b.windows[action.Text], window)
	}
	return b.MockBridge.Execute(ctx, action)
}

func (b *appBridge) Capture(ctx context.Context, req desktop.CaptureRequest) (desktop.CaptureResult, error) {
	got, err := b.MockBridge.Capture(ctx, req)
	if b.active != "" {
		got.Window.ID, got.Window.ProcessID = b.active, 99
	}
	return got, err
}

func (b *appBridge) ActiveWindow(ctx context.Context) (desktop.WindowInfo, error) {
	window, err := b.MockBridge.ActiveWindow(ctx)
	if b.active != "" {
		window.ID, window.ProcessID = b.active, 99
	}
	return window, err
}

func (b *appBridge) ListApps(context.Context) ([]desktop.InstalledApp, error) { return b.apps, nil }

func (b *appBridge) AppWindows(_ context.Context, app desktop.InstalledApp) ([]desktop.WindowInfo, error) {
	return b.windows[app.Launch], nil
}

func (b *appBridge) FocusWindow(_ context.Context, id string) error {
	b.focused = append(b.focused, id)
	if _, launched := b.opens[notepadLaunch]; launched && !b.stuck {
		b.active = id
	}
	return nil
}

const notepadLaunch = `shell:AppsFolder\Microsoft.WindowsNotepad_8wekyb3d8bbwe!App`

func openAppEnv(t *testing.T) (ToolEnv, *appBridge) {
	t.Helper()
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "Notepad++.lnk"))
	old := installedAppRootsFunc
	installedAppRootsFunc = func() []string { return []string{root} }
	t.Cleanup(func() { installedAppRootsFunc = old })
	env, mock := observedEnv(t)
	bridge := &appBridge{MockBridge: mock, windows: map[string][]desktop.WindowInfo{}, apps: []desktop.InstalledApp{
		{Name: "Blocco note", Launch: notepadLaunch},
		{Name: "Notepad++", Launch: `shell:AppsFolder\{6D809377}\Notepad++\notepad++.exe`},
		{Name: "Uninstall Tool", Launch: `shell:AppsFolder\tool`},
	}}
	env.Desktop = bridge
	return env, bridge
}

func openApp(env ToolEnv, input string) ToolResult {
	return (OpenAppTool{}).Execute(context.Background(), model.ToolCall{Name: "open_app", Input: json.RawMessage(input)}, env)
}

func TestNotepadIsNotNotepadPlusPlus(t *testing.T) {
	env, bridge := openAppEnv(t)
	for query, want := range map[string]string{
		"Blocco note": "Blocco note", "blocco note": "Blocco note", "Notepad": "Blocco note", "notepad.exe": "Blocco note",
		"Notepad++": "Notepad++", "notepad plus plus": "Notepad++",
	} {
		app, msg := resolveInstalledApp(context.Background(), bridge, query)
		if app == nil || app.Name != want {
			t.Errorf("%q resolved to %+v %q, want %q", query, app, msg, want)
		}
	}
	if res := openApp(env, `{"name":"Blocco note"}`); !res.OK {
		t.Fatal(res.Error)
	}
	if actions := bridge.Actions(); len(actions) != 1 || actions[0].Text != notepadLaunch {
		t.Fatalf("launched %+v", actions)
	}
	// Without the Store app, the similar name is only suggested.
	m := matchInstalledApp("Notepad", listInstalledApps(installedAppRootsFunc()))
	if m.Launch != nil || len(m.Close) != 1 || m.Close[0].Name != "Notepad++" {
		t.Fatalf("Notepad alone matched %+v", m)
	}
}

// An app whose window opens behind the current one is brought to the front.
func TestOpenAppShowsTheNewWindow(t *testing.T) {
	env, bridge := openAppEnv(t)
	env.SettleDelay = time.Millisecond
	bridge.opens = map[string]desktop.WindowInfo{notepadLaunch: {ID: "new-win", Title: "Senza titolo - Blocco note", ProcessID: 99}}
	res := openApp(env, `{"name":"Notepad"}`)
	if !res.OK || res.Verdict == nil || res.Verdict.Kind != verify.VerdictConfirmed {
		t.Fatalf("ok=%v %q verdict %+v", res.OK, res.Error, res.Verdict)
	}
	if len(bridge.focused) != 1 || bridge.focused[0] != "new-win" {
		t.Fatalf("focused %v", bridge.focused)
	}
	// Left behind, it is reported with what to do, not as if nothing opened.
	env, bridge = openAppEnv(t)
	env.SettleDelay = time.Millisecond
	bridge.stuck = true
	bridge.opens = map[string]desktop.WindowInfo{notepadLaunch: {ID: "new-win", Title: "Senza titolo - Blocco note", ProcessID: 99}}
	res = openApp(env, `{"name":"Notepad"}`)
	if !res.OK || res.Verdict != nil || !strings.Contains(res.Text, "(new-win) is behind") {
		t.Fatalf("ok=%v %q verdict %+v", res.OK, res.Text, res.Verdict)
	}
}

func TestPackageAlias(t *testing.T) {
	for launch, want := range map[string]string{
		notepadLaunch: "notepad",
		`shell:AppsFolder\Microsoft.WindowsCalculator_8wekyb3d8bbwe!App`: "calculator",
		`shell:AppsFolder\Microsoft.Paint_8wekyb3d8bbwe!App`:             "paint",
		`shell:AppsFolder\{6D809377}\Notepad++\notepad++.exe`:            "",
		`shell:AppsFolder\Chrome`:                                        "",
	} {
		if got := packageAlias(launch); got != want {
			t.Errorf("packageAlias(%q) = %q, want %q", launch, got, want)
		}
	}
}

func TestOpenAppShowsTheOpenWindow(t *testing.T) {
	env, bridge := openAppEnv(t)
	bridge.windows[notepadLaunch] = []desktop.WindowInfo{
		{ID: "mock-win", Title: "Poesia - Blocco note", ProcessID: 4242},
		{ID: "other-win", Title: "Lista - Blocco note", ProcessID: 4242},
	}
	res := openApp(env, `{"name":"Blocco note"}`)
	if !res.OK || !strings.Contains(res.Text, "already open") || !strings.Contains(res.Text, "2 windows") || len(res.Windows) != 2 {
		t.Fatalf("result %+v", res)
	}
	if res.Verdict == nil || res.Verdict.Kind != verify.VerdictConfirmed || res.Frame == nil {
		t.Fatalf("verdict %+v frame %+v", res.Verdict, res.Frame)
	}
	if len(bridge.Actions()) != 0 || len(bridge.focused) != 1 || bridge.focused[0] != "mock-win" {
		t.Fatalf("launched %+v, focused %v", bridge.Actions(), bridge.focused)
	}
	// Another window, or arguments, start it.
	for i, input := range []string{`{"name":"Blocco note","new_window":true}`, `{"name":"Blocco note","args":["a.txt"]}`} {
		if res := openApp(env, input); !res.OK || len(bridge.Actions()) != i+1 {
			t.Fatalf("%s: ok=%v %q, launched %+v", input, res.OK, res.Error, bridge.Actions())
		}
	}
	// A window that stays behind is an error, not a second launch.
	bridge.windows[notepadLaunch] = []desktop.WindowInfo{{ID: "behind", Title: "x", ProcessID: 7}}
	if res := openApp(env, `{"name":"Blocco note"}`); res.OK || !strings.Contains(res.Error, "already open") || len(bridge.Actions()) != 2 {
		t.Fatalf("ok=%v %q, launched %+v", res.OK, res.Error, bridge.Actions())
	}
}

// Windows lists its programs in its own language, whatever the user speaks.
func TestSystemAppsInAnotherLanguage(t *testing.T) {
	apps := []installedApp{
		{Name: "Git CMD", norm: "gitcmd"},
		{Name: "File Explorer", norm: "fileexplorer"},
		{Name: "Settings", norm: "settings", alias: "immersivecontrolpanel"},
		{Name: "Command Prompt", norm: "commandprompt"},
	}
	for query, want := range map[string]string{
		"Esplora file": "File Explorer", "explorer.exe": "File Explorer", "Impostazioni": "Settings", "cmd": "Command Prompt",
	} {
		if m := matchInstalledApp(query, apps); m.Launch == nil || m.Launch.Name != want {
			t.Errorf("%q: %+v", query, m)
		}
	}
	if m := matchInstalledApp("Calcolatrice", apps); m.Launch != nil {
		t.Errorf("not installed: %+v", m)
	}
}
