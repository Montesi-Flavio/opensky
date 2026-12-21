package tools

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/icodehq/icode-dive/sidecar/internal/model"
)

func findFilesCall(t *testing.T, input map[string]any) model.ToolCall {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	return model.ToolCall{ID: "call_1", Name: FindFilesToolName, Input: raw}
}

func TestFindFilesInFolder(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "Lavoro", "Fattura Marzo 2026.pdf"))
	writeTestFile(t, filepath.Join(root, "Lavoro", "fatture", "note.txt"))
	writeTestFile(t, filepath.Join(root, "Altro", "marzo.txt"))
	writeTestFile(t, filepath.Join(root, ".nascosta", "fattura-segreta.pdf"))

	result := (FindFilesTool{}).Execute(context.Background(), findFilesCall(t, map[string]any{
		"query": "fattura marzo", "folder": root,
	}), ToolEnv{})
	if !result.OK {
		t.Fatalf("find_files failed: %s", result.Error)
	}
	if !strings.Contains(result.Text, filepath.Join(root, "Lavoro", "Fattura Marzo 2026.pdf")) {
		t.Fatalf("missing match in %q", result.Text)
	}
	if strings.Contains(result.Text, "segreta") {
		t.Fatalf("hidden folder was searched: %q", result.Text)
	}

	result = (FindFilesTool{}).Execute(context.Background(), findFilesCall(t, map[string]any{
		"query": "fattur*", "folder": root, "type": "folder",
	}), ToolEnv{})
	if !result.OK || !strings.Contains(result.Text, "folder "+filepath.Join(root, "Lavoro", "fatture")) || strings.Contains(result.Text, ".pdf") {
		t.Fatalf("folder glob: ok=%v text=%q err=%q", result.OK, result.Text, result.Error)
	}

	result = (FindFilesTool{}).Execute(context.Background(), findFilesCall(t, map[string]any{
		"query": "inesistente", "folder": root,
	}), ToolEnv{})
	if !result.OK || !strings.Contains(result.Text, "No file or folder") {
		t.Fatalf("no match: ok=%v text=%q", result.OK, result.Text)
	}
}

func TestFindFilesRejectsBadInput(t *testing.T) {
	root := t.TempDir()
	writeTestFile(t, filepath.Join(root, "a.txt"))
	cases := []map[string]any{
		{"query": "x"},
		{"query": `C:\Users\a.exe`},
		{"query": "abc", "folder": "relative"},
		{"query": "abc", "folder": filepath.Join(root, "missing")},
		{"query": "abc", "folder": filepath.Join(root, "a.txt")},
		{"query": "abc", "type": "drive"},
	}
	for _, input := range cases {
		result := (FindFilesTool{}).Execute(context.Background(), findFilesCall(t, input), ToolEnv{})
		if result.OK {
			t.Errorf("input %v was accepted: %q", input, result.Text)
		}
	}
}

func TestFindFilesCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	result := (FindFilesTool{}).Execute(ctx, findFilesCall(t, map[string]any{"query": "abc", "folder": t.TempDir()}), ToolEnv{})
	if result.OK {
		t.Fatalf("cancelled search succeeded: %q", result.Text)
	}
}

func TestSearchFSSkipsVetoedFolderButStillSearchesItAsRoot(t *testing.T) {
	home := t.TempDir()
	programs := filepath.Join(home, "AppData", "Local", "Programs")
	writeTestFile(t, filepath.Join(programs, "Tool", "tool.exe"))
	match := nameMatcher("tool.exe")
	skip := func(_, name string) bool { return strings.EqualFold(name, "appdata") }

	res := searchFS(context.Background(), fsSearchOptions{Match: match, Roots: []string{home}, MaxDepth: 6, SkipDir: skip, Limit: 5})
	if len(res.Matches) != 0 {
		t.Fatalf("vetoed folder was searched: %+v", res.Matches)
	}
	res = searchFS(context.Background(), fsSearchOptions{Match: match, Roots: []string{home, programs}, MaxDepth: 6, SkipDir: skip, Limit: 5})
	if len(res.Matches) != 1 || res.Matches[0].Path != filepath.Join(programs, "Tool", "tool.exe") {
		t.Fatalf("explicit root not searched: %+v", res.Matches)
	}
}

func TestRegistryWithoutFindFiles(t *testing.T) {
	r := NewRegistry(ObserveTool{}, FindFilesTool{}, OpenAppTool{})
	without := r.Without(FindFilesToolName)
	if _, ok := without.Get(FindFilesToolName); ok {
		t.Fatal("find_files still executable")
	}
	for _, def := range without.Definitions() {
		if def.Name == FindFilesToolName {
			t.Fatal("find_files still declared")
		}
	}
	if got := without.Names(); len(got) != 2 || got[0] != "observe" || got[1] != "open_app" {
		t.Fatalf("order not kept: %v", got)
	}
	if _, ok := r.Get(FindFilesToolName); !ok {
		t.Fatal("original registry was modified")
	}
}

func TestOpenAppHintsDependOnFileSearch(t *testing.T) {
	missing, _ := json.Marshal(map[string]string{"path": filepath.Join(t.TempDir(), "rustdesk.exe")})
	call := model.ToolCall{Name: "open_app", Input: missing}
	off := (OpenAppTool{}).Execute(context.Background(), call, ToolEnv{})
	if off.OK || !strings.Contains(off.Error, "Do not guess another path") || strings.Contains(off.Error, "Matching executables") {
		t.Fatalf("hints without permission: %q", off.Error)
	}
	if strings.Contains((OpenAppTool{}).DescriptionWithOptions(DefinitionOptions{}), "find_files") {
		t.Fatal("description mentions find_files without permission")
	}
	if !strings.Contains((OpenAppTool{}).DescriptionWithOptions(DefinitionOptions{FileSearch: true}), "find_files") {
		t.Fatal("description does not mention find_files with permission")
	}
}
